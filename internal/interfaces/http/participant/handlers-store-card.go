package participant

import (
	"net/http"
	"strconv"

	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	participantview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/participant/view"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	shopDefaultLimit = 20
	shopDirectoryTag = "shops-directory-"
)

func (h *Handlers) syncSettings(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseTenantID(r.PathValue("tenantId"))
	if err == nil {
		err = h.service.SyncSettings(r.Context(), id)
	}
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handlers) storeCard(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseTenantID(r.PathValue("tenantId"))
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	result, err := h.service.StorePageSummary(r.Context(), id)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, result)
}

func (h *Handlers) moderateCard(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseTenantID(r.PathValue("tenantId"))
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	body := hideCardJSON{Key: r.PathValue("key")}
	hide := r.Method == http.MethodPost
	if hide {
		if err := httpkit.ReadJSON(w, r, &body); err != nil {
			httpkit.WriteError(w, r, err)
			return
		}
	}
	result, err := h.service.ModerateCard(r.Context(), id, body.Key, hide, participant.Decision{
		Operator: httpkit.Principal(r),
		Note:     body.Reason,
	})
	respond(w, r, http.StatusOK, result, err)
}

// Shop возвращает публичную шапку магазина.
func (h *Handlers) Shop(w http.ResponseWriter, r *http.Request) {
	w.Header().Add("Vary", "Cookie, Authorization")
	id := httpkit.BuyerID(r.Context())
	view, err := h.service.ShopView(r.Context(), r.PathValue("slug"), id, h.buyerFeatures)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	result := shopHeaderJSON{
		ShopHeader:  view.ShopHeader,
		Subscribers: view.Subscribers,
		Subscribed:  view.Subscribed,
	}

	if id != "" {
		w.Header().Set("Cache-Control", "private, no-store")
		httpkit.WriteJSON(w, http.StatusOK, result)
		return
	}
	writeShopJSON(w, r, result)
}

// Shops возвращает страницу магазинов.
func (h *Handlers) Shops(w http.ResponseWriter, r *http.Request) {
	limit, offset, err := httpkit.ParsePage(r.URL.Query(), shopDefaultLimit, true)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	result, err := h.service.Shops(r.Context(), r.URL.Query().Get("category"), limit, offset)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	body := shopPageJSON{
		Items:  participantview.ShopCards(result.Items),
		Total:  result.Total,
		Limit:  result.Limit,
		Offset: result.Offset,
	}
	writeShopJSON(w, r, body)
}

func (h *Handlers) shopDirectory(w http.ResponseWriter, r *http.Request) {
	var previous int64
	if raw := r.URL.Query().Get("since"); raw != "" {
		var err error
		previous, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || previous <= 0 {
			httpkit.WriteError(w, r, httpkit.ErrInvalidQuery)
			return
		}
	}
	result, err := h.service.ShopDirectory(r.Context(), previous)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	if previous > result.Revision {
		httpkit.WriteError(w, r, httpkit.ErrInvalidQuery)
		return
	}
	etag := `"` + shopDirectoryTag + strconv.FormatInt(result.Revision, 10) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-store")
	if previous == result.Revision {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, result)
}
