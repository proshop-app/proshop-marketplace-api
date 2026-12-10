package returns

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strconv"

	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// List читает страницу заявок по покупке из проекции.
func (s *Service) List(
	ctx context.Context, buyer, purchase ids.UUID, after, size string,
) (returns.Page, error) {
	cursor, limit, err := pageInput(after, size)
	if err != nil {
		return returns.Page{}, err
	}
	items, err := s.reader.BuyerReturns(ctx, buyer, purchase, cursor, limit+1)
	return makePage(items, limit, err)
}

// Get читает одну заявку владельца из проекции.
func (s *Service) Get(
	ctx context.Context, buyer, purchase ids.UUID, tenant ids.TenantID, id ids.UUID,
) (returns.Record, error) {
	return s.reader.BuyerReturn(ctx, buyer, purchase, tenant, id)
}

// Disputes читает страницу открытых споров.
func (s *Service) Disputes(ctx context.Context, after, size string) (returns.Page, error) {
	cursor, limit, err := pageInput(after, size)
	if err != nil {
		return returns.Page{}, err
	}
	items, err := s.reader.Disputes(ctx, cursor, limit+1)
	return makePage(items, limit, err)
}

func pageInput(after, size string) (returns.Cursor, int, error) {
	limit := returns.DefaultLimit
	if size != "" {
		var err error
		limit, err = strconv.Atoi(size)
		if err != nil || limit < 1 || limit > returns.MaxLimit {
			return returns.Cursor{}, 0, returns.ErrPage
		}
	}
	if after == "" {
		return returns.Cursor{}, limit, nil
	}
	cursor, err := decodeCursor(after)
	return cursor, limit, err
}

func decodeCursor(cursor string) (returns.Cursor, error) {
	var value returns.Cursor
	if len(cursor) > returns.MaxCursorBytes {
		return value, returns.ErrPage
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || json.Unmarshal(raw, &value) != nil || value.Deadline.IsZero() {
		return value, returns.ErrPage
	}
	if _, err := ids.ParseUUID(string(value.ID)); err != nil {
		return value, returns.ErrPage
	}
	if _, err := ids.ParseTenantID(string(value.TenantID)); err != nil {
		return value, returns.ErrPage
	}
	return value, nil
}

func makePage(items []returns.Record, limit int, err error) (returns.Page, error) {
	if err != nil {
		return returns.Page{}, err
	}
	if items == nil {
		items = []returns.Record{}
	}
	if len(items) <= limit {
		return returns.Page{Items: items}, nil
	}
	last := items[limit-1]
	raw, err := json.Marshal(returns.Cursor{
		Deadline: last.DeadlineAt,
		ID:       last.ID,
		TenantID: last.TenantID,
	})
	if err != nil {
		return returns.Page{}, err
	}
	return returns.Page{
		Items:      items[:limit],
		NextCursor: base64.RawURLEncoding.EncodeToString(raw),
	}, nil
}
