//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	appreturns "github.com/proshop-app/proshop-marketplace/internal/application/returns"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	returnKey1 ids.UUID = "10000000-0000-4000-8000-000000000001"
	returnKey2 ids.UUID = "10000000-0000-4000-8000-000000000002"
)

type returnShopStub struct {
	ports.SellerReturns
	first chan struct{}
}

type returnEventCalls struct {
	ports.UnitOfWork
	transactions int
	marks        int
	upserts      int
}

type countedReturnEventTx struct {
	ports.Tx
	calls *returnEventCalls
}

type countedInbox struct {
	ports.Inbox
	calls *returnEventCalls
}

type countedReturnStore struct {
	ports.ReturnStore
	calls *returnEventCalls
}

func TestReturnUploadReadsOwnerWithoutTransaction(t *testing.T) {
	pool := testPool(t)
	uow := postgres.NewUnitOfWork(pool)
	purchase := seedCheckoutList(t, uow)[3].ID()
	service := appreturns.NewService(nil, postgres.NewReturnQueries(core.Single(pool)), &returnShopStub{}, nil, nil)
	body := "image-prefix"
	file := ports.ReturnUpload{
		Body:        strings.NewReader(body),
		Size:        int64(len(body)),
		ContentType: "image/webp",
	}
	ctx := context.Background()
	photo, err := service.Upload(ctx, buyerA, purchase, returnKey1, "t1", file)
	if err != nil || photo.ID == "" {
		t.Fatalf("фото владельца: %+v %v", photo, err)
	}
	if _, err := service.Upload(ctx, buyerB, purchase, returnKey1, "t1", file); !errors.Is(err, returns.ErrNotFound) {
		t.Fatalf("чужая покупка: %v", err)
	}
}

func TestReturnsProjectionAndPagination(t *testing.T) {
	pool := testPool(t)
	uow := postgres.NewUnitOfWork(pool)
	purchase := seedCheckoutList(t, uow)[3].ID()
	shop := &returnShopStub{first: make(chan struct{}, 1)}
	service := appreturns.NewService(
		uow,
		postgres.NewReturnQueries(core.Single(pool)),
		shop,
		nil,
		fake.NewClock(at(0)),
	)

	submitted := submitReturnTest(t, service, purchase)
	first := submitted[0].Return.Snapshot
	legacy := first
	legacy.OrderNumber = ""
	legacy.Items = []returns.SnapshotItem{{Item: first.Items[0].Item}}
	applyReturnTest(t, service, purchase, "returns:0:0", legacy)
	oldCard, err := service.Get(context.Background(), buyerA, purchase, legacy.TenantID, legacy.ID)
	if err != nil || oldCard.OrderNumber != "" || len(oldCard.Items) != 1 || oldCard.Items[0].Name != "" {
		t.Fatalf("старый снимок: %+v %v", oldCard, err)
	}

	open := first
	open.Revision = 2
	open.Status = "rejected"
	open.Dispute = &returns.Dispute{
		Status:   "open",
		Reason:   "rejection",
		OpenedAt: at(1),
	}
	applyReturnTest(t, service, purchase, "returns:0:1", open)
	duplicate := first
	duplicate.Revision = 3
	applyReturnTest(t, service, purchase, "returns:0:1", duplicate)
	applyReturnTest(t, service, purchase, "returns:0:2", legacy)
	assertBuyerProjection(t, service, purchase, open)

	second := open
	second.ID = returnKey2
	applyReturnTest(t, service, purchase, "returns:0:3", second)
	testReturnPages(t, service, open)
}

func TestOperatorUpdatesReturnDisputes(t *testing.T) {
	pool := testPool(t)
	uow := postgres.NewUnitOfWork(pool)
	purchase := seedCheckoutList(t, uow)[3].ID()
	queries := postgres.NewReturnQueries(core.Single(pool))
	clock := fake.NewClock(at(0))
	service := appreturns.NewService(uow, queries, nil, nil, clock)
	handler := operatorUpdatesHandler(postgres.NewOperatorUpdates(core.Single(pool)), clock)

	address, err := queries.BuyerGroup(context.Background(), buyerA, purchase, "t1")
	if err != nil {
		t.Fatal(err)
	}
	address.ID = returnKey1
	snapshot := returns.Snapshot{
		Address:     address,
		OrderID:     "o-t1",
		Items:       []returns.SnapshotItem{{Item: returns.Item{ItemID: "p1", Quantity: 1}}},
		Reason:      "defect",
		Status:      "submitted",
		RequestedAt: at(0),
		DeadlineAt:  at(0).Add(10 * 24 * time.Hour),
	}
	open := &returns.Dispute{
		Status:   "open",
		Reason:   "rejection",
		OpenedAt: at(1),
	}
	resolved := *open
	resolved.Status = "resolved"
	version := readUpdateSnapshot(t, handler).ReturnDisputes.Version
	for _, step := range []struct {
		name     string
		revision int64
		dispute  *returns.Dispute
		changed  bool
	}{
		{name: "заявка без спора", revision: 1},
		{name: "открытие", revision: 2, dispute: open, changed: true},
		{name: "новая ревизия открытого спора", revision: 3, dispute: open},
		{name: "закрытие", revision: 4, dispute: &resolved, changed: true},
		{name: "запоздавшее открытие", revision: 2, dispute: open},
		{name: "новая ревизия закрытого спора", revision: 5, dispute: &resolved},
	} {
		t.Run(step.name, func(t *testing.T) {
			snapshot.Revision = step.revision
			snapshot.Dispute = step.dispute
			applyReturnTest(t, service, purchase, step.name, snapshot)
			clock.Advance(5 * time.Second)

			current := readUpdateSnapshot(t, handler).ReturnDisputes.Version
			if (current != version) != step.changed {
				t.Fatalf("версия очереди: было %d, стало %d, ожидается изменение %t", version, current, step.changed)
			}
			version = current
		})
	}
}

func submitReturnTest(t *testing.T, service *appreturns.Service, purchase ids.UUID) []appreturns.GroupResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	point := returns.PickupPoint{ID: "pv1", Address: "Адрес", Carrier: "cdek"}
	input := appreturns.Submission{
		Reason: "defect",
		Groups: []appreturns.Selection{
			{TenantID: "t2", Items: []returns.Item{{ItemID: "p2", Quantity: 1}}, PickupPoint: point},
			{TenantID: "t1", Items: []returns.Item{{ItemID: "p1", Quantity: 1}}, PickupPoint: point},
		},
	}
	if _, err := service.Submit(ctx, buyerB, purchase, returnKey1, input); !errors.Is(err, returns.ErrNotFound) {
		t.Fatalf("чужая покупка: %v", err)
	}
	first, err := service.Submit(ctx, buyerA, purchase, returnKey1, input)
	if err != nil || len(first) != 2 || first[0].Return == nil || !errors.Is(first[1].Err, returns.ErrQuantity) {
		t.Fatalf("частичный результат: %+v %v", first, err)
	}
	assertProjectedOrder(t, *first[0].Return, "10122026-0001", returns.SnapshotItem{
		Item:         returns.Item{ItemID: "p1", Quantity: 1},
		Name:         "Рубашка",
		VariantLabel: "Синяя, M",
	})
	replay, err := service.Submit(ctx, buyerA, purchase, returnKey1, input)
	if err != nil || len(replay) != 2 || replay[0].Return == nil || replay[0].ID != first[0].ID ||
		!replay[0].Return.RequestedAt.Equal(first[0].Return.RequestedAt) || replay[1].ID != first[1].ID {
		t.Fatalf("повтор подачи: %+v %v", replay, err)
	}
	input.Groups = input.Groups[:1]
	if _, err := service.Submit(ctx, buyerA, purchase, returnKey1, input); !errors.Is(err, returns.ErrKeyConflict) {
		t.Fatalf("тот же ключ с другим составом: %v", err)
	}
	return first
}

func (shop *returnShopStub) CreateReturn(
	ctx context.Context, address returns.Address, input ports.CreateReturn,
) (returns.Record, error) {
	// t1 завершится только после запуска команды t2: последовательная отправка не пройдёт.
	if address.TenantID == "t2" {
		shop.first <- struct{}{}
		return returns.Record{}, returns.ErrQuantity
	}
	select {
	case <-shop.first:
	case <-ctx.Done():
		return returns.Record{}, ctx.Err()
	}
	if input.BuyerID != buyerA || input.ID != address.ID || input.Items[0].ItemID != "p1" {
		return returns.Record{}, returns.ErrItems
	}
	snapshot := returns.Snapshot{
		Address: address,
		Items: []returns.SnapshotItem{{
			Item:         input.Items[0],
			Name:         "Рубашка",
			VariantLabel: "Синяя, M",
		}},
		Reason:      input.Reason,
		OrderID:     "o-t1",
		OrderNumber: "10122026-0001",
		Status:      "submitted",
		Revision:    1,
		RequestedAt: at(0),
		DeadlineAt:  at(0).Add(10 * 24 * time.Hour),
	}
	return snapshot.WithDetails("", input.Details), nil
}

func (*returnShopStub) UploadReturnPhoto(
	_ context.Context, address returns.Address, buyer ids.UUID, _ ports.ReturnUpload,
) (ports.ReturnPhoto, error) {
	if address.GroupID != "t1" || address.TenantID != "t1" || address.ExternalCheckoutID == "" || buyer != buyerA {
		return ports.ReturnPhoto{}, returns.ErrNotFound
	}
	return ports.ReturnPhoto{ID: address.ID}, nil
}

func applyReturnTest(
	t *testing.T, service *appreturns.Service, purchase ids.UUID, id string, snapshot returns.Snapshot,
) {
	t.Helper()
	event := appreturns.Event{
		EventID:    id,
		PurchaseID: purchase,
		Snapshot:   snapshot,
	}
	if err := service.ApplyEvent(context.Background(), event); err != nil {
		t.Fatal(err)
	}
}

func assertBuyerProjection(
	t *testing.T, service *appreturns.Service, purchase ids.UUID, expected returns.Snapshot,
) {
	t.Helper()
	ctx := context.Background()
	page, err := service.List(ctx, buyerA, purchase, "", "")
	if err != nil || len(page.Items) != 1 || page.Items[0].Revision != 2 || page.Items[0].PickupPoint == nil {
		t.Fatalf("проекция владельца: %+v %v", page, err)
	}
	assertProjectedOrder(t, page.Items[0], expected.OrderNumber, expected.Items[0])
	card, err := service.Get(ctx, buyerA, purchase, expected.TenantID, expected.ID)
	if err != nil || card.Dispute == nil || card.Dispute.Reason != "rejection" || card.PickupPoint.Address != "Адрес" {
		t.Fatalf("карточка владельца: %+v %v", card, err)
	}
	assertProjectedOrder(t, card, expected.OrderNumber, expected.Items[0])
	_, err = service.Get(ctx, buyerB, purchase, expected.TenantID, expected.ID)
	if !errors.Is(err, returns.ErrNotFound) {
		t.Fatalf("чужая карточка: %v", err)
	}
	if _, err := service.List(ctx, buyerB, purchase, "", ""); !errors.Is(err, returns.ErrNotFound) {
		t.Fatalf("чужой список: %v", err)
	}
}

func assertProjectedOrder(t *testing.T, record returns.Record, number string, item returns.SnapshotItem) {
	t.Helper()
	if record.OrderNumber != number || len(record.Items) != 1 || record.Items[0] != item {
		t.Fatalf("снимок заказа: %+v", record.Snapshot)
	}
}

func testReturnPages(t *testing.T, service *appreturns.Service, expected returns.Snapshot) {
	t.Helper()
	ctx := context.Background()
	first, err := service.Disputes(ctx, "", "1")
	if err != nil || len(first.Items) != 1 || first.NextCursor == "" {
		t.Fatalf("первая страница: %+v %v", first, err)
	}
	assertProjectedOrder(t, first.Items[0], expected.OrderNumber, expected.Items[0])
	last, err := service.Disputes(ctx, first.NextCursor, "1")
	if err != nil || len(last.Items) != 1 || last.NextCursor != "" || last.Items[0].ID == first.Items[0].ID {
		t.Fatalf("вторая страница: %+v %v", last, err)
	}
	if _, err := service.Disputes(ctx, "", "51"); !errors.Is(err, returns.ErrPage) {
		t.Fatalf("потолок страницы: %v", err)
	}
}

func TestReturnProjectionBeforeSubmission(t *testing.T) {
	pool := testPool(t)
	uow := postgres.NewUnitOfWork(pool)
	purchase := seedCheckoutList(t, uow)[3].ID()
	reader := postgres.NewReturnQueries(core.Single(pool))
	calls := &returnEventCalls{UnitOfWork: uow}
	service := appreturns.NewService(calls, reader, nil, nil, fake.NewClock(at(0)))
	first := seedFulfilledReturn(t, reader, purchase, "t1")
	applyReturnTest(t, service, purchase, "returns:0:0", first)

	// Повтор доставки не вызывает upsert, а старая ревизия не меняет запись.
	duplicate := first
	duplicate.Revision++
	duplicate.Receipt = nil
	applyReturnTest(t, service, purchase, "returns:0:0", duplicate)
	stale := first
	stale.Revision--
	stale.Receipt = nil
	applyReturnTest(t, service, purchase, "returns:0:1", stale)
	if calls.transactions != 3 || calls.marks != 3 || calls.upserts != 2 {
		t.Fatalf("транзакций %d, отметок %d, попыток upsert %d", calls.transactions, calls.marks, calls.upserts)
	}

	second := seedFulfilledReturn(t, reader, purchase, "t2")
	second.PickupPoint = &returns.PickupPoint{ID: "pv1", Address: "Другой адрес", Carrier: "yandex"}
	applyReturnTest(t, service, purchase, "returns:0:2", second)
	assertCanonicalPickup(t, service, purchase, first, "")
	reserveAfterEvent(t, uow, purchase, first.Address)
	assertCanonicalPickup(t, service, purchase, first, "Комментарий при подаче")
	assertCanonicalPickup(t, service, purchase, second, "")
}

func (c *returnEventCalls) Do(ctx context.Context, run func(context.Context, ports.Tx) error) error {
	c.transactions++
	return c.UnitOfWork.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		return run(ctx, countedReturnEventTx{Tx: tx, calls: c})
	})
}

func (tx countedReturnEventTx) Inbox() ports.Inbox {
	return countedInbox{Inbox: tx.Tx.Inbox(), calls: tx.calls}
}

func (tx countedReturnEventTx) Returns() ports.ReturnStore {
	return countedReturnStore{ReturnStore: tx.Tx.Returns(), calls: tx.calls}
}

func (c countedInbox) MarkProcessed(ctx context.Context, id string, at time.Time) (bool, error) {
	c.calls.marks++
	return c.Inbox.MarkProcessed(ctx, id, at)
}

func (c countedReturnStore) Apply(ctx context.Context, purchase ids.UUID, snapshot returns.Snapshot) error {
	c.calls.upserts++
	return c.ReturnStore.Apply(ctx, purchase, snapshot)
}

func seedFulfilledReturn(
	t *testing.T, reader *postgres.ReturnQueries, purchase ids.UUID, tenant ids.TenantID,
) returns.Snapshot {
	t.Helper()
	address, err := reader.BuyerGroup(context.Background(), buyerA, purchase, tenant)
	if err != nil {
		t.Fatal(err)
	}
	address.ID = returnKey1
	completed := at(30)
	return returns.Snapshot{
		Address:          address,
		OrderID:          "o-" + string(tenant),
		Revision:         3,
		Status:           "approved",
		RequestedAt:      at(0),
		DeadlineAt:       at(60),
		CompletedAt:      &completed,
		ShippingPayer:    "store",
		PickupPoint:      &returns.PickupPoint{ID: "pv1", Address: "Канонический адрес", Carrier: "cdek"},
		ShipmentCreation: &returns.ShipmentCreation{State: "registered"},
		Shipment:         &returns.Shipment{ID: "s1", Status: "delivered", Number: "N1"},
		Receipt: &returns.Receipt{
			AcceptedAt: completed,
			Items: []returns.ReceiptItem{
				{ItemID: "p1", Quantity: 1, DifferenceQuantity: 1},
			},
		},
	}
}

func reserveAfterEvent(t *testing.T, uow *postgres.UnitOfWork, purchase ids.UUID, address returns.Address) {
	t.Helper()
	point := returns.PickupPoint{ID: "pv1", Address: "Адрес из команды", Carrier: "cdek"}
	err := uow.Do(context.Background(), func(ctx context.Context, tx ports.Tx) error {
		return tx.Returns().Reserve(ctx, ports.ReturnSubmission{
			PurchaseID: purchase,
			Key:        returnKey2,
			Digest:     []byte("digest"),
			Groups: []ports.ReturnIntent{{
				Address: address,
				Details: returns.Details{
					PickupPoint: &point,
					Comment:     "Комментарий при подаче",
				},
			}},
		})
	})
	if err != nil {
		t.Fatal(err)
	}
}

func assertCanonicalPickup(
	t *testing.T, service *appreturns.Service, purchase ids.UUID, snapshot returns.Snapshot, comment string,
) {
	t.Helper()
	card, err := service.Get(context.Background(), buyerA, purchase, snapshot.TenantID, snapshot.ID)
	if err != nil || card.Comment != comment || card.PickupPoint == nil || *card.PickupPoint != *snapshot.PickupPoint ||
		card.Revision != snapshot.Revision || card.Shipment.Number != "N1" || card.Receipt == nil ||
		card.Receipt.Items[0] != snapshot.Receipt.Items[0] {
		t.Fatalf("версия, ПВЗ и приёмка магазина %s: %+v %v", snapshot.TenantID, card, err)
	}
}
