package returns

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const pickupQueryTextLimit = 128

var pickupCursorPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,180}$`)

// PickupInput содержит параметры поиска до проверки.
type PickupInput struct {
	Carrier string
	City    string
	Search  string
	Limit   string
	Cursor  string
}

// PickupPoints проверяет владельца и проксирует одну страницу у продавца.
func (s *Service) PickupPoints(
	ctx context.Context, buyer, purchase ids.UUID, tenant ids.TenantID, input PickupInput,
) (ports.ReturnPickupPage, error) {
	query, err := input.query()
	if err != nil {
		return ports.ReturnPickupPage{}, err
	}
	group, err := s.reader.BuyerGroup(ctx, buyer, purchase, tenant)
	if err != nil {
		return ports.ReturnPickupPage{}, err
	}
	page, err := s.shops.ReturnPickupPoints(ctx, group, buyer, query)
	return page, shopError(ctx, group, err)
}

func (input PickupInput) query() (ports.ReturnPickupQuery, error) {
	query := ports.ReturnPickupQuery{
		Carrier: input.Carrier,
		City:    strings.TrimSpace(input.City),
		Search:  strings.TrimSpace(input.Search),
		Limit:   returns.DefaultLimit,
		Cursor:  input.Cursor,
	}
	if !returns.ValidCarrier(delivery.Carrier(query.Carrier)) || !within(query.City, pickupQueryTextLimit) ||
		(input.Search != "" && !within(query.Search, pickupQueryTextLimit)) ||
		(query.Cursor != "" && !pickupCursorPattern.MatchString(query.Cursor)) {
		return ports.ReturnPickupQuery{}, returns.ErrInput
	}
	if input.Limit != "" {
		limit, err := strconv.Atoi(input.Limit)
		if err != nil || limit < 1 || limit > returns.MaxLimit {
			return ports.ReturnPickupQuery{}, returns.ErrInput
		}
		query.Limit = limit
	}
	return query, nil
}
