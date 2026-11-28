package http

import (
	"net/http"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
)

func catalogSellersReady(r *http.Request, diagnostics appcatalog.SellerCountView) bool {
	if diagnostics.Canceled {
		return false
	}
	if diagnostics.Warning != nil {
		loggerFrom(r.Context()).Warn("каталог: подсчёт магазинов недоступен", "error", diagnostics.Warning)
	}
	return true
}
