package ports

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
)

// IndexItem дополняет содержимое записи номером и числом магазинов.
type IndexItem struct {
	catalog.ItemContent
	ID                    string `json:"itemId"`
	SellersCount          int    `json:"sellersCount"`
	AllowContentCopy      bool   `json:"allowContentCopy"`
	ContentSourceTenantID string `json:"contentSourceTenantId,omitempty"`
}

// ItemDocument описывает ревизию записи поискового поколения.
type ItemDocument struct {
	ItemID    string     `json:"itemId"`
	Revision  string     `json:"revision"`
	TenantIDs []string   `json:"tenantIds"`
	MergedIDs []string   `json:"mergedIds,omitempty"`
	Deleted   bool       `json:"deleted"`
	Item      *IndexItem `json:"item,omitempty"`
}

// ItemIndex принимает документы товаров одной пачкой.
type ItemIndex interface {
	PutItemDocuments(context.Context, string, []ItemDocument) error
}

// ItemProjectionStore читает состав магазинов и отмечает доставленные ревизии.
type ItemProjectionStore interface {
	RefreshItemPermissions(context.Context, int) error
	PendingItems(context.Context, int) ([]ItemDocument, error)
	ItemPage(context.Context, int64, int) ([]ItemDocument, error)
	ConfirmItems(context.Context, []ItemDocument) error
}
