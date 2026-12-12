package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
)

const itemCandidatesSQL = `
WITH inputs AS (
    SELECT * FROM jsonb_to_recordset($1::jsonb) AS r(
        pos int, tenant text, product text, requested bigint, key text, codes text[], brand text)
)
SELECT nextval(pg_get_serial_sequence('catalog_items','id')), p.item_id, p.item_link_source, p.item_link_blocked,
    r.id, r.brand_key, r.state, k.id, k.brand_key,
    COALESCE((SELECT jsonb_agg(jsonb_build_object('ID', i.id, 'BrandKey', i.brand_key,'Barcode',b.gtin) ORDER BY b.gtin)
        FROM catalog_item_barcodes b JOIN LATERAL (SELECT id,brand_key FROM catalog_items
            WHERE id=b.item_id AND state='active' FOR UPDATE) i ON true
        WHERE b.gtin=ANY(input.codes)), '[]'), a.entry_id::text
FROM inputs input JOIN LATERAL (
    SELECT item_id,item_link_source,item_link_blocked FROM catalog_products
    WHERE (tenant_id,product_id)=(input.tenant,input.product) LIMIT 1) p ON true
LEFT JOIN LATERAL (SELECT id,brand_key,state FROM catalog_items WHERE id=input.requested FOR UPDATE) r ON true
LEFT JOIN LATERAL (SELECT id,brand_key FROM catalog_items WHERE match_key=input.key
    AND state='active' FOR UPDATE) k ON true
LEFT JOIN reference.aliases a ON a.dictionary_code='brand' AND a.key=input.brand
ORDER BY input.pos`

const saveItemLinksSQL = `
WITH links AS MATERIALIZED (
    SELECT r.*,p.ctid AS product_row,p.revision FROM jsonb_to_recordset($1::jsonb) AS r(
        tenant text, product text, id bigint, source text, new_record boolean, key text,
        root text, brand text, content jsonb, codes text[], requested bigint, reason text)
    JOIN LATERAL (SELECT ctid,revision FROM catalog_products
        WHERE (tenant_id,product_id)=(r.tenant,r.product) LIMIT 1) p ON true
    LIMIT jsonb_array_length($1::jsonb)
), created AS (
    INSERT INTO catalog_items(id, match_key, identity_root, brand_key, content) OVERRIDING SYSTEM VALUE
    SELECT id, NULLIF(key,''), root, brand, content-'barcodes' FROM links WHERE new_record ORDER BY key,id
    ON CONFLICT (match_key) DO UPDATE SET match_key=EXCLUDED.match_key
    RETURNING id, match_key
), real_ids AS (
    SELECT l.id AS proposed,c.id FROM links l JOIN created c
    ON c.id=l.id OR c.match_key=l.key WHERE l.new_record
), assigned AS (
    UPDATE catalog_products p SET item_id=COALESCE(m.id,l.id),
        item_link_source=CASE WHEN l.new_record AND m.id<>l.id THEN 'exact_match' ELSE l.source END
    FROM links l LEFT JOIN real_ids m ON m.proposed=l.id
    WHERE p.ctid=l.product_row AND NOT p.item_link_blocked
    AND l.id IS NOT NULL AND (p.item_id IS DISTINCT FROM COALESCE(m.id,l.id)
        OR p.item_link_source IS DISTINCT FROM l.source)
    RETURNING p.tenant_id,p.product_id
), barcodes AS (
    INSERT INTO catalog_item_barcodes(gtin,item_id)
    SELECT gtin,m.id FROM links l JOIN real_ids m ON m.proposed=l.id
    CROSS JOIN unnest(l.codes) gtin WHERE l.new_record ORDER BY gtin
    ON CONFLICT (gtin) DO UPDATE SET gtin=EXCLUDED.gtin
    RETURNING gtin,item_id
), closed AS (
    UPDATE catalog_item_conflicts c SET resolved_at=now(), updated_at=now(),version=c.version+1,
        resolution=jsonb_build_object('action','matched','itemId',l.id::text)
    FROM links l WHERE (c.tenant_id,c.product_id)=(l.tenant,l.product) AND c.resolved_at IS NULL AND l.reason=''
), conflicts AS (
    INSERT INTO catalog_item_conflicts(tenant_id,product_id,product_revision,requested_item_id,reason,evidence)
    SELECT l.tenant,l.product,l.revision,l.requested,l.reason,l.content FROM links l WHERE l.reason<>''
    ON CONFLICT (tenant_id,product_id) WHERE resolved_at IS NULL DO UPDATE SET
        product_revision=excluded.product_revision,requested_item_id=excluded.requested_item_id,
        reason=excluded.reason,evidence=excluded.evidence,version=catalog_item_conflicts.version+1,updated_at=now()
)
SELECT EXISTS(SELECT FROM links l JOIN real_ids m ON m.proposed=l.id
    JOIN barcodes b ON b.gtin=ANY(l.codes) WHERE m.id<>b.item_id)`

// Входящий снимок уже увеличил версию товара. При заполнении старых строк её резервирует сама пачка.
const unassignedItemsSQL = `WITH page AS MATERIALIZED (
    SELECT tenant_id,product_id FROM catalog_products WHERE item_id IS NULL AND NOT item_link_blocked AND NOT deleted
    ORDER BY tenant_id,product_id LIMIT $1 FOR UPDATE
), claimed AS (
    UPDATE catalog_products p SET version=p.version+1 FROM page k
    WHERE (p.tenant_id,p.product_id)=(k.tenant_id,k.product_id)
    RETURNING p.*
) SELECT ` + productColumns + ` FROM claimed p ORDER BY tenant_id,product_id`

type itemLinks struct{ connection *core.Connection }

type candidateQuery struct {
	Pos       int      `json:"pos"`
	Tenant    string   `json:"tenant"`
	Product   string   `json:"product"`
	Requested int64    `json:"requested"`
	Key       string   `json:"key"`
	Codes     []string `json:"codes"`
	Brand     string   `json:"brand"`
}

type savedLink struct {
	Tenant    string               `json:"tenant"`
	Product   string               `json:"product"`
	ID        *int64               `json:"id"`
	Source    string               `json:"source"`
	New       bool                 `json:"new_record"`
	Key       string               `json:"key"`
	Root      string               `json:"root"`
	Brand     string               `json:"brand"`
	Content   *catalog.ItemContent `json:"content"`
	Codes     []string             `json:"codes"`
	Requested int64                `json:"requested"`
	Reason    string               `json:"reason"`
}

// Candidates читает варианты сопоставления товаров одной пачкой.
func (r itemLinks) Candidates(ctx context.Context, inputs []catalog.ItemInput) ([]ports.ItemMatch, error) {
	data, err := json.Marshal(itemCandidateQueries(inputs))
	if err != nil {
		return nil, err
	}
	return readNativeRows(
		ctx,
		r.connection,
		nativeStatement{text: itemCandidatesSQL, args: []any{string(data)}},
		func(rows core.Rows) ([]ports.ItemMatch, error) {
			matches := make([]ports.ItemMatch, 0, len(inputs))
			for rows.Next() {
				m, err := scanItemMatch(rows)
				if err != nil {
					return nil, err
				}
				matches = append(matches, m)
			}
			return matches, nil
		},
	)
}

func scanItemMatch(row rowScanner) (ports.ItemMatch, error) {
	var m ports.ItemMatch
	var current, requested, exact *int64
	var source, requestedBrand, exactBrand, state *string
	var codes []byte
	c := &m.Candidates
	if err := row.Scan(
		&m.NewID,
		&current,
		&source,
		&c.Blocked,
		&requested,
		&requestedBrand,
		&state,
		&exact,
		&exactBrand,
		&codes,
		&m.BrandID,
	); err != nil {
		return ports.ItemMatch{}, err
	}
	if current != nil {
		c.Current = *current
		c.Source = *source
	}
	if requested != nil {
		c.Requested = catalog.ItemCandidate{ID: *requested, BrandKey: *requestedBrand, Merged: *state == "merged"}
	}
	if exact != nil {
		c.Exact = catalog.ItemCandidate{ID: *exact, BrandKey: *exactBrand}
	}
	if err := json.Unmarshal(codes, &c.Barcodes); err != nil {
		return ports.ItemMatch{}, err
	}
	return m, nil
}

func itemCandidateQueries(inputs []catalog.ItemInput) []candidateQuery {
	queries := make([]candidateQuery, len(inputs))
	for i, input := range inputs {
		brand := ""
		if input.Content.Brand != nil {
			brand = reference.Key(input.Content.Brand.Name)
		}
		queries[i] = candidateQuery{
			Pos:       i,
			Tenant:    string(input.Offer.Tenant),
			Product:   string(input.Offer.Product),
			Requested: int64(input.Selection),
			Key:       input.MatchKey,
			Codes:     input.Content.Barcodes,
			Brand:     brand,
		}
	}
	return queries
}

// SaveLinks применяет результат выбора ко всей пачке.
func (r itemLinks) SaveLinks(ctx context.Context, links []ports.ItemLink) error {
	writes := make([]savedLink, len(links))
	for i, link := range links {
		input, d := link.Input, link.Decision
		w := savedLink{
			Tenant:    string(input.Offer.Tenant),
			Product:   string(input.Offer.Product),
			Source:    d.Source,
			New:       link.Create,
			Key:       d.MatchKey,
			Root:      input.Root,
			Brand:     input.BrandKey,
			Codes:     d.Barcodes,
			Requested: int64(input.Selection),
			Reason:    d.Conflict,
		}
		if d.ID != 0 {
			w.ID = &d.ID
		}
		if link.Create || d.Conflict != "" {
			w.Content = &input.Content
		}
		writes[i] = w
	}
	data, err := json.Marshal(writes)
	if err != nil {
		return err
	}
	var retry bool
	if err := r.connection.ScanNative(ctx, saveItemLinksSQL, []any{string(data)}, &retry); err != nil {
		return err
	}
	if retry {
		return errors.New("штрихкод одновременно назначен другой записи, требуется повтор пачки")
	}
	return nil
}

// ClaimUnassigned блокирует страницу несопоставленных товаров до фиксации.
func (r itemLinks) ClaimUnassigned(ctx context.Context, limit int) ([]catalog.ProductState, error) {
	return readNativeRows(
		ctx,
		r.connection,
		nativeStatement{text: unassignedItemsSQL, args: []any{limit}},
		func(rows core.Rows) ([]catalog.ProductState, error) {
			var result []catalog.ProductState
			for rows.Next() {
				var row productRow
				if err := rows.Scan(row.targets()...); err != nil {
					return nil, err
				}
				product, err := row.product()
				if err != nil {
					return nil, err
				}
				result = append(result, product.State())
			}
			return result, nil
		},
	)
}
