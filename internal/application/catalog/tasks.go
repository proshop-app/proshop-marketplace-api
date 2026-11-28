// Package catalog — сценарии каталога: приём проекций из событий магазинов,
// синхронизация индекса предложений и запросы выдачи.
package catalog

import (
	"encoding/json"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// ErrInvalidTask — задача outbox повреждена.
var ErrInvalidTask = errs.New(errs.Invalid, "catalog.invalid_task", "некорректная задача синхронизации индекса")

func decodeTask(task ports.Task) (ids.TenantID, ids.ProductID, error) {
	var payload ports.CatalogSyncPayload
	if err := json.Unmarshal(task.Payload, &payload); err != nil {
		return "", "", ErrInvalidTask.Wrap(err)
	}

	tenantID, err := ids.ParseTenantID(payload.TenantID)
	if err != nil || tenantID != task.TenantID {
		return "", "", ErrInvalidTask.WithMessage("магазин задачи не совпадает с полезной нагрузкой")
	}
	if task.Kind != ports.TaskSyncOffer {
		return tenantID, "", nil
	}

	if payload.TileKey != "" && payload.ProductID == "" {
		return tenantID, ids.ProductID(ports.TileDocumentPrefix + payload.TileKey), nil
	}
	productID, err := ids.ParseProductID(payload.ProductID)
	if err != nil {
		return "", "", ErrInvalidTask.Wrap(err)
	}

	return tenantID, productID, nil
}
