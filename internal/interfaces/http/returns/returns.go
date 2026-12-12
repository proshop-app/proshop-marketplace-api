package returns

import (
	"net/http"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	checkoutrequest "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/checkout/request"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func returnSubmissionIDs(r *http.Request) (buyer, purchase, key ids.UUID, err error) {
	purchase, err = checkoutrequest.CheckoutID(r)
	if err != nil {
		return "", "", "", err
	}
	key, err = ids.ParseUUID(strings.TrimSpace(r.Header.Get("Idempotency-Key")))
	if err != nil {
		return "", "", "", returns.ErrInput.WithMessage("Укажите UUID в Idempotency-Key")
	}
	return httpkit.BuyerID(r.Context()), purchase, key, nil
}

func returnPathIDs(r *http.Request) (ids.TenantID, ids.UUID, error) {
	tenant, tenantErr := ids.ParseTenantID(r.PathValue("tenantId"))
	id, idErr := ids.ParseUUID(r.PathValue("returnId"))
	if tenantErr != nil || idErr != nil {
		return "", "", returns.ErrNotFound
	}
	return tenant, id, nil
}
