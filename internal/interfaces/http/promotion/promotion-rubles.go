package promotion

import (
	"net/http"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func internalMoneyContract(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/api/v1/internal/")
}

func readPromotionDecision(w http.ResponseWriter, r *http.Request) (promotionDecisionInput, error) {
	var result promotionDecisionInput
	if internalMoneyContract(r) {
		err := httpkit.ReadJSON(w, r, &result)
		return result, err
	}
	var body promotionDecisionRublesInput
	if err := httpkit.ReadJSON(w, r, &body); err != nil {
		return result, err
	}
	result = promotionDecisionInput{
		Action:          body.Action,
		ExpectedVersion: body.ExpectedVersion,
		Note:            body.Note,
		ERID:            body.ERID,
		Refund: promotionRefundJSON{
			AmountKopecks: int64(body.Refund.AmountRubles),
			On:            body.Refund.On,
			Document:      body.Refund.Document,
			Note:          body.Refund.Note,
		},
		Payment: promotionPaymentJSON{
			AmountKopecks: int64(body.Payment.AmountRubles),
			PaidOn:        body.Payment.PaidOn,
			Document:      body.Payment.Document,
			Note:          body.Payment.Note,
		},
	}
	return result, nil
}
