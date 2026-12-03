package ports

import (
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// MaxItemSellers ограничивает размер страницы продавцов.
const MaxItemSellers = 20

// ItemSellersQuery задаёт страницу видимых продавцов одного номера товара.
type ItemSellersQuery struct {
	ItemID          string
	ExcludeTenantID ids.TenantID
	After           ids.TenantID
	Limit           int
}

// ItemSeller содержит витринную сводку и идентификатор карточки продавца.
type ItemSeller struct {
	OfferID    ids.OfferID
	SellerSlug string
	SellerName string
	MinPrice   money.Money
	InStock    bool
}

// ItemSellersPage возвращает продавцов и границу следующей страницы при её наличии.
type ItemSellersPage struct {
	Shops     []ItemSeller
	NextAfter ids.TenantID
}
