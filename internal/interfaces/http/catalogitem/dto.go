package catalogitem

import (
	"github.com/proshop-app/proshop-marketplace/internal/application/catalogitem"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type itemImagesRequest struct {
	Rows   []catalogitem.VariantCopyRequest `json:"rows,omitempty"`
	Images []string                         `json:"images"`
}

type itemImagesAuthorization struct {
	Allowed bool `json:"allowed"`
}

type catalogItemCursor struct {
	Scope   string        `json:"s"`
	ID      int64         `json:"i,omitempty"`
	Tenant  ids.TenantID  `json:"t,omitempty"`
	Product ids.ProductID `json:"p,omitempty"`
}

type itemSummaryReply struct {
	ID       string             `json:"itemId"`
	Name     string             `json:"name"`
	Category string             `json:"categoryId"`
	Brand    *catalog.ItemBrand `json:"brand"`
	Model    *string            `json:"model"`
	Article  *string            `json:"manufacturerArticle"`
	Image    *string            `json:"imageUrl"`
	Sellers  int                `json:"sellersCount"`
	State    string             `json:"state"`
	Target   *string            `json:"mergedIntoItemId"`
	Version  string             `json:"version"`
}

type mergeJobReply struct {
	ID     string  `json:"jobId"`
	Source string  `json:"sourceItemId"`
	Target *string `json:"targetItemId"`
	Moved  int     `json:"moved"`
	Status string  `json:"status"`
}

type itemEditBody struct {
	Name        *string   `json:"name"`
	Model       itemText  `json:"model"`
	Article     itemText  `json:"manufacturerArticle"`
	Description itemText  `json:"description"`
	Images      *[]string `json:"images"`
}
