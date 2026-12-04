package moderation

import (
	"context"
	"encoding/json"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// CaseView читает карточку даже когда предложение скрыто от покупателя.
type CaseView struct {
	Decision *moderation.Decision  `json:"decision"`
	Case     moderation.CaseState  `json:"case"`
	Offer    moderation.ReviewCard `json:"offer"`
	History  []moderation.Decision `json:"history"`
}

// ReviewCard сохраняет тип поля OfferView, объявленного в queries.go.
type ReviewCard = moderation.ReviewCard

// CaseDetails согласует дело, карточку и историю в одной транзакции.
func (s *Service) CaseDetails(ctx context.Context, id ids.UUID) (CaseView, error) {
	var result CaseView
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		c, err := tx.ModerationCases().Get(ctx, id)
		if err != nil {
			return err
		}
		result.Case = c.State()
		if result.Case.Card != nil {
			result.Offer = *result.Case.Card
		} else {
			result.Offer, err = reviewCard(ctx, tx, result.Case.TenantID, result.Case.ProductID)
			if err != nil {
				return err
			}
		}

		result.History, err = tx.ModerationDecisions().List(ctx, result.Case.TenantID, result.Case.ProductID)
		if err != nil {
			return err
		}
		for _, d := range result.History {
			if d.CaseID == result.Case.ID {
				result.Decision = &d
				break
			}
		}
		return nil
	})
	return result, err
}

func reviewCard(
	ctx context.Context,
	tx ports.Tx,
	tenant ids.TenantID,
	product ids.ProductID,
) (moderation.ReviewCard, error) {
	definition, err := tx.Taxonomy().Current(ctx)
	if err != nil {
		return moderation.ReviewCard{}, err
	}
	return reviewCardWithDefinition(ctx, tx, tenant, product, definition)
}

func reviewCardWithDefinition(
	ctx context.Context,
	tx ports.Tx,
	tenant ids.TenantID,
	product ids.ProductID,
	definition taxonomy.Definition,
) (moderation.ReviewCard, error) {
	state, err := tx.Offers().Offer(ctx, tenant, product)
	if err != nil {
		return moderation.ReviewCard{}, err
	}
	return reviewCardFromState(state, definition), nil
}

func reviewCardFromState(state ports.OfferState, definition taxonomy.Definition) moderation.ReviewCard {
	result := snapshotReviewCard(state)
	for _, categoryID := range result.Publication.CategoryPath {
		if category, _, ok := definition.Category(categoryID); ok {
			result.CategoryPath = append(result.CategoryPath, category.Name)
		}
	}
	return result
}

func snapshotReviewCard(state ports.OfferState) moderation.ReviewCard {
	p := state.Product.State()
	card := p.Card
	card.Publication.Attributes = card.Publication.CurrentAttributes()
	offer := catalog.ComposeOffer(state.Product, state.Signals, catalog.Seller{}, state.Verdict)
	result := moderation.ReviewCard{
		Name:         card.Name,
		Description:  card.Description,
		Image:        card.Image,
		Price:        offer.Price.Kopecks(),
		BasePrice:    offer.BasePrice.Kopecks(),
		CategoryID:   card.Publication.CategoryID,
		CategoryPath: []string{},
		Attributes:   card.Publication.Attributes,
		Publication:  card.Publication,
	}
	if result.Attributes == nil {
		result.Attributes = map[string]json.RawMessage{}
	}
	if state.Participant != nil {
		seller := state.Participant.State()
		result.Seller = moderation.ReviewSeller{Slug: seller.Slug, Name: seller.Name}
	}
	return result
}
