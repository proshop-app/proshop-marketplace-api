package promotion

import (
	"net/http"

	apppromotion "github.com/proshop-app/proshop-marketplace/internal/application/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func promotionAccess(r *http.Request) apppromotion.Access {
	tenant := ids.TenantID(r.PathValue("tenantId"))
	actor := promotion.ActorOperator
	if tenant != "" {
		actor = promotion.ActorTenant
	}
	return apppromotion.Access{TenantID: tenant, Actor: actor}
}

func promotionID(r *http.Request) (ids.UUID, error) { return ids.ParseUUID(r.PathValue("id")) }
