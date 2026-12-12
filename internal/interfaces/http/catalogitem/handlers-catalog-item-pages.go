package catalogitem

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func (h Handlers) items(w http.ResponseWriter, r *http.Request) {
	q, c, err := itemPageParams(r, "q", "categoryId", "state")
	if q.State == "" {
		q.State = "active"
	}
	if err != nil || q.State != "active" && q.State != "merged" {
		httpkit.WriteError(w, r, catalog.ErrItemInvalid)
		return
	}
	rows, err := h.operator.Items(r.Context(), q)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	result := make([]pageRow, 0, len(rows))
	for _, row := range rows {
		c.ID = row.ID
		result = append(result, pageRow{itemSummary(row), c})
	}
	sendItemPage(w, r, result, q.Limit)
}

func (h Handlers) offers(w http.ResponseWriter, r *http.Request) {
	q, c, err := itemPageParams(r)
	id, parseErr := taxonomy.ParseItemID(r.PathValue("itemId"))
	if err != nil || parseErr != nil {
		httpkit.WriteError(w, r, catalog.ErrItemInvalid)
		return
	}
	rows, err := h.operator.Offers(r.Context(), id, q)
	if err != nil {
		httpkit.WriteError(w, r, err)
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

func (h Handlers) conflicts(w http.ResponseWriter, r *http.Request) {
	q, c, err := itemPageParams(r, "status")
	q.State = r.URL.Query().Get("status")
	if q.State == "" {
		q.State = "open"
	}
	if err != nil || q.State != "open" && q.State != "resolved" {
		httpkit.WriteError(w, r, catalog.ErrItemInvalid)
		return
	}
	rows, err := h.operator.Conflicts(r.Context(), q)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	result := make([]pageRow, 0, len(rows))
	for _, row := range rows {
		c.ID = row.ID
		result = append(result, pageRow{conflictReply(row), c})
	}
	sendItemPage(w, r, result, q.Limit)
}
