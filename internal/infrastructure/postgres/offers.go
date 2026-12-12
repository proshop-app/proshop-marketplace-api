package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	selectOfferBatch = offerSelectWithSummary + `
		WHERE (p.tenant_id, p.product_id) IN (SELECT * FROM unnest($1::text[], $2::text[]))`

	// offerSelect — всё, из чего собирается предложение, одним запросом: снимок
	// согласован, поэтому версия документа индекса монотонна.
	offerSelect            = offerColumns + `, false` + offerJoins
	offerSelectWithSummary = offerColumns + `, EXISTS (
		SELECT 1 FROM store_summary_changes s WHERE s.tenant_id = p.tenant_id
		 AND s.product_id = p.product_id AND s.batch_no IS NOT NULL AND NOT s.scheduled
	)` + offerJoins
	offerColumns = `
		SELECT ` + productColumns + offerDetailsColumns
	offerDetailsColumns = `, ` + signalsColumns + `,
			pa.tenant_id, pa.slug, pa.name, pa.stage, pa.enabled,
			pa.awaiting_review, pa.settings_synced_at, pa.version, pa.created_at, pa.updated_at,
			pa.delivery_settings, pa.trust, pa.approved_offers, pa.allow_content_copy,
			t.tenant_id, t.slug, t.status, t.cell, t.plan, t.hosts, t.event_at, t.version, t.updated_at,
			CASE WHEN mv.tenant_id IS NULL THEN NULL ELSE
				to_jsonb(mv) || jsonb_build_object('operator', jsonb_build_object(
					'id', mv.operator_id, 'name', mv.operator_name))
			END, COALESCE(sd.offer_revision, 0),
			COALESCE(NOT (sd.offer_enabled AND sd.offer_active), false), p.item_id::text`
	offerJoins = `
		FROM catalog_products p
		LEFT JOIN offers o ON o.tenant_id = p.tenant_id AND o.product_id = p.product_id
		LEFT JOIN participants pa ON pa.tenant_id = p.tenant_id
		LEFT JOIN tenants t ON t.tenant_id = p.tenant_id
		LEFT JOIN shop_directory_changes sd ON sd.tenant_id = p.tenant_id
		LEFT JOIN moderation_verdicts mv ON mv.tenant_id = p.tenant_id AND mv.product_id = p.product_id`

	selectOffer = offerSelectWithSummary + `
		WHERE p.tenant_id = $1 AND p.product_id = $2`

	selectTenantOffers = offerSelect + `
		WHERE p.tenant_id = $1 AND p.product_id > $2
		ORDER BY p.product_id
		LIMIT $3`

	selectParticipantOffers = offerSelect + `
		WHERE pa.tenant_id IS NOT NULL AND (p.tenant_id, p.product_id) > ($1, $2)
		ORDER BY p.tenant_id, p.product_id
		LIMIT $3`
)

// Offers — чтение проекции для индекса.
type Offers struct {
	db *gorm.DB
}

// offerRow — строка предложения: товар и всё, что к нему присоединено.
type offerRow struct {
	itemID                 *string
	storeSummaryPending    bool
	shopHidden             bool
	shopVisibilityRevision int64
	verdict                []byte
	product                productRow
	signals                signalsRow
	participant            participantRow
	tenant                 tenantRow
}

// participantRow — участник из LEFT JOIN: у товара без участника все поля пусты.
type participantRow struct {
	trust                        *string
	approvedOffers               *int
	allowContentCopy             *bool
	tenantID, slug, name, status *string
	enabled                      *bool
	deliverySettings             []byte
	awaitingReview               *bool
	syncedAt                     *time.Time
	version                      *int64
	createdAt, updatedAt         *time.Time
}

// tenantRow — запись реестра из LEFT JOIN: у магазина вне реестра все поля пусты.
type tenantRow struct {
	tenantID, slug, status, cell *string
	plan, hosts                  []byte
	eventAt                      *time.Time
	version                      *int64
	updatedAt                    *time.Time
}

// Offer — снимок одного предложения.
func (r *Offers) Offer(ctx context.Context, tenantID ids.TenantID, productID ids.ProductID) (ports.OfferState, error) {
	states, err := r.query(ctx, selectOffer, string(tenantID), string(productID))
	if err != nil {
		return ports.OfferState{}, err
	}
	if len(states) == 0 {
		return ports.OfferState{}, catalog.ErrProductNotFound
	}

	return states[0], nil
}

// TenantOffers — предложения магазина по возрастанию товара.
func (r *Offers) TenantOffers(
	ctx context.Context,
	tenantID ids.TenantID,
	after ids.ProductID,
	limit int,
) ([]ports.OfferState, error) {
	return r.query(ctx, selectTenantOffers, string(tenantID), string(after), limit)
}

// ParticipantOffers — предложения всех участников по возрастанию ключа.
func (r *Offers) ParticipantOffers(ctx context.Context, after ports.OfferKey, limit int) ([]ports.OfferState, error) {
	return r.query(ctx, selectParticipantOffers, string(after.TenantID), string(after.ProductID), limit)
}

func (r *Offers) query(ctx context.Context, sql string, args ...any) ([]ports.OfferState, error) {
	rows, err := core.RawSQL(ctx, r.db, sql, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("предложения: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	return collectOffers(rows)
}

func collectOffers(rows *sql.Rows) ([]ports.OfferState, error) {
	var states []ports.OfferState

	for rows.Next() {
		var row offerRow
		if err := rows.Scan(row.targets()...); err != nil {
			return nil, fmt.Errorf("предложения: %w", err)
		}

		state, err := row.state()
		if err != nil {
			return nil, err
		}

		states = append(states, state)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("предложения: %w", err)
	}

	return states, nil
}

func (r *offerRow) targets() []any {
	var targets []any

	targets = append(targets, r.product.targets()...)
	targets = append(targets, r.signals.targets()...)
	targets = append(targets, r.participant.targets()...)

	targets = append(targets, r.tenant.targets()...)
	return append(
		targets,
		&r.verdict,
		&r.shopVisibilityRevision,
		&r.shopHidden,
		&r.itemID,
		&r.storeSummaryPending,
	)
}

func (r *offerRow) state() (ports.OfferState, error) {
	product, err := r.product.product()
	if err != nil {
		return ports.OfferState{}, err
	}

	member, err := r.participant.participant()
	if err != nil {
		return ports.OfferState{}, err
	}

	state := ports.OfferState{
		StoreSummaryPending:    r.storeSummaryPending,
		ShopHidden:             r.shopHidden,
		ShopVisibilityRevision: r.shopVisibilityRevision,
		Product:                product,
		Signals:                r.signals.signals(),
		Participant:            member,
		Tenant:                 r.tenant.tenant(),
	}

	state.ItemID = r.itemID
	if len(r.verdict) > 0 {
		var v moderation.VerdictState
		if err := json.Unmarshal(r.verdict, &v); err != nil {
			return ports.OfferState{}, err
		}
		state.Verdict = moderation.RestoreVerdict(v)
	}
	return state, nil
}

func (r *participantRow) targets() []any {
	return []any{
		&r.tenantID,
		&r.slug,
		&r.name,
		&r.status,
		&r.enabled,
		&r.awaitingReview,
		&r.syncedAt,
		&r.version,
		&r.createdAt,
		&r.updatedAt,
		&r.deliverySettings,
		&r.trust,
		&r.approvedOffers,
		&r.allowContentCopy,
	}
}

func (r *participantRow) participant() (*participant.Participant, error) {
	// у товара может не быть участника — это не ошибка
	if r.tenantID == nil {
		return nil, nil
	}

	state := participant.State{
		Trust:            *r.trust,
		ApprovedOffers:   *r.approvedOffers,
		AllowContentCopy: *r.allowContentCopy,
		TenantID:         ids.TenantID(*r.tenantID),
		Slug:             *r.slug,
		Name:             *r.name,
		Stage:            participant.Stage(*r.status),
		Enabled:          *r.enabled,
		AwaitingReview:   *r.awaitingReview,
		Version:          *r.version,
		CreatedAt:        *r.createdAt,
		UpdatedAt:        *r.updatedAt,
	}

	if err := json.Unmarshal(r.deliverySettings, &state.Delivery); err != nil {
		return nil, fmt.Errorf("доставка участника %s: %w", *r.tenantID, err)
	}
	if r.syncedAt != nil {
		state.SettingsSyncedAt = *r.syncedAt
	}

	return participant.Restore(state), nil
}

func (r *tenantRow) targets() []any {
	return []any{
		&r.tenantID,
		&r.slug,
		&r.status,
		&r.cell,
		&r.plan,
		&r.hosts,
		&r.eventAt,
		&r.version,
		&r.updatedAt,
	}
}

func (r *tenantRow) tenant() *participant.Tenant {
	if r.tenantID == nil {
		return nil
	}

	state := participant.TenantState{
		TenantID:  ids.TenantID(*r.tenantID),
		Slug:      *r.slug,
		Status:    participant.TenantStatus(*r.status),
		Cell:      *r.cell,
		Plan:      r.plan,
		Hosts:     r.hosts,
		EventAt:   *r.eventAt,
		Version:   *r.version,
		UpdatedAt: *r.updatedAt,
	}

	return participant.RestoreTenant(state)
}

// Batch — читает состояния предложений одним запросом к проекции.
func (r *Offers) Batch(ctx context.Context, keys []ids.OfferID) ([]ports.OfferState, error) {
	tenants, products := make([]string, 0, len(keys)), make([]string, 0, len(keys))
	for _, key := range keys {
		tenants = append(tenants, string(key.Tenant))
		products = append(products, string(key.Product))
	}
	return r.query(ctx, selectOfferBatch, tenants, products)
}
