package moderation

import (
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

type moderationCaseJSON struct {
	moderation.CaseState
	OfferID string                  `json:"offerId"`
	Offer   moderationOfferSummary  `json:"offer"`
	Seller  moderation.ReviewSeller `json:"seller"`
}

type moderationOfferSummary struct {
	Name  string         `json:"name"`
	Image string         `json:"image"`
	Price httpkit.Rubles `json:"price"`
}

type moderationOfferJSON struct {
	moderation.ReviewCard
	Price     httpkit.Rubles `json:"price"`
	BasePrice httpkit.Rubles `json:"basePrice"`
}

type moderationRequest struct {
	OfferID         string `json:"offerId"`
	ExpectedVersion int64  `json:"expectedVersion"`
	Reason          string `json:"reason"`
	Note            string `json:"note"`
	Text            string `json:"text"`
	Code            string `json:"code"`
	Message         string `json:"message"`
}
