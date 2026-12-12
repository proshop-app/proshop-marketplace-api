package catalog

import (
	"net/http"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func parseItemSellersQuery(r *http.Request) (ports.ItemSellersQuery, error) {
	params := r.URL.Query()
	query := ports.ItemSellersQuery{
		ItemID: r.PathValue("itemId"),
		Limit:  ports.MaxItemSellers,
	}
	if limit, supplied := params["limit"]; supplied {
		if len(limit) != 1 {
			return query, appcatalog.ErrInvalidQuery
		}
		size, err := httpkit.IntParam(limit[0])
		if err != nil {
			return query, appcatalog.ErrInvalidQuery.WithMessage("limit — целое число")
		}
		query.Limit = size
	}
	for _, param := range []struct {
		key    string
		target *ids.TenantID
	}{
		{key: "excludeTenantId", target: &query.ExcludeTenantID},
		{key: "after", target: &query.After},
	} {
		if values, supplied := params[param.key]; supplied {
			if len(values) != 1 {
				return query, appcatalog.ErrInvalidQuery
			}
			id, err := ids.ParseTenantID(values[0])
			if err != nil {
				return query, appcatalog.ErrInvalidQuery.WithMessage("недопустимый идентификатор магазина")
			}
			*param.target = id
		}
	}
	return query, nil
}
