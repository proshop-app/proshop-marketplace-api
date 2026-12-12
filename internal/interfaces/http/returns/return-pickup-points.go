package returns

import (
	"net/http"
	"net/url"

	appreturns "github.com/proshop-app/proshop-marketplace/internal/application/returns"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func returnGroupFromPath(r *http.Request) (ids.UUID, ids.TenantID, error) {
	purchase, purchaseErr := ids.ParseUUID(r.PathValue("checkoutId"))
	tenant, tenantErr := ids.ParseTenantID(r.PathValue("tenantId"))
	if purchaseErr != nil || tenantErr != nil {
		return "", "", returns.ErrNotFound
	}
	return purchase, tenant, nil
}

func returnPickupInput(raw string) (appreturns.PickupInput, error) {
	query, err := url.ParseQuery(raw)
	if err != nil {
		return appreturns.PickupInput{}, returns.ErrInput
	}
	for key, values := range query {
		switch key {
		case "carrier", "city", "q", "limit", "cursor":
			if len(values) != 1 || values[0] == "" {
				return appreturns.PickupInput{}, returns.ErrInput
			}
		default:
			return appreturns.PickupInput{}, returns.ErrInput
		}
	}
	return appreturns.PickupInput{
		Carrier: query.Get("carrier"),
		City:    query.Get("city"),
		Search:  query.Get("q"),
		Limit:   query.Get("limit"),
		Cursor:  query.Get("cursor"),
	}, nil
}
