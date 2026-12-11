package http

import (
	"context"
	"net/http"

	appbuyer "github.com/proshop-app/proshop-marketplace/internal/application/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/domain/identity"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	buyerReturnsPath   = "/api/v1/checkout/{checkoutId}/returns"
	buyerReturnPath    = buyerReturnsPath + "/{tenantId}/{returnId}"
	buyerPhotoPath     = buyerReturnPath + "/photos"
	buyerUploadPath    = buyerReturnsPath + "/uploads/{tenantId}"
	returnPickupPath   = buyerReturnsPath + "/pickup-points/{tenantId}"
	returnDisputesPath = "/api/v1/operator/return-disputes"
	returnDisputePath  = returnDisputesPath + "/{tenantId}/{returnId}"
)

func returnRoutes(deps Deps, operator routeGuard) []route {
	signedIn := func(next http.HandlerFunc) http.HandlerFunc {
		return buyerGuard(purchaseReturnBuyer(deps.Auth), next)
	}
	h := returnHandlers{service: deps.Returns}
	return []route{
		{writeRequest, http.MethodPost, buyerReturnsPath, signedIn(h.submit)},
		{readRequest, http.MethodGet, buyerReturnsPath, signedIn(h.list)},
		{readRequest, http.MethodGet, buyerReturnPath, signedIn(h.get)},
		{readRequest, http.MethodGet, returnPickupPath, signedIn(h.pickupPoints)},
		{readRequest, http.MethodGet, buyerPhotoPath, signedIn(h.buyerPhotos)},
		{writeRequest, http.MethodPost, buyerUploadPath, signedIn(h.upload)},
		{readRequest, http.MethodGet, returnDisputesPath, operator(h.disputes)},
		{readRequest, http.MethodGet, returnDisputePath, operator(h.dispute)},
		{readRequest, http.MethodGet, returnDisputePath + "/photos", operator(h.photos)},
		{writeRequest, http.MethodPost, returnDisputePath + "/resolve", operator(h.resolve)},
	}
}

// Возврат доступен только владельцу покупки. Её buyer_id уже ссылается на покупателя,
// поэтому отдельное чтение карточки покупателя перед запросом к покупке лишнее.
func purchaseReturnBuyer(auth *appbuyer.Auth) func(context.Context, string) (ids.UUID, error) {
	return func(ctx context.Context, token string) (ids.UUID, error) {
		id, err := auth.BuyerIDFromAccess(ctx, token)
		if err != nil {
			return "", err
		}
		if _, err := ids.ParseUUID(string(id)); err != nil {
			return "", identity.ErrUnauthorized
		}
		return id, nil
	}
}
