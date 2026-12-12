package reference

import (
	"context"
	"errors"
	"net/http"

	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func (h *Handlers) review(w http.ResponseWriter, r *http.Request) {
	// Бюджет начинается до декодирования и ожидания блокировки словаря.
	ctx, cancel := context.WithTimeout(r.Context(), ReviewTimeout)
	defer cancel()
	r = r.WithContext(ctx)
	revision, err := dictionaryRevisionOf(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	command, err := decodeReferenceReview(w, r)
	if err == nil {
		command.Dictionary = r.PathValue("dict")
		command.IfMatch = revision
		command.Meta.Actor = httpkit.Principal(r).ID
		command.Meta.Source = reference.SourceOperator
	}
	var result appreference.ReviewResult
	if err == nil {
		result, err = h.service.Review(ctx, command)
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			err = ErrReferenceReviewTimeout
		}
		httpkit.WriteError(w, r, err)
		return
	}
	w.Header().Set("ETag", dictionaryRevisionETag(result.Revision))
	w.Header().Set("Cache-Control", "no-store")
	httpkit.WriteJSON(w, http.StatusOK, referenceReviewResponse{
		SchemaVersion: appreference.SchemaVersion,
		Dictionary:    result.Dictionary,
		Revision:      result.Revision,
		Changed:       result.Changed,
	})
}
