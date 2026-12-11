package returns

import (
	"slices"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// ShipmentCreation сообщает видимую стадию оформления отправления.
type ShipmentCreation struct {
	State string `json:"state"`
}

// Shipment содержит публичные реквизиты отправления магазина.
type Shipment struct {
	ID              string    `json:"id"`
	Carrier         string    `json:"carrier"`
	Status          string    `json:"status"`
	StatusChangedAt time.Time `json:"statusChangedAt"`
	Number          string    `json:"number,omitempty"`
	TrackingURL     string    `json:"trackingUrl,omitempty"`
	Handover        *Handover `json:"handover,omitempty"`
}

// Handover содержит реквизиты и инструкцию сдачи только для карточки.
type Handover struct {
	Number       string      `json:"number"`
	Code         string      `json:"code,omitempty"`
	PickupPoint  PickupPoint `json:"pickupPoint"`
	ShipByAt     *time.Time  `json:"shipByAt,omitempty"`
	Instructions string      `json:"instructions"`
}

// Receipt хранит публичный итог приёмки из снимка.
type Receipt struct {
	AcceptedAt time.Time     `json:"acceptedAt"`
	Items      []ReceiptItem `json:"items"`
}

// ReceiptItem отражает итог по позиции, включая нулевое принятое количество.
type ReceiptItem struct {
	ItemID             ids.ProductID `json:"itemId"`
	Quantity           int           `json:"quantity"`
	AcceptedQuantity   int           `json:"acceptedQuantity"`
	DifferenceQuantity int           `json:"differenceQuantity"`
}

// OperatorReceipt приходит только при адресном чтении магазина.
type OperatorReceipt struct {
	AcceptedAt time.Time             `json:"acceptedAt"`
	Items      []OperatorReceiptItem `json:"items"`
}

// OperatorReceiptItem добавляет пояснение приёмки для оператора.
type OperatorReceiptItem struct {
	ReceiptItem
	Comment string `json:"comment,omitempty"`
}

// ValidCarrier сверяет код со словарём перевозчиков доставки.
func ValidCarrier(carrier delivery.Carrier) bool {
	return slices.ContainsFunc(delivery.Carriers(), func(item delivery.CarrierInfo) bool {
		return item.Code == carrier
	})
}
