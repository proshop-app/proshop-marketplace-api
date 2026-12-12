package checkout

import (
	"bytes"
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	checkoutview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/checkout/view"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

type quoteRequestJSON struct {
	City            string `json:"city"`
	Carrier         string `json:"carrier"`
	PickupPointCode string `json:"pickupPointCode"`
}

type createOrdersJSON struct {
	Contact checkout.Contact `json:"contact"`
}

// paymentResponse сохраняет отказ middleware, чтобы касса всегда отвечала в браузерном формате.
type paymentResponse struct {
	header http.Header
	body   bytes.Buffer
	status int
}

type paymentFailure struct {
	Checkout *checkoutview.CheckoutJSON `json:"checkout,omitempty"`
	Error    httpkit.ErrorDetail        `json:"error"`
}
