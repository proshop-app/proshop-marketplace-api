package platformguard

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// WithReturns подключает доверенный API магазина к общим квотам клиента.
func (c *Client) WithReturns(upstream ports.SellerReturns) *Client {
	c.returns = upstream
	return c
}

// ReturnCarriers проводит чтение перевозчиков по квоте магазина.
func (c *Client) ReturnCarriers(
	ctx context.Context, address returns.Address, buyer ids.UUID,
) ([]delivery.Carrier, error) {
	load := func(ctx context.Context) ([]delivery.Carrier, error) {
		return c.returns.ReturnCarriers(ctx, address, buyer)
	}
	return returnCall(ctx, c, address, "list_return_carriers", load)
}

// ReturnPickupPoints проводит чтение одной страницы по квоте магазина.
func (c *Client) ReturnPickupPoints(
	ctx context.Context, address returns.Address, buyer ids.UUID, query ports.ReturnPickupQuery,
) (ports.ReturnPickupPage, error) {
	load := func(ctx context.Context) (ports.ReturnPickupPage, error) {
		return c.returns.ReturnPickupPoints(ctx, address, buyer, query)
	}
	return returnCall(ctx, c, address, "list_return_pickup_points", load)
}

// CreateReturn проводит подачу по квоте магазина.
func (c *Client) CreateReturn(
	ctx context.Context, address returns.Address, request ports.CreateReturn,
) (returns.Record, error) {
	load := func(ctx context.Context) (returns.Record, error) {
		return c.returns.CreateReturn(ctx, address, request)
	}
	return returnCall(ctx, c, address, "create_return", load)
}

// UploadReturnPhoto проводит один поток загрузки по квоте магазина.
func (c *Client) UploadReturnPhoto(
	ctx context.Context, address returns.Address, buyer ids.UUID, upload ports.ReturnUpload,
) (ports.ReturnPhoto, error) {
	load := func(ctx context.Context) (ports.ReturnPhoto, error) {
		return c.returns.UploadReturnPhoto(ctx, address, buyer, upload)
	}
	return returnCall(ctx, c, address, "upload_return_photo", load)
}

// ReturnDispute ограничивает адресное чтение спора.
func (c *Client) ReturnDispute(
	ctx context.Context, address returns.Address, operator string,
) (returns.Card, error) {
	load := func(ctx context.Context) (returns.Card, error) {
		return c.returns.ReturnDispute(ctx, address, operator)
	}
	return returnCall(ctx, c, address, "get_return_dispute", load)
}

// ReturnPhotoLinks получает подписи к фото только по запросу.
func (c *Client) ReturnPhotoLinks(
	ctx context.Context, address returns.Address, operator string,
) ([]ports.ReturnPhotoLink, error) {
	load := func(ctx context.Context) ([]ports.ReturnPhotoLink, error) {
		return c.returns.ReturnPhotoLinks(ctx, address, operator)
	}
	return returnCall(ctx, c, address, "list_return_photo_links", load)
}

// BuyerReturnPhotoLinks проводит выдачу ссылок покупателю по квоте магазина.
func (c *Client) BuyerReturnPhotoLinks(
	ctx context.Context, address returns.Address, buyer ids.UUID,
) ([]ports.ReturnPhotoLink, error) {
	load := func(ctx context.Context) ([]ports.ReturnPhotoLink, error) {
		return c.returns.BuyerReturnPhotoLinks(ctx, address, buyer)
	}
	return returnCall(ctx, c, address, "list_return_photo_links", load)
}

// ResolveReturn передаёт решение магазинам через общую защиту.
func (c *Client) ResolveReturn(
	ctx context.Context, address returns.Address, request ports.ResolveReturn,
) (returns.Card, error) {
	load := func(ctx context.Context) (returns.Card, error) {
		return c.returns.ResolveReturn(ctx, address, request)
	}
	return returnCall(ctx, c, address, "resolve_return_dispute", load)
}

func returnCall[T any](
	ctx context.Context, c *Client, address returns.Address, operation string, load func(context.Context) (T, error),
) (T, error) {
	ctx = context.WithValue(ctx, tenantContextKey{}, address.TenantID)
	return call(ctx, c, readClass, operation, c.cfg.StrictTimeout, load)
}
