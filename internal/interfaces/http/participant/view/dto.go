// Package view собирает транспортные карточки магазинов.
package view

import (
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

// ShopCardJSON отделяет денежный контракт витрины от служебной карточки магазина.
type ShopCardJSON struct {
	ports.ShopCard
	FromPrice *httpkit.Rubles `json:"fromPrice"`
}
