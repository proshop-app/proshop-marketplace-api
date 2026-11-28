package postgres

import (
	"errors"

	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func checkoutListSQL(filter checkout.Filter, buyerID, afterID any) (string, []any) {
	if !filter.StuckBefore.IsZero() {
		args := []any{filter.StuckBefore, filter.Limit}
		if filter.BuyerID != "" || filter.HasOrders {
			return listFilteredStuckCheckouts, append(args, filter.AfterStuckAt, afterID, buyerID, filter.HasOrders)
		}
		if afterID != nil {
			return listStuckCheckoutsAfter, append(args, filter.AfterStuckAt, afterID)
		}
		return listStuckCheckoutsFirst, args
	}

	args := []any{buyerID, afterID, filter.OrdersOnly, filter.Limit, filter.HasOrders}
	switch {
	case filter.BuyerID != "" && filter.AfterID != "":
		return listBuyerCheckoutsAfter, args
	case filter.BuyerID != "":
		return listBuyerCheckouts, args
	case filter.AfterID != "":
		return listCheckoutsAfter, args
	default:
		return listAllCheckouts, args
	}
}

// listEntry сохраняет ключ страницы и принадлежность даже при ошибке разбора снимка.
func (r *checkoutRow) listEntry() (checkout.ListEntry, checkout.State) {
	entry := checkout.ListEntry{Cursor: checkout.ListCursor{ID: ids.UUID(r.id), StuckAt: r.stuckAt}}
	state, err := r.checkout()
	if err != nil {
		entry.Failures = append(entry.Failures, checkout.ReadFailure{
			ID:      state.ID,
			BuyerID: state.BuyerID,
			Cause:   err,
			Reason:  checkout.ReadHeader,
		})
	}
	if r.invalidStuckAt || (r.stuckAt != nil && !checkout.ValidStuckCursor(r.stuckAt)) {
		entry.Failures = append(entry.Failures, checkout.ReadFailure{
			ID:      state.ID,
			BuyerID: state.BuyerID,
			Cause:   errors.New("некорректное время попадания в зависшие покупки"),
			Reason:  checkout.ReadCursor,
		})
	}
	return entry, state
}

// failures связывает ошибку строки покупки с магазинами её групп.
func (l loadedGroups) failures(entry checkout.ListEntry, state checkout.State) []checkout.ReadFailure {
	failures := l.failed[state.ID]
	if len(entry.Failures) == 0 {
		return failures
	}
	if len(state.Groups) == 0 && len(failures) == 0 {
		return entry.Failures
	}

	tenants := make([]ids.TenantID, 0, len(state.Groups)+len(failures))
	for _, group := range state.Groups {
		tenants = append(tenants, group.TenantID)
	}
	for _, failure := range failures {
		tenants = append(tenants, failure.TenantID)
	}
	for _, header := range entry.Failures {
		for _, tenant := range tenants {
			failure := header
			failure.TenantID = tenant
			failures = append(failures, failure)
		}
	}
	return failures
}

func checkoutFilterUUID(value ids.UUID) (any, error) {
	if value == "" {
		return nil, nil
	}

	if _, err := ids.ParseUUID(string(value)); err != nil {
		return nil, err
	}

	return string(value), nil
}
