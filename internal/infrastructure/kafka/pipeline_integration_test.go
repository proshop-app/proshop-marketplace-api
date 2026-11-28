//go:build integration

package kafka_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	kafkago "github.com/segmentio/kafka-go"

	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/pgtest"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/kafka"
)

const (
	projected = `
		SELECT count(*)
		FROM catalog_products
		WHERE tenant_id = 't1' AND product_id = 'p1' AND price = 199050
			AND base_price = 210000 AND available = 4`
	parkedWithoutTenant = `
		SELECT count(*)
		FROM parked_events
		WHERE reason = 'kafka.tenant_missing' AND tenant_id IS NULL`
	parkedWithTenant = `
		SELECT count(*)
		FROM parked_events
		WHERE reason = 'kafka.invalid_payload' AND tenant_id = 't1'`
	signals = `
		SELECT count(*)
		FROM offers
		WHERE tenant_id = 't1' AND product_id = 'p1' AND available = 4 AND price = 210000`
	pipelineParked       = `SELECT count(*) FROM parked_events`
	pipelineProcessed    = `SELECT count(*) FROM processed_events`
	pipelineActiveTenant = `SELECT count(*) FROM tenants WHERE tenant_id = 't1' AND status = 'active'`
	pipelineOfferSync    = `SELECT count(*) FROM outbox WHERE kind = 'catalog.offer.sync'`
	pipelineUpdatedStock = `SELECT count(*) FROM offers WHERE available = 5`
	pipelineOfferVersion = `SELECT version FROM offers WHERE tenant_id = 't1' AND product_id = 'p1'`
)

func TestConsumerEndToEnd(t *testing.T) {
	pool := pgtest.Pool(t)
	prefix := unique("shop")
	group := unique("marketplace-")

	topics, _ := kafka.SubscriptionTopics(prefix, kafka.NewRouter(nil, nil))
	createTopics(t, topics...)

	topic := func(name string) string { return prefix + "." + name }
	header := func(tenant string) []kafkago.Header {
		return []kafkago.Header{{Key: kafka.HeaderTenant, Value: []byte(tenant)}}
	}
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)

	publishPipelineEvents(t, topic, header, now)

	first := newPipeline(t, pool, prefix, group)
	stop := first.run(t)

	waitFor(t, pool, "отравленные", pipelineParked, 2)
	// Отметку пишут только события реестра; снимок и остаток отсекают повтор ревизией и временем.
	waitFor(t, pool, "обработанные события", pipelineProcessed, 1)
	waitFor(t, pool, "снимок товара с актуальным остатком и прайсом", projected, 1)
	stop()

	checkPipelineProjection(t, pool)
	checkPipelineRestart(t, pool, prefix, group, kafkago.Message{
		Topic:   topic(kafka.TopicStockItemUpdated),
		Key:     []byte("s1"),
		Time:    now.Add(3 * time.Second),
		Headers: header("t1"),
		Value:   []byte(`{"id":"s1","productId":"p1","quantity":6,"reserved":1,"price":2100}`),
	})
}

func publishPipelineEvents(
	t *testing.T, topic func(string) string, header func(string) []kafkago.Header, now time.Time,
) {
	t.Helper()
	produce(
		t,
		kafkago.Message{
			Topic: topic(kafka.TopicTenantCreated),
			Key:   []byte("t1"),
			Time:  now,
			Value: []byte(fmt.Sprintf(tenantCreatedPayload, now.Format(time.RFC3339Nano))),
		},
		kafkago.Message{
			Topic: topic(kafka.TopicProductProjected),
			Key:   []byte(`["t1","p1"]`),
			Time:  now,
			Value: []byte(productProjectedPayload),
		},
		kafkago.Message{
			Topic:   topic(kafka.TopicStockItemUpdated),
			Key:     []byte("s1"),
			Time:    now.Add(time.Second),
			Headers: header("t1"),
			Value:   []byte(`{"id":"s1","productId":"p1","quantity":5,"reserved":1,"price":1990.5}`),
		},
		kafkago.Message{
			Topic:   topic(kafka.TopicStockItemUpdated),
			Key:     []byte("s1"),
			Time:    now.Add(2 * time.Second),
			Headers: header("t1"),
			Value:   []byte(`{"id":"s1","productId":"p1","quantity":5,"reserved":1,"price":2100}`),
		},
		kafkago.Message{
			Topic: topic(kafka.TopicStockItemUpdated),
			Key:   []byte("s3"),
			Time:  now,
			Value: []byte(`{"id":"s3","productId":"p2","quantity":1}`),
		},
		kafkago.Message{
			Topic:   topic(kafka.TopicStockItemUpdated),
			Key:     []byte("s2"),
			Time:    now,
			Headers: header("t1"),
			Value:   []byte(`{не json`),
		},
	)
}

func checkPipelineProjection(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()

	if n := count(t, pool, parkedWithoutTenant); n != 1 {
		t.Fatalf("сообщение без магазина — в отравленных без магазина: %d", n)
	}

	if n := count(t, pool, parkedWithTenant); n != 1 {
		t.Fatalf("повреждённое сообщение — в отравленных с магазином: %d", n)
	}
	if n := count(t, pool, pipelineActiveTenant); n != 1 {
		t.Fatal("зеркало реестра заполнено")
	}

	if n := count(t, pool, signals); n != 1 {
		t.Fatal("сигналы остатка и цены: свежий прайс побеждает")
	}
	if n := count(t, pool, pipelineOfferSync); n < 1 {
		t.Fatal("изменения проекции ставят задачу синхронизации индекса")
	}
}

func checkPipelineRestart(t *testing.T, pool *pgxpool.Pool, prefix, group string, event kafkago.Message) {
	t.Helper()

	processed := count(t, pool, pipelineProcessed)

	produce(t, event)
	second := newPipeline(t, pool, prefix, group)
	stopSecond := second.run(t)
	waitFor(t, pool, "новое событие после перезапуска", pipelineUpdatedStock, 1)
	stopSecond()

	if n := count(t, pool, pipelineProcessed); n != processed {
		t.Fatalf("после коммита та же группа не перечитывает сообщения: %d, было %d", n, processed)
	}
	if n := count(t, pool, pipelineParked); n != 2 {
		t.Fatalf("отравленные не дублируются: %d", n)
	}
}

// Повторная доставка той же позиции не применяется дважды: остаток с тем же временем
// публикации и значением — не изменение, отметка processed_events не нужна.
func TestConsumerDeduplicatesRedelivery(t *testing.T) {
	pool := pgtest.Pool(t)
	p := newPipeline(t, pool, "shop", unique("dedup-"))
	defer func() { _ = p.reader.Close() }()

	message := kafkago.Message{
		Topic:     "shop." + kafka.TopicStockItemUpdated,
		Partition: 1,
		Offset:    42,
		Key:       []byte("s1"),
		Time:      time.Now(),
		Headers: []kafkago.Header{
			{Key: kafka.HeaderTenant, Value: []byte("t1")},
		},
		Value: []byte(`{"productId":"p1","quantity":3}`),
	}

	for range 2 {
		if err := p.consumer.Process(context.Background(), message); err != nil {
			t.Fatal(err)
		}
	}

	if n := count(t, pool, pipelineOfferVersion); n != 1 {
		t.Fatalf("повторная доставка той же позиции не применяется дважды: версия %d", n)
	}
	if n := count(t, pool, pipelineProcessed); n != 0 {
		t.Fatal("остаток не пишет отметку processed_events", n)
	}
	if n := count(t, pool, pipelineOfferSync); n != 1 {
		t.Fatal("повтор не ставит вторую задачу синхронизации", n)
	}
}
