// Package returns описывает заявки покупателей и споры после получения заказа.
package returns

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Пределы страниц, вложений и полей по договору возвратов.
const (
	DefaultLimit  = 20
	MaxLimit      = 50
	MaxPhotoBytes = 5 << 20

	// MaxCommentUnits совпадает с пределом магазина для заявки и решения оператора в единицах UTF-16.
	MaxCommentUnits = 1000
	// MaxPickupIDUnits ограничивает идентификатор пункта до размера, принимаемого магазином.
	MaxPickupIDUnits = 128
	// MaxPickupAddressUnits ограничивает адрес пункта до размера, принимаемого магазином.
	MaxPickupAddressUnits = 300
	// MaxGroupItems ограничивает размер команды продавцу и снимка заявки по договору магазина.
	MaxGroupItems = 100
	// MaxGroupPhotos ограничивает число приватных вложений, которые магазин закрепляет за одной заявкой.
	MaxGroupPhotos = 5
	// MaxCursorBytes вмещает дату и оба идентификатора с запасом и ограничивает вход перед декодированием.
	MaxCursorBytes = 512
	// MinPhotoBytes оставляет место для самой длинной из проверяемых магазином сигнатур (RIFF/WebP).
	MinPhotoBytes = 12
)

// Address связывает заявку с исходной командой создания заказа магазина.
type Address struct {
	TenantID           ids.TenantID `json:"tenantId"`
	ExternalCheckoutID string       `json:"checkoutId"`
	GroupID            string       `json:"groupId"`
	ID                 ids.UUID     `json:"id"`
}

// Item задаёт выбранную покупателем позицию и количество к возврату.
type Item struct {
	ItemID   ids.ProductID `json:"itemId"`
	Quantity int           `json:"quantity"`
}

// SnapshotItem хранит название и подпись варианта из исходного заказа магазина.
type SnapshotItem struct {
	Item
	Name         string `json:"name,omitempty"`
	VariantLabel string `json:"variantLabel,omitempty"`
}

// PickupPoint — выбранный пункт сдачи возврата.
type PickupPoint struct {
	ID      string           `json:"id"`
	Address string           `json:"address"`
	Carrier delivery.Carrier `json:"carrier,omitempty"`
}

// Details содержит входные поля подачи, включая ПВЗ до проверки магазином.
type Details struct {
	Comment     string       `json:"comment,omitempty"`
	PickupPoint *PickupPoint `json:"pickupPoint,omitempty"`
	PhotoIDs    []ids.UUID   `json:"photoIds,omitempty"`
}

// Actor определяет участника перехода.
type Actor struct {
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
}

// Decision хранит автора, время и пояснение решения.
type Decision struct {
	At      time.Time `json:"at"`
	Actor   Actor     `json:"actor"`
	Comment string    `json:"comment,omitempty"`
}

// Resolution фиксирует итог рассмотрения спора.
type Resolution struct {
	Decision
	Outcome string `json:"outcome"`
}

// Dispute хранит основание, состояние и результат спора.
type Dispute struct {
	Status     string      `json:"status"`
	Reason     string      `json:"reason"`
	OpenedAt   time.Time   `json:"openedAt"`
	Resolution *Resolution `json:"resolution,omitempty"`
}

// Snapshot — состояние заявки на конкретной ревизии магазина.
type Snapshot struct {
	Address
	Items            []SnapshotItem    `json:"items"`
	Reason           string            `json:"reason"`
	OrderID          string            `json:"orderId"`
	OrderNumber      string            `json:"orderNumber,omitempty"`
	Status           string            `json:"status"`
	Revision         int64             `json:"revision"`
	RequestedAt      time.Time         `json:"requestedAt"`
	DeadlineAt       time.Time         `json:"deadlineAt"`
	CompletedAt      *time.Time        `json:"completedAt,omitempty"`
	Decision         *Decision         `json:"decision,omitempty"`
	Dispute          *Dispute          `json:"dispute,omitempty"`
	PickupPoint      *PickupPoint      `json:"pickupPoint,omitempty"`
	ShippingPayer    string            `json:"shippingPayer,omitempty"`
	ShipmentCreation *ShipmentCreation `json:"shipmentCreation,omitempty"`
	Shipment         *Shipment         `json:"shipment,omitempty"`
	Receipt          *Receipt          `json:"receipt,omitempty"`
}

// Record связывает снимок с покупкой и полями подачи.
type Record struct {
	MoneyRefund *moneyrefund.Detail `json:"moneyRefund,omitempty"`
	Snapshot
	PurchaseID ids.UUID   `json:"purchaseId"`
	Comment    string     `json:"comment,omitempty"`
	PhotoIDs   []ids.UUID `json:"photoIds,omitempty"`
}

// JournalEntry описывает одно действие над заявкой.
type JournalEntry struct {
	Decision
	Action string `json:"action"`
}

// Card включает полный журнал магазина.
type Card struct {
	Record
	Journal []JournalEntry   `json:"journal"`
	Receipt *OperatorReceipt `json:"receipt,omitempty"`
}

// Cursor указывает последний ключ сортировки уже выданной страницы.
type Cursor struct {
	Deadline time.Time    `json:"deadlineAt"`
	ID       ids.UUID     `json:"id"`
	TenantID ids.TenantID `json:"tenantId"`
}

// Page содержит заявки и указатель на продолжение списка.
type Page struct {
	Items      []Record `json:"items"`
	NextCursor string   `json:"nextCursor,omitempty"`
}

// WithDetails дополняет снимок полями подачи. Подтверждённый магазином ПВЗ имеет приоритет.
func (s Snapshot) WithDetails(purchase ids.UUID, details Details) Record {
	if s.PickupPoint == nil {
		s.PickupPoint = details.PickupPoint
	}
	return Record{
		Snapshot:   s,
		PurchaseID: purchase,
		Comment:    details.Comment,
		PhotoIDs:   details.PhotoIDs,
	}
}

// Valid проверяет обязательные поля снимка магазина.
func (s Snapshot) Valid() bool {
	return s.Revision > 0 && s.OrderID != "" && !s.RequestedAt.IsZero() && s.DeadlineAt.After(s.RequestedAt) &&
		(s.Status == "submitted" || s.Status == "approved" || s.Status == "rejected") &&
		(s.Dispute == nil || s.Dispute.valid()) && ValidReason(s.Reason) && validItems(s.Items)
}

func (d Dispute) valid() bool {
	return (d.Status == "open" || d.Status == "resolved") &&
		(d.Reason == "rejection" || d.Reason == "silence") && !d.OpenedAt.IsZero()
}

// ValidReason проверяет причину по словарю договора.
func ValidReason(reason string) bool {
	switch reason {
	case "no_reason", "not_suitable", "defect", "wrong_item", "other":
		return true
	}
	return false
}

func validItems(items []SnapshotItem) bool {
	if len(items) == 0 || len(items) > MaxGroupItems {
		return false
	}
	seen := make(map[ids.ProductID]struct{}, len(items))
	for _, item := range items {
		_, duplicate := seen[item.ItemID]
		if _, err := ids.ParseProductID(string(item.ItemID)); err != nil || duplicate || item.Quantity < 1 {
			return false
		}
		seen[item.ItemID] = struct{}{}
	}
	return true
}
