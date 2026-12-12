package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	apprefund "github.com/proshop-app/proshop-marketplace/internal/application/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	moneyRefundsPath = "/api/v1/operator/money-refunds"
	moneyRefundPath  = moneyRefundsPath + "/{id}"
)

type moneyRefundHandlers struct {
	service *apprefund.Service
}

type moneyRefundRetryJSON struct {
	CommandID       ids.UUID `json:"commandId"`
	ExpectedVersion int64    `json:"expectedVersion"`
}

func moneyRefundRoutes(deps Deps, operator, namedOperator routeGuard) []route {
	h := moneyRefundHandlers{service: deps.MoneyRefunds}
	return []route{
		{httpkit.ReadRequest, http.MethodGet, moneyRefundsPath, operator(privateBuyer(h.list))},
		{httpkit.ReadRequest, http.MethodGet, moneyRefundPath, operator(privateBuyer(h.detail))},
		{httpkit.WriteRequest, http.MethodPost, moneyRefundPath + "/retry", namedOperator(privateBuyer(h.retry))},
	}
}

func (h moneyRefundHandlers) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, err := h.service.List(r.Context(), q.Get("state"), q.Get("tenantId"), q.Get("after"), q.Get("limit"))
	returnResponseJSON(w, r, http.StatusOK, page, err)
}

func (h moneyRefundHandlers) detail(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseUUID(r.PathValue("id"))
	if err != nil {
		writeError(w, r, moneyrefund.ErrNotFound)
		return
	}
	q := r.URL.Query()
	detail, err := h.service.Detail(r.Context(), id, q.Get("attemptsBefore"), q.Get("attemptsLimit"))
	returnResponseJSON(w, r, http.StatusOK, detail, err)
}

func (h moneyRefundHandlers) retry(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseUUID(r.PathValue("id"))
	if err != nil {
		writeError(w, r, moneyrefund.ErrNotFound)
		return
	}
	var body moneyRefundRetryJSON
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	commandID, err := ids.ParseUUID(string(body.CommandID))
	if err != nil || body.ExpectedVersion < 1 {
		writeError(w, r, moneyrefund.ErrQuery)
		return
	}
	command := ports.RefundCommand{
		ID:              commandID,
		RefundID:        id,
		ExpectedVersion: body.ExpectedVersion,
		Actor:           principalFrom(r).ID,
	}
	result, err := h.service.Retry(r.Context(), command)
	returnResponseJSON(w, r, http.StatusAccepted, result, err)
}
