package http

import (
	"context"
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	"github.com/proshop-app/proshop-marketplace/internal/domain/identity"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	buyerReturnsPath   = "/api/v1/checkout/{checkoutId}/returns"
	buyerReturnPath    = buyerReturnsPath + "/{tenantId}/{returnId}"
	buyerPhotoPath     = buyerReturnPath + "/photos"
	buyerUploadPath    = buyerReturnsPath + "/uploads/{tenantId}"
	returnPickupPath   = buyerReturnsPath + "/pickup-points/{tenantId}"
	returnCarriersPath = buyerReturnsPath + "/carriers/{tenantId}"
	returnDisputesPath = "/api/v1/operator/return-disputes"
	returnDisputePath  = returnDisputesPath + "/{tenantId}/{returnId}"
)

func returnRoutes(deps Deps, operator routeGuard) []route {
	signedIn := func(next http.HandlerFunc) http.HandlerFunc {
		return purchaseReturnGuard(deps.Auth.BuyerIDFromAccess, next)
	}
	readBuyer := func(ctx context.Context, token string) (ids.UUID, error) {
		return deps.Auth.BuyerIDFromAccessAfter(ctx, token, deps.Returns.AdmitReadOptions)
	}
	admitted := func(next http.HandlerFunc) http.HandlerFunc {
		return privateBuyer(purchaseReturnGuard(readBuyer, next))
	}
	h := returnHandlers{service: deps.Returns}
	return []route{
		{httpkit.WriteRequest, http.MethodPost, buyerReturnsPath, signedIn(h.submit)},
		{httpkit.ReadRequest, http.MethodGet, buyerReturnsPath, privateBuyer(signedIn(h.list))},
		{httpkit.ReadRequest, http.MethodGet, buyerReturnPath, privateBuyer(signedIn(h.get))},
		{httpkit.ReadRequest, http.MethodGet, returnPickupPath, admitted(h.pickupPoints)},
		{httpkit.ReadRequest, http.MethodGet, returnCarriersPath, admitted(h.carriers)},
		{httpkit.ReadRequest, http.MethodGet, buyerPhotoPath, signedIn(h.buyerPhotos)},
		{httpkit.WriteRequest, http.MethodPost, buyerUploadPath, signedIn(h.upload)},
		{httpkit.ReadRequest, http.MethodGet, returnDisputesPath, operator(h.disputes)},
		{httpkit.ReadRequest, http.MethodGet, returnDisputePath, operator(h.dispute)},
		{httpkit.ReadRequest, http.MethodGet, returnDisputePath + "/photos", operator(h.photos)},
		{httpkit.WriteRequest, http.MethodPost, returnDisputePath + "/resolve", operator(h.resolve)},
	}
}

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
	return buyerGuard(current, next)
}
