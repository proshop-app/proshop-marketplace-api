package searchfeedback

import (
	"context"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// AccessBuyer определяет покупателя по access-токену.
type AccessBuyer interface {
	BuyerIDFromAccess(context.Context, string) (ids.UUID, error)
}

// Submit проверяет лимит до чтения привязки покупателя и отправки в поиск.
func (f *Feedback) Submit(
	ctx context.Context,
	address string,
	event ports.SearchFeedback,
	buyerKey func() string,
) bool {
	if f == nil || !f.Allow(ctx, address) {
		return false
	}
	if event.Kind == Click {
		event.BuyerKey = buyerKey()
	}
	return f.Record(ctx, event)
}

// FromAccess вычисляет псевдоним в отведённом бюджете.
func (k *BuyerKeys) FromAccess(ctx context.Context, auth AccessBuyer, token string, budget time.Duration) string {
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	id, err := auth.BuyerIDFromAccess(ctx, token)
	if err != nil || ctx.Err() != nil {
		return ""
	}
	return k.Key(id)
}
