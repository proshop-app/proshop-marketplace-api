package returns

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	appreturns "github.com/proshop-app/proshop-marketplace/internal/application/returns"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	checkoutrequest "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/checkout/request"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (h Handlers) submit(w http.ResponseWriter, r *http.Request) {
	buyer, purchase, key, err := returnSubmissionIDs(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	var body appreturns.Submission
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	results, err := h.service.Submit(r.Context(), buyer, purchase, key, body)
	httpkit.Respond(w, r, http.StatusOK, submissionJSON(results), err)
}

func (h Handlers) upload(w http.ResponseWriter, r *http.Request) {
	buyer, purchase, key, err := returnSubmissionIDs(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	tenant, err := ids.ParseTenantID(r.PathValue("tenantId"))
	if err != nil {
		httpkit.WriteError(w, r, returns.ErrNotFound)
		return
	}
	encoding := r.Header.Get("Content-Encoding")
	if encoding != "" && encoding != "identity" {
		httpkit.WriteError(w, r, returns.ErrPhoto)
		return
	}
	file := ports.ReturnUpload{
		Body:        r.Body,
		Size:        r.ContentLength,
		ContentType: r.Header.Get("Content-Type"),
	}
	photo, err := h.service.Upload(r.Context(), buyer, purchase, key, tenant, file)
	httpkit.Respond(w, r, http.StatusCreated, photo, err)
}

func (h Handlers) list(w http.ResponseWriter, r *http.Request) {
	purchase, err := checkoutrequest.CheckoutID(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	query := r.URL.Query()
	page, err := h.service.List(
		r.Context(),
		httpkit.BuyerID(r.Context()),
		purchase,
		query.Get("cursor"),
		query.Get("limit"),
	)
	httpkit.Respond(w, r, http.StatusOK, returnPageView(page), err)
}

func (h Handlers) get(w http.ResponseWriter, r *http.Request) {
	purchase, err := checkoutrequest.CheckoutID(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	tenant, id, err := returnPathIDs(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	record, err := h.service.Get(r.Context(), httpkit.BuyerID(r.Context()), purchase, tenant, id)
	httpkit.Respond(w, r, http.StatusOK, record, err)
}

func (h Handlers) buyerPhotos(w http.ResponseWriter, r *http.Request) {
	purchase, err := checkoutrequest.CheckoutID(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	tenant, id, err := returnPathIDs(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	photos, err := h.service.BuyerPhotos(r.Context(), httpkit.BuyerID(r.Context()), purchase, tenant, id)
	httpkit.Respond(w, r, http.StatusOK, photos, err)
}
