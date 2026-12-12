package participant

import (
	"net/http"

	appparticipant "github.com/proshop-app/proshop-marketplace/internal/application/participant"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func respond(w http.ResponseWriter, r *http.Request, status int, view appparticipant.View, err error) {
	if err != nil {
		httpkit.WriteError(w, r, err)

		return
	}

	httpkit.WriteJSON(w, status, toParticipantJSON(view))
}
