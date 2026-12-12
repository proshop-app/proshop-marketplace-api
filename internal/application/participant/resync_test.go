package participant_test

import (
	"context"
	"errors"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake/transaction"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	appparticipant "github.com/proshop-app/proshop-marketplace/internal/application/participant"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
)

// settingsTasks — невзятые задачи сверки настроек.
func settingsTasks(store *fake.Store) []transaction.OutboxRow {
	var tasks []transaction.OutboxRow

	for _, row := range store.OutboxRows() {
		if row.Kind == appparticipant.TaskSyncSettings && row.DoneAt == nil {
			tasks = append(tasks, row)
		}
	}

	return tasks
}

func TestResyncOnMarketplaceDisabled(t *testing.T) {
	store, clock, _ := setup(t)
	ctx := context.Background()
	platform := fake.NewPlatform()
	resyncing := appparticipant.NewResyncingPlatform(platform, store, clock)

	platform.Fail("t1", ports.ErrMarketplaceDisabled)

	_, err := resyncing.PriceGroup(ctx, "t1", ports.GroupPricingRequest{
		Items: []ports.ItemRequest{{ProductID: "p1", Quantity: 1}},
	})
	if !errors.Is(err, ports.ErrMarketplaceDisabled) {
		t.Fatalf("отказ сервера возвращается как есть: %v", err)
	}

	_, err = resyncing.QuoteDelivery(ctx, "t1", ports.QuoteRequest{Carrier: "cdek"})
	if !errors.Is(err, ports.ErrMarketplaceDisabled) {
		t.Fatalf("отказ сервера на расчёте: %v", err)
	}
	tasks := settingsTasks(store)
	if len(tasks) != 1 || tasks[0].TenantID != "t1" || tasks[0].DedupKey != "participant.settings.sync:t1" {
		t.Fatalf("одна внеочередная сверка на магазин, повтор склеивается: %+v", tasks)
	}

	platform.Fail("t2", errors.New("сервер недоступен"))
	if _, err := resyncing.PriceGroup(ctx, "t2", ports.GroupPricingRequest{
		Items: nil,
	}); err == nil || len(settingsTasks(store)) != 1 {
		t.Fatalf("прочие сбои сверку не ставят: %v", err)
	}
}

func TestSettingsTaskDisablesShop(t *testing.T) {
	store, clock, service := setup(t)
	ctx := context.Background()

	if _, err := service.Create(ctx, appparticipant.CreateCommand{TenantID: "t1", Name: "Магазин"}); err != nil {
		t.Fatal(err)
	}
	platform := fake.NewPlatform()
	settings := appparticipant.NewSettings(store, platform, clock, &fake.IDs{})

	platform.SetSettings("t1", ports.ShopSettings{

		Delivery: participant.DeliverySettings{Regions: []string{"RU-MOW"}, Carriers: []string{"cdek", "yandex"}},
	})
	if changed, err := settings.SyncOne(ctx, "t1"); err != nil || !changed {
		t.Fatalf("участие включено: %v %v", changed, err)
	}

	platform.Fail("t1", ports.ErrMarketplaceDisabled)
	task := appparticipant.SyncSettingsTask("t1", clock.Now())
	if err := settings.HandleTask(ctx, taskOf(task)); err != nil {
		t.Fatal(err)
	}
	if p, ok := store.Participant("t1"); !ok || participant.Restore(p).DeliveryValid() {
		t.Fatalf("отказ «магазин не участвует» выключает участие: %+v", p)
	}
	unknown := appparticipant.SyncSettingsTask("t9", clock.Now())
	if err := settings.HandleTask(ctx, taskOf(unknown)); err != nil {
		t.Fatalf("участника нет — сверять нечего: %v", err)
	}
	mismatch := ports.Task{Kind: task.Kind, TenantID: "t2", Payload: task.Payload}
	if err := settings.HandleTask(ctx, mismatch); !errors.Is(err, appparticipant.ErrInvalidTask) {
		t.Fatalf("магазин задачи не совпадает: %v", err)
	}
	broken := ports.Task{Kind: task.Kind, TenantID: "t1"}
	if err := settings.HandleTask(ctx, broken); !errors.Is(err, appparticipant.ErrInvalidTask) {
		t.Fatalf("повреждённая задача: %v", err)
	}

	if p, ok := store.Participant("t1"); !ok || p.Stage != participant.StageCandidate {
		t.Fatalf("выключенное участие возвращает статус настройки: %+v", p)
	}
}

// taskOf — задача outbox в том виде, в каком её отдаёт очередь.
func taskOf(task ports.NewTask) ports.Task {
	return ports.Task{
		Kind:     task.Kind,
		TenantID: task.TenantID,
		Payload:  task.Payload,
	}
}

func TestPricingResyncOnMarketplaceDisabled(t *testing.T) {
	store, clock, _ := setup(t)
	platform := fake.NewPlatform()
	resyncing := appparticipant.NewResyncingPlatform(platform, store, clock)
	platform.Fail("t1", ports.ErrMarketplaceDisabled)
	_, err := resyncing.PriceGroup(context.Background(), "t1", ports.GroupPricingRequest{})
	tasks := settingsTasks(store)
	if !errors.Is(err, ports.ErrMarketplaceDisabled) || len(tasks) != 1 || tasks[0].TenantID != "t1" {
		t.Fatal(tasks, err)
	}
}

func TestDisconnectedPickupSourceRequestsSettingsRefreshWithoutTechnicalRefusal(t *testing.T) {
	store, clock, _ := setup(t)
	ctx := context.Background()
	platform := fake.NewPlatform()
	platform.SetPickupPoints("t1", ports.PickupPoints{
		Available: false,
		Reason:    delivery.ReasonCarrierNotConnected,
	})
	resyncing := appparticipant.NewResyncingPlatform(platform, store, clock)
	for range 2 {
		answer, err := resyncing.PickupPoints(ctx, "t1", "yandex", "Москва")
		if err != nil || answer.Available || answer.Reason != delivery.ReasonCarrierNotConnected {
			t.Fatal(answer, err)
		}
	}
	tasks := settingsTasks(store)
	if len(tasks) != 1 || tasks[0].TenantID != "t1" {
		t.Fatal("определённый отказ источника ставит одну сверку устаревшей проекции", tasks)
	}
	platform.SetPickupPoints("t2", ports.PickupPoints{Available: true})
	if _, err := resyncing.PickupPoints(ctx, "t2", "yandex", "Москва"); err != nil || len(settingsTasks(store)) != 1 {
		t.Fatal("настоящий пустой город не меняет настройки источника", err)
	}
}
