package messaging_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/messaging"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/event"
	"github.com/proshop-app/proshop-marketplace/internal/domain/operator"
)

type decisionTrace struct {
	store    *fake.Store
	steps    []string
	key      string
	snapshot ports.EventDecision
	task     ports.NewTask
	saveErr  error
}

type decisionTx struct {
	ports.Tx
	trace *decisionTrace
}

type decisionEvents struct {
	ports.ParkedEvents
	trace *decisionTrace
}

type decisionOutbox struct {
	ports.Outbox
	trace *decisionTrace
}

func (s *decisionTrace) Do(ctx context.Context, run func(context.Context, ports.Tx) error) error {
	s.steps = append(s.steps, "begin")
	err := s.store.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		return run(ctx, decisionTx{Tx: tx, trace: s})
	})
	if err != nil {
		s.steps = append(s.steps, "rollback")
	} else {
		s.steps = append(s.steps, "commit")
	}
	return err
}

func (tx decisionTx) Parked() ports.ParkedEvents {
	return decisionEvents{ParkedEvents: tx.Tx.Parked(), trace: tx.trace}
}

func (tx decisionTx) Outbox() ports.Outbox {
	return decisionOutbox{Outbox: tx.Tx.Outbox(), trace: tx.trace}
}

func (r decisionEvents) Decision(ctx context.Context, key string, now time.Time) (ports.EventDecision, bool, error) {
	r.trace.steps = append(r.trace.steps, "decision")
	r.trace.key = key
	return r.ParkedEvents.Decision(ctx, key, now)
}

func (r decisionEvents) Get(ctx context.Context, id int64) (ports.ParkedEvent, error) {
	r.trace.steps = append(r.trace.steps, "get")
	return r.ParkedEvents.Get(ctx, id)
}

func (r decisionEvents) Update(ctx context.Context, aggregate *event.Event, failure string, attempts int) error {
	r.trace.steps = append(r.trace.steps, "update")
	return r.ParkedEvents.Update(ctx, aggregate, failure, attempts)
}

func (r decisionEvents) SaveDecision(ctx context.Context, key string, decision ports.EventDecision) error {
	r.trace.steps = append(r.trace.steps, "save")
	r.trace.snapshot = decision
	if r.trace.saveErr != nil {
		return r.trace.saveErr
	}
	return r.ParkedEvents.SaveDecision(ctx, key, decision)
}

func (r decisionOutbox) Enqueue(ctx context.Context, task ports.NewTask) error {
	r.trace.steps = append(r.trace.steps, "enqueue")
	r.trace.task = task
	return r.Outbox.Enqueue(ctx, task)
}

func TestEventDecisionTransactionOrderAndPersistedKey(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	store := fake.NewStore()
	if err := messaging.NewParker(store).Park(ctx, ports.ParkedEvent{
		Topic:    "topic",
		TenantID: "t1",
		ParkedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	trace := &decisionTrace{store: store, saveErr: errors.New("ошибка записи ответа")}
	service := messaging.NewEvents(trace, fake.NewClock(now), &fake.Replay{})
	actor := operator.Principal{ID: "op1", Role: operator.Role}
	decide := func() (ports.ParkedEvent, error) {
		return service.DecideWithKey(ctx, actor, 1, 1, true, " note ", "k1")
	}

	failed, err := decide()
	if !errors.Is(err, trace.saveErr) || failed.Control.Version != 2 || len(store.OutboxRows()) != 0 {
		t.Fatal(failed.Control, err, store.OutboxRows())
	}
	assertDecisionSteps(t, trace, "begin", "decision", "get", "update", "enqueue", "save", "rollback")
	trace.saveErr = nil

	result, err := decide()
	if err != nil || result.Control.Version != 2 || result.Control.Status != event.Queued {
		t.Fatal(result, err)
	}
	assertDecisionSteps(t, trace, "begin", "decision", "get", "update", "enqueue", "save", "commit")
	if trace.key != "956b980dd1e34428cc1870722beb867159fbd18ceed04851c5373972b74abfac" ||
		trace.snapshot.Fingerprint != "2825aa13c1086e1fba8dfa4281cd744b9dad0ef39590dbe1b164a325855cc8c7" ||
		!trace.snapshot.ExpiresAt.Equal(now.Add(messaging.DecisionTTL)) {
		t.Fatal(trace.key, trace.snapshot)
	}
	if trace.task.DedupKey != "messaging.event.replay:1:2" || trace.task.TenantID != "t1" ||
		string(trace.task.Payload) != `{"eventId":1,"decisionVersion":2}` || !trace.task.At.Equal(now) {
		t.Fatal(trace.task)
	}

	cached, err := decide()
	if err != nil || cached.Control != result.Control {
		t.Fatal(cached, err)
	}
	assertDecisionSteps(t, trace, "begin", "decision", "commit")

	current, err := service.Decide(ctx, actor, 1, 1, false, "закрыть")
	if !errors.Is(err, event.ErrConflict) || current.Control != result.Control {
		t.Fatal(current, err)
	}
	assertDecisionSteps(t, trace, "begin", "get", "rollback", "begin", "get", "commit")
}

func assertDecisionSteps(t *testing.T, trace *decisionTrace, want ...string) {
	t.Helper()
	if !slices.Equal(trace.steps, want) {
		t.Fatalf("операции %v, ожидались %v", trace.steps, want)
	}
	trace.steps = nil
}
