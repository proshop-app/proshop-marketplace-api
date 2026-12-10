package fake

import (
	"bytes"
	"cmp"
	"context"
	"slices"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type returnIdentity struct {
	tenant ids.TenantID
	id     ids.UUID
}

type returnStore struct {
	data *data
}

type returnSubmissionKey struct {
	purchase ids.UUID
	key      ids.UUID
}

func (r returnStore) Groups(
	_ context.Context, buyer, purchase ids.UUID, tenants []ids.TenantID,
) ([]returns.Address, error) {
	current, ok := r.data.checkouts[purchase]
	if !ok || current.BuyerID != buyer {
		return nil, nil
	}
	groups := make([]returns.Address, 0, len(tenants))
	for _, group := range current.Groups {
		if slices.Contains(tenants, group.TenantID) && group.OrderID != "" && !group.Abandoned {
			groups = append(groups, returns.Address{
				TenantID:           group.TenantID,
				ExternalCheckoutID: group.ExternalCheckoutID,
				GroupID:            string(group.TenantID),
			})
		}
	}
	return groups, nil
}

func (r returnStore) Reserve(_ context.Context, submission ports.ReturnSubmission) error {
	key := returnSubmissionKey{purchase: submission.PurchaseID, key: submission.Key}
	if previous, ok := r.data.returnSubmissions[key]; ok && !bytes.Equal(previous, submission.Digest) {
		return returns.ErrKeyConflict
	}
	r.data.returnSubmissions[key] = slices.Clone(submission.Digest)
	return nil
}

func (r returnStore) Apply(_ context.Context, purchase ids.UUID, snapshot returns.Snapshot) error {
	key := returnIdentity{tenant: snapshot.TenantID, id: snapshot.ID}
	existing := r.data.returnSnapshots[key]
	if snapshot.Revision > existing.Revision {
		r.data.returnSnapshots[key] = returns.Record{
			Snapshot:   snapshot,
			PurchaseID: purchase,
		}
	}
	return nil
}

// BuyerGroup читает одну группу с созданным заказом у владельца покупки.
func (s *Store) BuyerGroup(
	ctx context.Context, buyer, purchase ids.UUID, tenant ids.TenantID,
) (returns.Address, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	groups, err := (returnStore{data: s.data}).Groups(ctx, buyer, purchase, []ids.TenantID{tenant})
	if err != nil {
		return returns.Address{}, err
	}
	if len(groups) != 1 {
		return returns.Address{}, returns.ErrNotFound
	}
	return groups[0], nil
}

// BuyerReturns возвращает страницу заявок владельца из памяти.
func (s *Store) BuyerReturns(
	_ context.Context, buyer, purchase ids.UUID, cursor returns.Cursor, limit int,
) ([]returns.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, found := s.data.checkouts[purchase]
	if !found || current.BuyerID != buyer {
		return nil, returns.ErrNotFound
	}
	return s.data.returnPage(purchase, cursor, limit), nil
}

// BuyerReturn проверяет владельца и адрес сохранённой заявки.
func (s *Store) BuyerReturn(
	_ context.Context, buyer, purchase ids.UUID, tenant ids.TenantID, id ids.UUID,
) (returns.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if current, ok := s.data.checkouts[purchase]; ok && current.BuyerID == buyer {
		record := s.data.returnSnapshots[returnIdentity{tenant: tenant, id: id}]
		if record.PurchaseID == purchase && record.Revision > 0 {
			return record, nil
		}
	}
	return returns.Record{}, returns.ErrNotFound
}

// Disputes возвращает страницу открытых споров из памяти.
func (s *Store) Disputes(_ context.Context, cursor returns.Cursor, limit int) ([]returns.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.returnPage("", cursor, limit), nil
}

// Dispute ищет заявку с открытым или решённым спором.
func (s *Store) Dispute(_ context.Context, tenant ids.TenantID, id ids.UUID) (returns.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record := s.data.returnSnapshots[returnIdentity{tenant: tenant, id: id}]
	if record.Dispute == nil {
		return returns.Record{}, returns.ErrNotFound
	}
	return record, nil
}

func (d *data) returnPage(purchase ids.UUID, cursor returns.Cursor, limit int) []returns.Record {
	items := make([]returns.Record, 0, limit)
	for _, record := range d.returnSnapshots {
		if record.Revision == 0 || (purchase != "" && record.PurchaseID != purchase) ||
			(purchase == "" && (record.Dispute == nil || record.Dispute.Status != "open")) {
			continue
		}
		if record.DeadlineAt.Compare(cursor.Deadline) < 0 ||
			(record.DeadlineAt.Equal(cursor.Deadline) &&
				(record.ID < cursor.ID || (record.ID == cursor.ID && record.TenantID <= cursor.TenantID))) {
			continue
		}
		items = append(items, record)
	}
	slices.SortFunc(items, compareReturn)
	return items[:min(limit, len(items))]
}

func compareReturn(a, b returns.Record) int {
	if order := a.DeadlineAt.Compare(b.DeadlineAt); order != 0 {
		return order
	}
	if order := cmp.Compare(a.ID, b.ID); order != 0 {
		return order
	}
	return cmp.Compare(a.TenantID, b.TenantID)
}
