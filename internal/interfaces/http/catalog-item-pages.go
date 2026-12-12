package http

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	"golang.org/x/text/unicode/norm"

	"github.com/proshop-app/proshop-marketplace/internal/application/catalogitem"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type catalogItemCursor struct {
	Scope   string        `json:"s"`
	ID      int64         `json:"i,omitempty"`
	Tenant  ids.TenantID  `json:"t,omitempty"`
	Product ids.ProductID `json:"p,omitempty"`
}

const itemPageBytes = 512 << 10

// pageRow сохраняет ключ именно той строки, которая вошла в ответ.
type pageRow struct {
	value  any
	cursor catalogItemCursor
}

func itemPageParams(r *http.Request, allowed ...string) (catalogitem.Page, catalogItemCursor, error) {
	q := r.URL.Query()
	p := catalogitem.Page{
		Category: q.Get("categoryId"),
		State:    q.Get("state"),
		Limit:    50,
	}
	var cursor catalogItemCursor
	for k, values := range q {
		if len(values) != 1 || k != "cursor" && k != "limit" && !slices.Contains(allowed, k) {
			return p, cursor, catalog.ErrItemInvalid
		}
	}
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 || n > 100 {
			return p, cursor, catalog.ErrItemInvalid
		}
		p.Limit = n
	}
	search := q.Get("q")
	if !utf8.ValidString(search) || utf8.RuneCountInString(search) > 128 {
		return p, cursor, catalog.ErrItemInvalid
	}
	search = norm.NFC.String(strings.ToLower(strings.Join(strings.Fields(search), " ")))
	if id, err := taxonomy.ParseItemID(search); err == nil {
		p.ItemID = id
	} else {
		p.NamePrefix = search
	}
	raw := q.Get("cursor")
	q.Del("cursor")
	sum := sha256.Sum256([]byte(r.URL.Path + "?" + q.Encode()))
	scope := hex.EncodeToString(sum[:12])
	if raw != "" {
		if len(raw) > 512 {
			return p, cursor, catalog.ErrItemInvalid
		}
		b, err := base64.RawURLEncoding.DecodeString(raw)
		if err != nil || json.Unmarshal(b, &cursor) != nil || cursor.Scope != scope {
			return p, cursor, catalog.ErrItemInvalid
		}
		p.After = cursor.ID
		p.AfterOffer = ids.OfferID{Tenant: cursor.Tenant, Product: cursor.Product}
	}
	cursor.Scope = scope
	return p, cursor, nil
}

func sendItemPage(w http.ResponseWriter, r *http.Request, rows []pageRow, limit int) {
	items := make([]json.RawMessage, 0, min(len(rows), limit))
	var next *string
	size := len(`{"items":[],"nextCursor":null}`) + 512
	for _, row := range rows {
		raw, err := json.Marshal(row.value)
		if err != nil {
			writeError(w, r, err)
			return
		}
		if len(items) == limit || size+len(raw)+1 > itemPageBytes {
			if len(items) == 0 {
				writeError(w, r, catalog.ErrItemInvalid)
				return
			}
			key, err := json.Marshal(rows[len(items)-1].cursor)
			if err != nil {
				writeError(w, r, err)
				return
			}
			token := base64.RawURLEncoding.EncodeToString(key)
			next = &token
			break
		}
		items = append(items, raw)
		size += len(raw) + 1
	}
	httpkit.WriteJSON(w, http.StatusOK, struct {
		Items []json.RawMessage `json:"items"`
		Next  *string           `json:"nextCursor"`
	}{items, next})
}

func (h itemHandlers) items(w http.ResponseWriter, r *http.Request) {
	q, c, err := itemPageParams(r, "q", "categoryId", "state")
	if q.State == "" {
		q.State = "active"
	}
	if err != nil || q.State != "active" && q.State != "merged" {
		writeError(w, r, catalog.ErrItemInvalid)
		return
	}
	rows, err := h.operator.Items(r.Context(), q)
	if err != nil {
		writeError(w, r, err)
		return
	}
	result := make([]pageRow, 0, len(rows))
	for _, row := range rows {
		c.ID = row.ID
		result = append(result, pageRow{itemSummary(row), c})
	}
	sendItemPage(w, r, result, q.Limit)
}

func (h itemHandlers) offers(w http.ResponseWriter, r *http.Request) {
	q, c, err := itemPageParams(r)
	id, parseErr := taxonomy.ParseItemID(r.PathValue("itemId"))
	if err != nil || parseErr != nil {
		writeError(w, r, catalog.ErrItemInvalid)
		return
	}
	rows, err := h.operator.Offers(r.Context(), id, q)
	if err != nil {
		writeError(w, r, err)
		return
	}
	result := make([]pageRow, 0, len(rows))
	for _, row := range rows {
		c.Tenant, c.Product = row.Key.Tenant, row.Key.Product
		body := map[string]any{
			"tenantId":  row.Key.Tenant,
			"shopName":  row.Shop,
			"productId": row.Key.Product,
			"offerId":   row.Key.String(),
			"name":      row.Name,
			"visible":   row.Visible,
			"source":    row.Source,
			"version":   decimal(row.Version),
		}
		result = append(result, pageRow{body, c})
	}
	sendItemPage(w, r, result, q.Limit)
}

func (h itemHandlers) conflicts(w http.ResponseWriter, r *http.Request) {
	q, c, err := itemPageParams(r, "status")
	q.State = r.URL.Query().Get("status")
	if q.State == "" {
		q.State = "open"
	}
	if err != nil || q.State != "open" && q.State != "resolved" {
		writeError(w, r, catalog.ErrItemInvalid)
		return
	}
	rows, err := h.operator.Conflicts(r.Context(), q)
	if err != nil {
		writeError(w, r, err)
		return
	}
	result := make([]pageRow, 0, len(rows))
	for _, row := range rows {
		c.ID = row.ID
		result = append(result, pageRow{conflictReply(row), c})
	}
	sendItemPage(w, r, result, q.Limit)
}
