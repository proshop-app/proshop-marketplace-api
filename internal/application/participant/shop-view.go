package participant

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// ShopSubscribers читает число подписчиков и состояние подписки покупателя.
type ShopSubscribers interface {
	Subscribers(context.Context, ids.TenantID, ids.UUID) (int, *bool, error)
}

// ShopView содержит публичную шапку магазина со сведениями о подписке.
type ShopView struct {
	ports.ShopHeader
	Subscribers int
	Subscribed  *bool
}

// ShopView читает публичную шапку и состояние подписки одним сценарием.
func (s *Service) ShopView(
	ctx context.Context,
	slug string,
	buyerID ids.UUID,
	subscriptions ShopSubscribers,
) (ShopView, error) {
	header, err := s.Shop(ctx, slug)
	if err != nil {
		return ShopView{}, err
	}
	count, subscribed, err := subscriptions.Subscribers(ctx, header.TenantID, buyerID)
	if err != nil {
		return ShopView{}, err
	}
	return ShopView{ShopHeader: header, Subscribers: count, Subscribed: subscribed}, nil
}

// ParticipationView читает текущее состояние участия или подаёт заявку.
func (s *Service) ParticipationView(ctx context.Context, id ids.TenantID, submit bool) (View, error) {
	if submit {
		return s.Submit(ctx, id)
	}
	return s.Get(ctx, id)
}
