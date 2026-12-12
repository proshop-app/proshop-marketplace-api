// Package request разбирает параметры HTTP-запросов оформления.
package request

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// CheckoutID разбирает идентификатор покупки из параметра пути.
func CheckoutID(r *http.Request) (ids.UUID, error) {
	id, err := ids.ParseUUID(r.PathValue("checkoutId"))
	if err != nil {
		return "", checkout.ErrNotFound.Wrap(err)
	}
	return id, nil
}
