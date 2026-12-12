package promotion

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	apppromotion "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func (h *Handlers) campaign(w http.ResponseWriter, r *http.Request) {
	id, err := promotionID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	state, err := h.service.Get(r.Context(), promotionAccess(r), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	body := campaignMoneyResponse(r, state)
	httpkit.WriteJSON(w, http.StatusOK, body)
}

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	var raw json.RawMessage
	if err := httpkit.ReadJSON(w, r, &raw); err != nil {
		writeError(w, r, err)
		return
	}
	access := promotionAccess(r)
	body, err := decodePromotion(raw, apppromotion.CampaignInput{}, access.TenantID != "")
	if err != nil {
		writeError(w, r, err)
		return
	}
	state, err := h.service.CreateCampaign(r.Context(), access, body)
	if err != nil {
		writeError(w, r, err)
		return
	}
	result := campaignMoneyResponse(r, state)
	httpkit.WriteJSON(w, http.StatusCreated, result)
}

func (h *Handlers) edit(w http.ResponseWriter, r *http.Request) {
	id, err := promotionID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var patch promotionPatch
	if err := httpkit.ReadJSON(w, r, &patch); err != nil {
		writeError(w, r, err)
		return
	}
	access := promotionAccess(r)
	state, err := h.service.EditCampaign(
		r.Context(),
		access,
		id,
		patch.ExpectedVersion,
		func(input apppromotion.CampaignInput) (apppromotion.CampaignInput, error) {
			return decodePromotion(patch.Changes, input, access.TenantID != "")
		},
	)
	if err != nil {
		writeError(w, r, err)
		return
	}
	result := campaignMoneyResponse(r, state)
	httpkit.WriteJSON(w, http.StatusOK, result)
}

func (h *Handlers) decide(w http.ResponseWriter, r *http.Request) {
	id, err := promotionID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	body, err := readPromotionDecision(w, r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	access := promotionAccess(r)
	if access.TenantID != "" {
		switch {
		case strings.HasSuffix(r.URL.Path, "/submit"):
			body.Action = promotion.Submit
		case strings.HasSuffix(r.URL.Path, "/revise"):
			body.Action = promotion.Revise
		default:
			body.Action = promotion.Stop
		}
	}
	command := apppromotion.Command{
		Action:          body.Action,
		ExpectedVersion: body.ExpectedVersion,
		Note:            body.Note,
		ERID:            body.ERID,
		Payment: promotion.Payment{
			Refund: promotion.RefundRecord{
				Amount:   money.FromKopecks(body.Refund.AmountKopecks),
				On:       body.Refund.On,
				Document: body.Refund.Document,
				Note:     body.Refund.Note,
			},
			Amount:   money.FromKopecks(body.Payment.AmountKopecks),
			PaidOn:   body.Payment.PaidOn,
			Document: body.Payment.Document,
			Note:     body.Payment.Note,
		},
	}
	state, err := h.service.Decide(r.Context(), access, id, command)
	if err != nil {
		writeError(w, r, err)
		return
	}
	result := campaignMoneyResponse(r, state)
	httpkit.WriteJSON(w, http.StatusOK, result)
}

func (h *Handlers) delete(w http.ResponseWriter, r *http.Request) {
	id, err := promotionID(r)
	if err == nil {
		err = h.service.Delete(r.Context(), promotionAccess(r), id)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	httpkit.WriteErrorWith(w, r, err, func(err error, body *httpkit.ErrorBody) {
		var capacity *promotion.CapacityError
		if errors.As(err, &capacity) {
			body.Weeks = capacity.Weeks
		}
	})
}
