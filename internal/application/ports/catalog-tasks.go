package ports

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	// TaskSyncOffer — актуализация одного предложения в индексе.
	TaskSyncOffer = "catalog.offer.sync"
	// TaskSyncTenant переписывает все плитки магазина.
	TaskSyncTenant = "catalog.tenant.sync"
	// TaskShopVisibility передаёт сигнал скрытия до обхода плиток.
	TaskShopVisibility = "catalog.shop.visibility"
	// TaskShopVisibilitySweep обновляет плитки после смены видимости.
	TaskShopVisibilitySweep = "catalog.shop.visibility.sweep"
)

// CatalogSyncPayload хранит ключ товара или прежней плитки.
type CatalogSyncPayload struct {
	TenantID  string `json:"tenantId"`
	ProductID string `json:"productId,omitempty"`
	TileKey   string `json:"tileKey,omitempty"`
}

// ShopVisibilityPage указывает начало обхода либо курсор продолжения.
type ShopVisibilityPage struct {
	After    string `json:"after,omitempty"`
	Revision int64  `json:"revision,omitempty"`
}

// SyncOfferTask — задача синхронизации одного предложения.
func SyncOfferTask(tenantID ids.TenantID, productID ids.ProductID, at time.Time) NewTask {
	payload, _ := json.Marshal(CatalogSyncPayload{TenantID: string(tenantID), ProductID: string(productID)})

	return NewTask{
		Kind:     TaskSyncOffer,
		TenantID: tenantID,
		DedupKey: TaskSyncOffer + ":" + ids.OfferID{Tenant: tenantID, Product: productID}.String(),
		Payload:  payload,
		At:       at,
	}
}

// SyncTenantTask — задача синхронизации всех предложений магазина.
func SyncTenantTask(tenantID ids.TenantID, at time.Time) NewTask {
	payload, _ := json.Marshal(CatalogSyncPayload{TenantID: string(tenantID)})

	return NewTask{
		Kind:     TaskSyncTenant,
		TenantID: tenantID,
		DedupKey: TaskSyncTenant + ":" + string(tenantID),
		Payload:  payload,
		At:       at,
	}
}

// ShopVisibilityTask передаёт скрытие магазина до обхода плиток.
func ShopVisibilityTask(tenant ids.TenantID, at time.Time) NewTask {
	return NewTask{
		Kind:     TaskShopVisibility,
		TenantID: tenant,
		DedupKey: TaskShopVisibility + ":" + string(tenant),
		Payload:  []byte("{}"),
		At:       at,
	}
}

// ShopVisibilitySweepTask ставит обновление плиток после смены видимости.
func ShopVisibilitySweepTask(tenant ids.TenantID, page ShopVisibilityPage, at time.Time) NewTask {
	payload, _ := json.Marshal(page)
	key := TaskShopVisibilitySweep + ":" + string(tenant)
	if page.Revision != 0 {
		// Продолжение не вытесняет новый полный обход после смены ревизии.
		key = fmt.Sprintf("%s:%d:%s", key, page.Revision, page.After)
	}
	return NewTask{
		Kind:     TaskShopVisibilitySweep,
		TenantID: tenant,
		DedupKey: key,
		Payload:  payload,
		At:       at,
	}
}
