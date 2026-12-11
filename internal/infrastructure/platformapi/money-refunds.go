package platformapi

import (
	"context"
	"net/http"
	"net/url"

	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// PutMoneyRefundProjection доставляет состояние одному магазину по доверенному каналу.
func (c *Client) PutMoneyRefundProjection(
	ctx context.Context, address moneyrefund.Address, projection moneyrefund.Projection,
) error {
	path := "/orders/" + url.PathEscape(address.OrderID) + "/money-refund-projection"
	return c.callWithRefusal(ctx, http.MethodPut, address.TenantID, path, projection, nil, projectionRefusal)
}

func projectionRefusal(_ string, _ string, _ ids.TenantID, reply *http.Response) error {
	switch reply.StatusCode {
	case http.StatusConflict:
		return moneyrefund.ErrConflict
	case http.StatusNotFound:
		return moneyrefund.ErrNotFound
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return moneyrefund.ErrBasis
	default:
		return ErrUnavailable
	}
}
