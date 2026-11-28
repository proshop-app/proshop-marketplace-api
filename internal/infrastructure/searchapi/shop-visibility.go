package searchapi

import (
	"context"
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

// SetShopVisibility публикует одну дельту справочника.
func (x *Index) SetShopVisibility(ctx context.Context, change ports.ShopOfferVisibility) error {
	payload := struct {
		ContractVersion int `json:"contractVersion"`
		ports.ShopOfferVisibility
	}{
		ContractVersion:     contractVersion,
		ShopOfferVisibility: change,
	}
	_, err := x.request(ctx, http.MethodPost, "/shop-visibility", payload, nil)
	return err
}
