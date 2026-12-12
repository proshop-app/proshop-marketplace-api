package catalog

import (
	"sort"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

const maxVariantGroup = 200

// OfferGroup собирает видимые предложения одного продавца и ограничивает размер группы.
func OfferGroup(documents map[string]ports.OfferDocument, tenantID, groupID string) ports.OfferGroup {
	page := ports.OfferGroup{
		Items: []ports.OfferDocument{},
	}
	for _, doc := range documents {
		if !doc.AddressOnly && doc.TenantID == tenantID && doc.VariantsID == groupID && doc.Visible {
			page.Items = append(page.Items, doc)
		}
	}
	sort.Slice(page.Items, func(i, j int) bool {
		a, b := page.Items[i], page.Items[j]
		if a.Variants != nil && b.Variants != nil && a.Variants.Position != b.Variants.Position {
			return a.Variants.Position < b.Variants.Position
		}
		return a.ID < b.ID
	})
	if len(page.Items) > maxVariantGroup {
		page.Truncated = true
		page.Items = page.Items[:maxVariantGroup]
	}

	return page
}
