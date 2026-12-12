package http

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	"github.com/proshop-app/proshop-marketplace/internal/application/catalogitem"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const operatorCatalog = "/api/v1/operator/catalog"

type itemHandlers struct{ operator *catalogitem.Operator }

type itemText struct{ catalogitem.OptionalText }

type itemEditBody struct {
	Name        *string   `json:"name"`
	Model       itemText  `json:"model"`
	Article     itemText  `json:"manufacturerArticle"`
	Description itemText  `json:"description"`
	Images      *[]string `json:"images"`
}

func (t *itemText) UnmarshalJSON(data []byte) error {
	t.Present = true
	return json.Unmarshal(data, &t.Value)
}

func operatorItemRoutes(deps Deps, guard routeGuard) []route {
	h := itemHandlers{deps.Items}
	return []route{
		{httpkit.BackgroundRequest, http.MethodGet, operatorCatalog + "/items", guard(h.items)},
		{httpkit.BackgroundRequest, http.MethodGet, operatorCatalog + "/items/{itemId}", guard(h.detail)},
		{httpkit.BackgroundRequest, http.MethodGet, operatorCatalog + "/items/{itemId}/offers", guard(h.offers)},
		{httpkit.BackgroundRequest, http.MethodPatch, operatorCatalog + "/items/{itemId}", guard(h.edit)},
		{httpkit.BackgroundRequest, http.MethodPost, operatorCatalog + "/items/{itemId}/merge", guard(h.merge)},
		{httpkit.BackgroundRequest, http.MethodGet, operatorCatalog + "/item-merge-jobs/{jobId}", guard(h.job)},
		{
			httpkit.BackgroundRequest,
			http.MethodDelete,
			operatorCatalog + "/items/{itemId}/offers/{tenantId}/{productId}",
			guard(h.detach),
		},
		{httpkit.BackgroundRequest, http.MethodGet, operatorCatalog + "/item-conflicts", guard(h.conflicts)},
		{httpkit.BackgroundRequest, http.MethodPost, operatorCatalog + "/item-conflicts/{id}/resolve", guard(h.resolve)},
	}
}

func parseItemMutation(w http.ResponseWriter, r *http.Request, key string, body any) (int64, int64, error) {
	id, err := taxonomy.ParseItemID(r.PathValue(key))
	tag := r.Header.Values("If-Match")
	if err != nil || r.URL.RawQuery != "" || len(tag) != 1 {
		return 0, 0, catalog.ErrItemInvalid
	}
	text, err := strconv.Unquote(tag[0])
	version, versionErr := taxonomy.ParseItemID(text)
	if err != nil || versionErr != nil || strconv.Quote(text) != tag[0] {
		return 0, 0, catalog.ErrItemInvalid
	}
	if body == nil {
		if r.ContentLength != 0 {
			return 0, 0, catalog.ErrItemInvalid
		}
	} else {
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		d.DisallowUnknownFields()
		if err := d.Decode(body); err != nil {
			return 0, 0, catalog.ErrItemInvalid
		}
		if _, err := d.Token(); err != io.EOF {
			return 0, 0, catalog.ErrItemInvalid
		}
	}
	return id, version, nil
}

func (h itemHandlers) detail(w http.ResponseWriter, r *http.Request) {
	id, err := taxonomy.ParseItemID(r.PathValue("itemId"))
	if err != nil || r.URL.RawQuery != "" {
		writeError(w, r, catalog.ErrItemInvalid)
		return
	}
	i, err := h.operator.Item(r.Context(), id)
	sendItem(w, r, i, err)
}

func (h itemHandlers) edit(w http.ResponseWriter, r *http.Request) {
	var body itemEditBody
	id, version, err := parseItemMutation(w, r, "itemId", &body)
	if err != nil {
		writeError(w, r, err)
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
		writeError(w, r, catalog.ErrItemInvalid)
		return
	}
	item, err := h.operator.Edit(r.Context(), id, version, patch, principalFrom(r).ID)
	sendItem(w, r, item, err)
}

func (h itemHandlers) merge(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target  string `json:"targetItemId"`
		Version string `json:"targetVersion"`
	}
	id, version, err := parseItemMutation(w, r, "itemId", &body)
	target, e1 := taxonomy.ParseItemID(body.Target)
	targetVersion, e2 := taxonomy.ParseItemID(body.Version)
	if err != nil || e1 != nil || e2 != nil {
		writeError(w, r, catalog.ErrItemInvalid)
		return
	}
	item, err := h.operator.Merge(r.Context(), id, version, target, targetVersion, principalFrom(r).ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusAccepted, mergeJob(item))
}

func (h itemHandlers) job(w http.ResponseWriter, r *http.Request) {
	id, err := taxonomy.ParseItemID(r.PathValue("jobId"))
	if err != nil || r.URL.RawQuery != "" {
		writeError(w, r, catalog.ErrItemInvalid)
		return
	}
	item, err := h.operator.Item(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if item.Target == nil {
		writeError(w, r, catalog.ErrItemMissing)
		return
	}
	reply := struct {
		mergeJobReply
		ErrorCode *string `json:"errorCode"`
	}{mergeJobReply: mergeJob(item)}
	httpkit.WriteJSON(w, http.StatusOK, reply)
}

func (h itemHandlers) detach(w http.ResponseWriter, r *http.Request) {
	id, version, err := parseItemMutation(w, r, "itemId", nil)
	tenant, e1 := ids.ParseTenantID(r.PathValue("tenantId"))
	product, e2 := ids.ParseProductID(r.PathValue("productId"))
	if err != nil || e1 != nil || e2 != nil {
		writeError(w, r, catalog.ErrItemInvalid)
		return
	}
	key := ids.OfferID{Tenant: tenant, Product: product}
	if err := h.operator.Detach(r.Context(), id, key, version, principalFrom(r).ID); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h itemHandlers) resolve(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string  `json:"action"`
		Target *string `json:"itemId"`
	}
	id, version, err := parseItemMutation(w, r, "id", &body)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var target *int64
	switch {
	case body.Action == "attach" && body.Target != nil:
		n, err := taxonomy.ParseItemID(*body.Target)
		if err != nil {
			writeError(w, r, catalog.ErrItemInvalid)
			return
		}
		target = &n
	case body.Action == "detach" && body.Target == nil:
	default:
		writeError(w, r, catalog.ErrItemInvalid)
		return
	}
	issue, err := h.operator.Resolve(r.Context(), id, version, target, principalFrom(r).ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, conflictReply(issue))
}
