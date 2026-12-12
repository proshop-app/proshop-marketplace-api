package participant

import (
	"net/http"
	"strconv"

	appparticipant "github.com/proshop-app/proshop-marketplace/internal/application/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	page := participant.Page{
		Limit: appparticipant.MaxPageLimit,
		Trust: r.URL.Query().Get("trust"),
		Stage: participant.Stage(r.URL.Query().Get("stage")),
	}
	if raw := r.URL.Query().Get("queue"); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			httpkit.WriteError(w, r, httpkit.ErrInvalidQuery)
			return
		}
		page.Queue = value
	}

	limit, offset, err := httpkit.ParsePage(r.URL.Query(), page.Limit, false)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	page.Limit, page.Offset = limit, offset

	list, err := h.service.List(r.Context(), page)
	if err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	if page.Limit <= 0 || page.Limit > appparticipant.MaxPageLimit {
		page.Limit = appparticipant.MaxPageLimit
	}

	body := participantListJSON{
		Items:  make([]participantJSON, 0, len(list.Items)),
		Total:  list.Total,
		Limit:  page.Limit,
		Offset: max(page.Offset, 0),
	}
	for _, view := range list.Items {
		body.Items = append(body.Items, toParticipantJSON(view))
	}

	httpkit.WriteJSON(w, http.StatusOK, body)
}

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	var body createParticipantJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	tenantID, err := ids.ParseTenantID(body.TenantID)
	if err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	view, err := h.service.Create(r.Context(), appparticipant.CreateCommand{
		TenantID: tenantID,
		Name:     body.Name,
		Operator: httpkit.Principal(r),
	})
	respond(w, r, http.StatusCreated, view, err)
}

func (h *Handlers) get(w http.ResponseWriter, r *http.Request) {
	h.withTenant(w, r, func(tenantID ids.TenantID) (appparticipant.View, error) {
		return h.service.Get(r.Context(), tenantID)
	})
}

func (h *Handlers) withTenant(
	w http.ResponseWriter,
	r *http.Request,
	run func(ids.TenantID) (appparticipant.View, error),
) {
	tenantID, err := ids.ParseTenantID(r.PathValue("tenantId"))
	if err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	view, err := run(tenantID)
	respond(w, r, http.StatusOK, view, err)
}

func (h *Handlers) delivery(w http.ResponseWriter, r *http.Request) {
	var body participantDeliveryJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	h.withTenant(w, r, func(tenantID ids.TenantID) (appparticipant.View, error) {
		return h.service.SetDelivery(r.Context(), tenantID, body.Delivery, body.Version)
	})
}
