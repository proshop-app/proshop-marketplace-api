// Package delivery обслуживает HTTP-списки городов, перевозчиков и пунктов выдачи.
package delivery

import (
	"context"

	appdelivery "github.com/proshop-app/proshop-marketplace/internal/application/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Dependencies содержит сценарии и настройки, нужные обработчикам контекста.
type Dependencies struct {
	Directory      directoryScenarios
	Checkouts      ports.CheckoutBuyerReader
	Cities         serviceScenarios
	TrustedProxies int
}

// Handlers обрабатывает HTTP-запросы контекста.
type Handlers struct {
	directory      directoryScenarios
	checkouts      ports.CheckoutBuyerReader
	service        serviceScenarios
	trustedProxies int
}

type directoryScenarios interface {
	Carriers() []delivery.CarrierInfo
	CheckoutPoints(
		ctx context.Context,
		checkouts ports.CheckoutBuyerReader,
		buyerID ids.UUID,
		checkoutID ids.UUID,
		query appdelivery.PickupQuery,
	) (delivery.PickupArea, error)
	Query(ctx context.Context, query appdelivery.PickupQuery) (delivery.PickupArea, error)
}

type serviceScenarios interface {
	Detect(ctx context.Context, ip string) (ports.DetectedCity, error)
	Suggest(ctx context.Context, ip string, value string) ([]ports.CitySuggestion, error)
}

// New собирает обработчики из зависимостей контекста.
func New(deps Dependencies) *Handlers {
	return &Handlers{
		directory:      deps.Directory,
		checkouts:      deps.Checkouts,
		service:        deps.Cities,
		trustedProxies: deps.TrustedProxies,
	}
}
