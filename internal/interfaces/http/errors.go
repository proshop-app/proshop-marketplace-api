package http

import (
	"errors"
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

type errorBody struct {
	Weeks    []string            `json:"weeks,omitempty"`
	Case     *moderationCaseJSON `json:"case,omitempty"`
	Error    httpkit.ErrorDetail `json:"error"`
	Checkout *checkoutJSON       `json:"checkout,omitempty"`
	Event    *parkedEventJSON    `json:"event,omitempty"`
}

// writeError отвечает ошибкой по таблице; внутренние ошибки не раскрываются клиенту.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	writeErrorWithState(w, r, err, nil, nil)
}

func writeErrorWithEvent(w http.ResponseWriter, r *http.Request, err error, state *parkedEventJSON) {
	writeErrorWithState(w, r, err, nil, state)
}

func writeErrorWithState(
	w http.ResponseWriter,
	r *http.Request,
	err error,
	state *checkoutJSON,
	event *parkedEventJSON,
) {

	httpkit.WriteErrorWith(w, r, err, func(err error, body *httpkit.ErrorBody) {
		if state != nil {
			body.Checkout = state
		}
		if event != nil {
			body.Event = event
		}
		var conflict *moderation.CaseConflict
		if errors.As(err, &conflict) {
			current := caseJSON(conflict.Current)
			body.Case = &current
		}
		var capacity *promotion.CapacityError
		if errors.As(err, &capacity) {
			body.Weeks = capacity.Weeks
		}
	})
}
