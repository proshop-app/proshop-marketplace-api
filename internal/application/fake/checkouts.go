package fake

import (
	"context"
	"sort"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type checkouts struct{ d *data }

func copyCheckout(state checkout.State) checkout.State { return checkout.Restore(state).State() }

func (r checkouts) Get(_ context.Context, id ids.UUID) (*checkout.Checkout, error) {
	state, ok := r.d.checkouts[id]
	if !ok {
		return nil, checkout.ErrNotFound
	}

	if failure, ok := r.d.checkoutReadFailures[id]; ok {
		return nil, &failure
	}
	return checkout.Restore(copyCheckout(state)), nil
}

func (r checkouts) GetForBuyer(ctx context.Context, buyerID, id ids.UUID) (*checkout.Checkout, error) {
	state, ok := r.d.checkouts[id]
	if !ok || state.BuyerID != buyerID {
		return nil, checkout.ErrNotFound
	}
	return r.Get(ctx, id)
}

// GetForUpdate — то же чтение: транзакции хранилища в памяти и так идут по одной.
func (r checkouts) GetForUpdate(ctx context.Context, id ids.UUID) (*checkout.Checkout, error) {
	return r.Get(ctx, id)
}

func (r checkouts) ByKey(ctx context.Context, buyerID ids.UUID, key string) (*checkout.Checkout, error) {
	for _, state := range r.d.checkouts {
		if state.BuyerID == buyerID && state.IdempotencyKey == key {
			return r.Get(ctx, state.ID)
		}
	}

	return nil, checkout.ErrNotFound
}

func (r checkouts) Add(_ context.Context, c *checkout.Checkout) error {
	state := c.State()
	for _, existing := range r.d.checkouts {
		if existing.BuyerID == state.BuyerID && existing.IdempotencyKey == state.IdempotencyKey {
			return checkout.ErrDuplicateKey
		}
	}

	r.d.nextCheckoutNumber++
	c.AssignNumber(r.d.nextCheckoutNumber)
	r.d.checkouts[state.ID] = copyCheckout(c.State())
	c.MarkSaved()

	return nil
}

func (r checkouts) Update(_ context.Context, c *checkout.Checkout) error {
	stored, ok := r.d.checkouts[c.ID()]
	status, version := c.Origin()

	if !ok || stored.Status != status || stored.Version != version {
		return checkout.ErrConflict
	}

	r.d.checkouts[c.ID()] = copyCheckout(c.State())
	// Сохранение пересчитывает срок работы, как колонку next_work_at в PostgreSQL.
	delete(r.d.deferredWork, c.ID())
	c.MarkSaved()

	return nil
}

func (r checkouts) UpdateMany(ctx context.Context, cs []*checkout.Checkout) error {
	for _, c := range cs {
		if err := r.Update(ctx, c); err != nil {
			return err
		}
	}
	return nil
}

func (r checkouts) List(_ context.Context, f checkout.Filter) ([]checkout.ListEntry, error) {
	stuck := !f.StuckBefore.IsZero()
	if stuck && !f.ValidStuckFilter() {
		return nil, ids.ErrInvalid
	}
	after := checkout.ListCursor{ID: f.AfterID, StuckAt: f.AfterStuckAt}
	var found []checkout.ListEntry
	for _, state := range r.d.checkouts {
		if f.BuyerID != "" && state.BuyerID != f.BuyerID {
			continue
		}
		if (f.OrdersOnly || stuck) && !state.CartConsumed &&
			(state.Status == checkout.StatusDraft || state.Status == checkout.StatusConfirmed) {
			continue
		}
		if f.HasOrders && !checkout.Restore(state).HasOrders() {
			continue
		}
		cursor := checkout.ListCursor{ID: state.ID}
		if stuck {
			cursor.StuckAt = r.stuckAt(state)
			if cursor.StuckAt == nil || cursor.StuckAt.After(f.StuckBefore) {
				continue
			}
		}
		if after.ID != "" && !checkoutListBefore(after, cursor) {
			continue
		}
		entry := checkout.ListEntry{Cursor: cursor}
		if failure, ok := r.d.checkoutReadFailures[state.ID]; ok {
			entry.Failures = []checkout.ReadFailure{failure}
		} else {
			entry.Checkout = checkout.Restore(copyCheckout(state))
		}
		found = append(found, entry)
	}
	sort.Slice(found, func(i, j int) bool { return checkoutListBefore(found[i].Cursor, found[j].Cursor) })
	if len(found) > f.Limit {
		found = found[:f.Limit]
	}
	return found, nil
}

func (r checkouts) stuckAt(state checkout.State) *time.Time {
	var at *time.Time
	if _, deferred := r.d.deferredWork[state.ID]; deferred {
		instant := checkout.ImmediateStuckAt()
		return &instant
	}
	for _, g := range state.Groups {
		if instant, stuck := g.StuckAt(); stuck && (at == nil || instant.Before(*at)) {
			at = &instant
		}
	}
	return at
}

func checkoutListBefore(a, b checkout.ListCursor) bool {
	if a.StuckAt != nil && b.StuckAt != nil && !a.StuckAt.Equal(*b.StuckAt) {
		return a.StuckAt.Before(*b.StuckAt)
	}
	return a.ID < b.ID
}

// LockWorkDue повторяет порядок PostgreSQL: группы по сроку работы и покупке, потом их покупки.
func (r checkouts) LockWorkDue(
	_ context.Context,
	now time.Time,
	after checkout.WorkCursor,
	limit int,
) (checkout.WorkPage, error) {
	var due []checkout.WorkCursor
	for id, state := range r.d.checkouts {
		for _, g := range state.Groups {
			at, found := g.NextWorkAt()
			if deferred, ok := r.d.deferredWork[id]; ok && found && at.Before(deferred) {
				at = deferred
			}
			cursor := checkout.WorkCursor{At: at, CheckoutID: id}
			if found && !at.After(now) && workAfter(cursor, after) {
				due = append(due, cursor)
			}
		}
	}
	sort.Slice(due, func(i, j int) bool { return workAfter(due[j], due[i]) })
	var page checkout.WorkPage
	if len(due) > limit {
		due = due[:limit]
	}
	page.More = len(due) == limit
	seen := map[ids.UUID]bool{}
	for _, cursor := range due {
		page.Next = cursor
		state := r.d.checkouts[cursor.CheckoutID]
		ordered := state.CartConsumed ||
			(state.Status != checkout.StatusDraft && state.Status != checkout.StatusConfirmed)
		if !seen[cursor.CheckoutID] && ordered {
			page.Due = append(page.Due, checkout.Restore(copyCheckout(state)))
			if _, deferred := r.d.deferredWork[cursor.CheckoutID]; deferred {
				page.Deferred = append(page.Deferred, cursor.CheckoutID)
			}
		}
		seen[cursor.CheckoutID] = true
	}
	return page, nil
}

func (r checkouts) DeferWork(_ context.Context, checkoutIDs []ids.UUID, until, _ time.Time) error {
	for _, id := range checkoutIDs {
		r.d.deferredWork[id] = until
	}
	return nil
}

func workAfter(a, b checkout.WorkCursor) bool {
	return a.At.After(b.At) || (a.At.Equal(b.At) && a.CheckoutID > b.CheckoutID)
}

func (r checkouts) PickupHistory(_ context.Context, buyerID ids.UUID, limit int) (checkout.PickupHistoryPage, error) {
	var states []checkout.State
	for _, state := range r.d.checkouts {
		if state.BuyerID == buyerID && state.Delivery != nil && checkout.Restore(state).HasOrders() {
			states = append(states, state)
		}
	}
	sort.SliceStable(states, func(i, j int) bool { return states[i].CreatedAt.After(states[j].CreatedAt) })
	seen := map[string]bool{}
	var found []checkout.Selection
	for _, state := range states {
		key := string(state.Delivery.Carrier) + ":" + state.Delivery.PickupPointCode
		if seen[key] || len(found) == limit {
			continue
		}
		seen[key] = true
		found = append(found, *state.Delivery)
	}
	return checkout.PickupHistoryPage{Points: found}, nil
}

func (r checkouts) ReconcileDue(
	_ context.Context,
	after checkout.ReconcileCursor,
	now time.Time,
	limit int,
) ([]checkout.ReconcileEntry, error) {
	var found []checkout.ReconcileEntry
	for _, state := range r.d.checkouts {
		for _, g := range state.Groups {
			passed := g.TenantID < after.TenantID ||
				(g.TenantID == after.TenantID && state.ID <= after.CheckoutID)
			if passed || !g.ReconcileUntil().After(now) {
				continue
			}
			found = append(found, checkout.ReconcileEntry{
				CheckoutID:  state.ID,
				TenantID:    g.TenantID,
				OrderID:     g.OrderID,
				Status:      g.EffectiveStatus(),
				Revision:    g.OrderRevision,
				Unreachable: g.Status == checkout.GroupSellerUnreachable,
			})
		}
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].TenantID != found[j].TenantID {
			return found[i].TenantID < found[j].TenantID
		}
		return found[i].CheckoutID < found[j].CheckoutID
	})
	if len(found) > limit {
		found = found[:limit]
	}
	return found, nil
}

// ExpireReconciliation в памяти не нужен: срок сверки считается из состояния группы.
func (r checkouts) ExpireReconciliation(context.Context, time.Time) error { return nil }

// Checkout — покупка, если есть.
func (s *Store) Checkout(id ids.UUID) (checkout.State, bool) {
	var (
		state checkout.State
		ok    bool
	)

	s.read(func(d *data) { state, ok = d.checkouts[id] })

	return state, ok
}

// FailCheckoutRead имитирует ошибку разбора сохранённой покупки или группы.
func (s *Store) FailCheckoutRead(id ids.UUID, tenant ids.TenantID, cause error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reason := checkout.ReadGroup
	if tenant == "" {
		reason = checkout.ReadHeader
	}
	s.data.checkoutReadFailures[id] = checkout.ReadFailure{
		ID:       id,
		BuyerID:  s.data.checkouts[id].BuyerID,
		TenantID: tenant,
		Cause:    cause,
		Reason:   reason,
	}
}
