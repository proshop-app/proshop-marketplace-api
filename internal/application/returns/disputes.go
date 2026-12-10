package returns

import (
	"context"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Dispute читает адресную карточку спора вместе с журналом магазина.
func (s *Service) Dispute(
	ctx context.Context, tenant ids.TenantID, id ids.UUID, operator string,
) (returns.Card, error) {
	projected, err := s.reader.Dispute(ctx, tenant, id)
	if err != nil {
		return returns.Card{}, err
	}
	card, err := s.shops.ReturnDispute(ctx, projected.Address, operator)
	card.PurchaseID = projected.PurchaseID
	return card, shopError(ctx, projected.Address, err)
}

// Photos выдаёт временные ссылки на фото существующего спора.
func (s *Service) Photos(
	ctx context.Context, tenant ids.TenantID, id ids.UUID, operator string,
) ([]ports.ReturnPhotoLink, error) {
	projected, err := s.reader.Dispute(ctx, tenant, id)
	if err != nil {
		return nil, err
	}
	photos, err := s.shops.ReturnPhotoLinks(ctx, projected.Address, operator)
	return photos, shopError(ctx, projected.Address, err)
}

// Resolve передаёт решение операторa магазину, который проверяет текущее состояние.
func (s *Service) Resolve(
	ctx context.Context, tenant ids.TenantID, id ids.UUID, decision ports.ResolveReturn,
) (returns.Card, error) {
	decision.Comment = strings.TrimSpace(decision.Comment)
	if !within(decision.Comment, returns.MaxCommentUnits) ||
		(decision.Outcome != "approve" && decision.Outcome != "uphold_rejection") {
		return returns.Card{}, returns.ErrInput
	}
	projected, err := s.reader.Dispute(ctx, tenant, id)
	if err != nil {
		return returns.Card{}, err
	}
	// Штатный переход магазина сравнивает ревизию. Локальный снимок может отставать от магазина.
	card, err := s.shops.ResolveReturn(ctx, projected.Address, decision)
	card.PurchaseID = projected.PurchaseID
	return card, shopError(ctx, projected.Address, err)
}
