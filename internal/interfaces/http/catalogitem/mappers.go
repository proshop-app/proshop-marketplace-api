package catalogitem

import (
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
)

func conflictReply(i catalog.ItemConflict) map[string]any {
	status := "open"
	var resolution map[string]any
	if i.Resolved != nil {
		status = "resolved"
		resolution = map[string]any{"action": i.Action, "itemId": i.Target}
	}
	candidates := []string{}
	if i.Reason == "identity_mismatch" {
		candidates = append(candidates, decimal(i.Requested))
	}
	return map[string]any{
		"id":               decimal(i.ID),
		"productRevision":  decimal(i.Revision),
		"requestedItemId":  decimal(i.Requested),
		"tenantId":         i.Key.Tenant,
		"productId":        i.Key.Product,
		"candidateItemIds": candidates,
		"reason":           i.Reason,
		"evidence": map[string]any{
			"categoryId":          i.Evidence.CategoryID,
			"brand":               i.Evidence.Brand,
			"model":               i.Evidence.Model,
			"manufacturerArticle": i.Evidence.ManufacturerArticle,
			"barcodes":            i.Evidence.Barcodes,
			"axes":                map[string]string{},
		},
		"status":     status,
		"version":    decimal(i.Version),
		"createdAt":  i.Created.UTC(),
		"updatedAt":  i.Updated.UTC(),
		"resolution": resolution,
		"resolvedAt": i.Resolved,
		"resolvedBy": i.Operator,
	}
}
