package searchfeedback

import (
	"encoding/json"
)

type searchFeedbackInput struct {
	Kind     string          `json:"kind"`
	Receipt  string          `json:"receipt"`
	OfferID  json.RawMessage `json:"offerId"`
	OfferIDs json.RawMessage `json:"offerIds"`
}

// Response представляет результат приёма события поиска.
type Response struct {
	Data bool `json:"data"`
}
