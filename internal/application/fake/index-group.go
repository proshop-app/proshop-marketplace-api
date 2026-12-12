package fake

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

// Group возвращает видимые позиции группы одного продавца.
func (x *Index) Group(_ context.Context, tenantID, groupID string) (ports.OfferGroup, error) {
	var group ports.OfferGroup
	catalog.Read(&x.Generations, func(documents map[string]ports.OfferDocument) {
		group = catalog.OfferGroup(documents, tenantID, groupID)
	})
	return group, nil
}
