package ports

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
)

// ItemMatch содержит кандидатов для одного входящего предложения и зарезервированный номер.
type ItemMatch struct {
	Candidates catalog.ItemCandidates
	NewID      int64
	BrandID    *string
}

// ItemLink связывает входную карточку с принятым решением.
type ItemLink struct {
	Input    catalog.ItemInput
	Decision catalog.ItemAssignment
	Create   bool
}

// CatalogItemLinks читает всю пачку и фиксирует решения в транзакции проектора.
type CatalogItemLinks interface {
	ClaimUnassigned(context.Context, int) ([]catalog.ProductState, error)
	Candidates(context.Context, []catalog.ItemInput) ([]ItemMatch, error)
	SaveLinks(context.Context, []ItemLink) error
}
