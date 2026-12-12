package http

import (
	"net/http"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	appreturns "github.com/proshop-app/proshop-marketplace/internal/application/returns"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type returnHandlers struct {
	service *appreturns.Service
}

type returnGroupJSON struct {
	TenantID ids.TenantID         `json:"tenantId"`
	ID       ids.UUID             `json:"id"`
	Return   *returns.Record      `json:"return,omitempty"`
	Error    *httpkit.ErrorDetail `json:"error,omitempty"`
}

type returnSubmissionJSON struct {
	Groups []returnGroupJSON `json:"groups"`
}

func (h returnHandlers) submit(w http.ResponseWriter, r *http.Request) {
	buyer, purchase, key, err := returnSubmissionIDs(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var body appreturns.Submission
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	results, err := h.service.Submit(r.Context(), buyer, purchase, key, body)
	returnResponseJSON(w, r, http.StatusOK, submissionJSON(results), err)
}

func (h returnHandlers) upload(w http.ResponseWriter, r *http.Request) {
	buyer, purchase, key, err := returnSubmissionIDs(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	tenant, err := ids.ParseTenantID(r.PathValue("tenantId"))
	if err != nil {
		writeError(w, r, returns.ErrNotFound)
		return
	}
	encoding := r.Header.Get("Content-Encoding")
	if encoding != "" && encoding != "identity" {
		writeError(w, r, returns.ErrPhoto)
		return
	}
	file := ports.ReturnUpload{
		Body:        r.Body,
		Size:        r.ContentLength,
		ContentType: r.Header.Get("Content-Type"),
	}
	photo, err := h.service.Upload(r.Context(), buyer, purchase, key, tenant, file)
	returnResponseJSON(w, r, http.StatusCreated, photo, err)
}

func (h returnHandlers) list(w http.ResponseWriter, r *http.Request) {
	purchase, err := checkoutPathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	query := r.URL.Query()
	page, err := h.service.List(r.Context(), BuyerID(r.Context()), purchase, query.Get("cursor"), query.Get("limit"))
	returnResponseJSON(w, r, http.StatusOK, returnPageView(page), err)
}

func (h returnHandlers) get(w http.ResponseWriter, r *http.Request) {
	purchase, err := checkoutPathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	tenant, id, err := returnPathIDs(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	record, err := h.service.Get(r.Context(), BuyerID(r.Context()), purchase, tenant, id)
	returnResponseJSON(w, r, http.StatusOK, record, err)
}

func (h returnHandlers) buyerPhotos(w http.ResponseWriter, r *http.Request) {
	purchase, err := checkoutPathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	tenant, id, err := returnPathIDs(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	photos, err := h.service.BuyerPhotos(r.Context(), BuyerID(r.Context()), purchase, tenant, id)
	returnResponseJSON(w, r, http.StatusOK, photos, err)
}

func returnSubmissionIDs(r *http.Request) (buyer, purchase, key ids.UUID, err error) {
	purchase, err = checkoutPathID(r)
	if err != nil {
		return "", "", "", err
	}
	key, err = ids.ParseUUID(strings.TrimSpace(r.Header.Get("Idempotency-Key")))
	if err != nil {
		return "", "", "", returns.ErrInput.WithMessage("Укажите UUID в Idempotency-Key")
	}
	return BuyerID(r.Context()), purchase, key, nil
}

func returnPathIDs(r *http.Request) (ids.TenantID, ids.UUID, error) {
	tenant, tenantErr := ids.ParseTenantID(r.PathValue("tenantId"))
	id, idErr := ids.ParseUUID(r.PathValue("returnId"))
	if tenantErr != nil || idErr != nil {
		return "", "", returns.ErrNotFound
	}
	return tenant, id, nil
}

func submissionJSON(results []appreturns.GroupResult) returnSubmissionJSON {
	groups := make([]returnGroupJSON, 0, len(results))
	for _, result := range results {
		group := returnGroupJSON{
			TenantID: result.TenantID,
			ID:       result.ID,
			Return:   result.Return,
		}
		if result.Err != nil {
			detail := httpkit.PublicError(result.Err)
			group.Error = &detail
		}
		groups = append(groups, group)
	}
	return returnSubmissionJSON{Groups: groups}
}

func returnResponseJSON(w http.ResponseWriter, r *http.Request, status int, data any, err error) {
	w.Header().Set("Cache-Control", "private, no-store")
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpkit.WriteJSON(w, status, data)
}
