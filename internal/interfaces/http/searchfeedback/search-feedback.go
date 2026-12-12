package searchfeedback

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/application/searchfeedback"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const searchBuyerTimeout = 75 * time.Millisecond

func readSearchFeedback(w http.ResponseWriter, r *http.Request) (ports.SearchFeedback, error) {
	var body searchFeedbackInput
	if err := httpkit.DecodeLimited(w, r, &body, searchfeedback.MaxBodyBytes); err != nil {
		return ports.SearchFeedback{}, err
	}
	if !searchfeedback.ValidReceipt(body.Receipt) {
		return ports.SearchFeedback{}, searchfeedback.ErrInvalid
	}
	event := ports.SearchFeedback{Kind: body.Kind, Receipt: body.Receipt}
	switch body.Kind {
	case searchfeedback.Click:
		if body.OfferIDs != nil || json.Unmarshal(body.OfferID, &event.OfferID) != nil || !validOfferID(event.OfferID) {
			return ports.SearchFeedback{}, searchfeedback.ErrInvalid
		}
	case searchfeedback.Impression:
		if body.OfferID != nil || json.Unmarshal(body.OfferIDs, &event.OfferIDs) != nil ||
			len(event.OfferIDs) == 0 || len(event.OfferIDs) > searchfeedback.MaxImpressions {
			return ports.SearchFeedback{}, searchfeedback.ErrInvalid
		}
		for _, id := range event.OfferIDs {
			if !validOfferID(id) {
				return ports.SearchFeedback{}, searchfeedback.ErrInvalid
			}
		}
	default:
		return ports.SearchFeedback{}, searchfeedback.ErrInvalid
	}
	return event, nil
}

func validOfferID(id string) bool {
	_, err := ids.ParseOfferID(id)
	return err == nil
}
