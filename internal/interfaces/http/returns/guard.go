package returns

import (
	"context"
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/domain/identity"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Возврат доступен только владельцу покупки. Её buyer_id уже ссылается на покупателя,
// поэтому отдельное чтение карточки покупателя перед запросом к покупке лишнее.
func purchaseReturnGuard(
	identify func(context.Context, string) (ids.UUID, error), next http.HandlerFunc,
) http.HandlerFunc {
	current := func(ctx context.Context, token string) (ids.UUID, error) {
		id, err := identify(ctx, token)
		if err != nil {
			return "", err
		}
		if _, err := ids.ParseUUID(string(id)); err != nil {
			return "", identity.ErrUnauthorized
		}
		return id, nil
	}
	return httpkit.BuyerGuard(current, next)
}

// Buyer и следующие значения описывают цепочки защиты маршрута.
func (h *Handlers) Buyer(next http.HandlerFunc) http.HandlerFunc {
	identify := func(ctx context.Context, token string) (ids.UUID, error) {
		return h.access.BuyerIDFromAccess(ctx, token)
	}
	return purchaseReturnGuard(identify, next)
}

// AdmittedBuyer проверяет право чтения возвратов и общий лимит.
func (h *Handlers) AdmittedBuyer(next http.HandlerFunc) http.HandlerFunc {
	identify := func(ctx context.Context, token string) (ids.UUID, error) {
		return h.access.BuyerIDFromAccessAfter(ctx, token, h.service.AdmitReadOptions)
	}
	return purchaseReturnGuard(identify, next)
}
