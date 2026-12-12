package catalogitem

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/application/catalogitem"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (h Handlers) detail(w http.ResponseWriter, r *http.Request) {
	id, err := taxonomy.ParseItemID(r.PathValue("itemId"))
	if err != nil || r.URL.RawQuery != "" {
		httpkit.WriteError(w, r, catalog.ErrItemInvalid)
		return
	}
	i, err := h.operator.Item(r.Context(), id)
	sendItem(w, r, i, err)
}

func (h Handlers) edit(w http.ResponseWriter, r *http.Request) {
	var body itemEditBody
	id, version, err := parseItemMutation(w, r, "itemId", &body)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	patch := catalogitem.Edit{
		Name:        body.Name,
		Images:      body.Images,
		Model:       body.Model.OptionalText,
		Article:     body.Article.OptionalText,
		Description: body.Description.OptionalText,
	}
	if patch == (catalogitem.Edit{}) {
		httpkit.WriteError(w, r, catalog.ErrItemInvalid)
		return
	}
	item, err := h.operator.Edit(r.Context(), id, version, patch, httpkit.Principal(r).ID)
	sendItem(w, r, item, err)
}

func (h Handlers) merge(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target  string `json:"targetItemId"`
		Version string `json:"targetVersion"`
	}
	id, version, err := parseItemMutation(w, r, "itemId", &body)
	target, e1 := taxonomy.ParseItemID(body.Target)
	targetVersion, e2 := taxonomy.ParseItemID(body.Version)
	if err != nil || e1 != nil || e2 != nil {
		httpkit.WriteError(w, r, catalog.ErrItemInvalid)
		return
	}
	item, err := h.operator.Merge(r.Context(), id, version, target, targetVersion, httpkit.Principal(r).ID)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusAccepted, mergeJob(item))
}

func (h Handlers) job(w http.ResponseWriter, r *http.Request) {
	id, err := taxonomy.ParseItemID(r.PathValue("jobId"))
	if err != nil || r.URL.RawQuery != "" {
		httpkit.WriteError(w, r, catalog.ErrItemInvalid)
		return
	}
	item, err := h.operator.Item(r.Context(), id)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	if item.Target == nil {
		httpkit.WriteError(w, r, catalog.ErrItemMissing)
		return
	}
	reply := struct {
		mergeJobReply
		ErrorCode *string `json:"errorCode"`
	}{mergeJobReply: mergeJob(item)}
	httpkit.WriteJSON(w, http.StatusOK, reply)
}

func (h Handlers) detach(w http.ResponseWriter, r *http.Request) {
	id, version, err := parseItemMutation(w, r, "itemId", nil)
	tenant, e1 := ids.ParseTenantID(r.PathValue("tenantId"))
	product, e2 := ids.ParseProductID(r.PathValue("productId"))
	if err != nil || e1 != nil || e2 != nil {
		httpkit.WriteError(w, r, catalog.ErrItemInvalid)
		return
	}
	key := ids.OfferID{Tenant: tenant, Product: product}
	if err := h.operator.Detach(r.Context(), id, key, version, httpkit.Principal(r).ID); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h Handlers) resolve(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string  `json:"action"`
		Target *string `json:"itemId"`
	}
	id, version, err := parseItemMutation(w, r, "id", &body)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	var target *int64
	switch {
	case body.Action == "attach" && body.Target != nil:
		n, err := taxonomy.ParseItemID(*body.Target)
		if err != nil {
			httpkit.WriteError(w, r, catalog.ErrItemInvalid)
			return
		}
		target = &n
	case body.Action == "detach" && body.Target == nil:
	default:
		httpkit.WriteError(w, r, catalog.ErrItemInvalid)
		return
	}
	issue, err := h.operator.Resolve(r.Context(), id, version, target, httpkit.Principal(r).ID)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, conflictReply(issue))
}
