package messaging

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/event"
	"github.com/proshop-app/proshop-marketplace/internal/domain/operator"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// DecisionTTL — срок повторного получения первоначального успешного ответа.
const DecisionTTL = 24 * time.Hour

type eventDecisionCommand struct {
	actorID         string
	id              int64
	expectedVersion int64
	retry           bool
	note            string
}

type eventDecisionKey struct {
	storageKey  string
	fingerprint string
}

// Decide атомарно сохраняет решение, аудит и задачу повторной обработки.
func (s *Events) Decide(
	ctx context.Context,
	actor operator.Principal,
	id int64,
	expectedVersion int64,
	retry bool,
	note string,
) (ports.ParkedEvent, error) {
	return s.DecideWithKey(ctx, actor, id, expectedVersion, retry, note, "")
}

// DecideWithKey сохраняет успешный ответ атомарно; пустой ключ оставляет проверку версии.
func (s *Events) DecideWithKey(
	ctx context.Context,
	actor operator.Principal,
	id int64,
	expectedVersion int64,
	retry bool,
	note string,
	key string,
) (ports.ParkedEvent, error) {
	if err := operator.Require(actor); err != nil {
		return ports.ParkedEvent{}, err
	}
	command := eventDecisionCommand{
		actorID:         actor.ID,
		id:              id,
		expectedVersion: expectedVersion,
		retry:           retry,
		note:            note,
	}
	decisionKey, err := newEventDecisionKey(command, key)
	if err != nil {
		return ports.ParkedEvent{}, err
	}
	var result ports.ParkedEvent
	err = s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		var err error
		result, err = s.decideEvent(ctx, tx, command, decisionKey)
		return err
	})
	if errors.Is(err, event.ErrConflict) {
		// CAS мог проиграть уже после чтения: возвращаем актуальный снимок вне откатившейся транзакции.
		current, readErr := s.readParkedEvent(ctx, id)
		if readErr != nil {
			return ports.ParkedEvent{}, readErr
		}
		result = current
	}
	return result, err
}

func newEventDecisionKey(command eventDecisionCommand, key string) (eventDecisionKey, error) {
	if key == "" {
		return eventDecisionKey{}, nil
	}
	// Хеши должны совпасть с ключами и отпечатками уже сохранённых ответов.
	identity, err := json.Marshal([]string{command.actorID, key})
	if err != nil {
		return eventDecisionKey{}, err
	}
	request, err := json.Marshal([]any{command.id, command.expectedVersion, command.retry, command.note})
	if err != nil {
		return eventDecisionKey{}, err
	}
	return eventDecisionKey{
		storageKey:  fmt.Sprintf("%x", sha256.Sum256(identity)),
		fingerprint: fmt.Sprintf("%x", sha256.Sum256(request)),
	}, nil
}

func (s *Events) decideEvent(
	ctx context.Context,
	tx ports.Tx,
	command eventDecisionCommand,
	key eventDecisionKey,
) (ports.ParkedEvent, error) {
	if key.storageKey != "" {
		cached, found, err := tx.Parked().Decision(ctx, key.storageKey, s.clock.Now())
		switch {
		case err != nil:
			return ports.ParkedEvent{}, err
		case found && cached.Fingerprint != key.fingerprint:
			return ports.ParkedEvent{}, event.ErrKeyReused
		case found:
			return cached.Result, nil
		}
	}
	result, err := s.applyEventDecision(ctx, tx, command)
	if err != nil || key.storageKey == "" {
		return result, err
	}
	return result, tx.Parked().SaveDecision(ctx, key.storageKey, ports.EventDecision{
		Fingerprint: key.fingerprint,
		Result:      result,
		ExpiresAt:   result.Control.UpdatedAt.Add(DecisionTTL),
	})
}

func (s *Events) applyEventDecision(
	ctx context.Context,
	tx ports.Tx,
	command eventDecisionCommand,
) (ports.ParkedEvent, error) {
	stored, err := tx.Parked().Get(ctx, command.id)
	if err != nil {
		return ports.ParkedEvent{}, err
	}
	if command.expectedVersion != stored.Control.Version {
		return stored, event.ErrConflict
	}
	aggregate := event.Restore(stored.Control)
	now := s.clock.Now()
	if err := aggregate.Decide(command.retry, command.note, command.actorID, now); err != nil {
		return stored, err
	}
	if err := tx.Parked().Update(ctx, aggregate, "", 0); err != nil {
		return stored, err
	}
	if command.retry {
		decision := replayTask{EventID: command.id, DecisionVersion: aggregate.State().Version}
		if err := enqueueEventReplay(ctx, tx, stored.TenantID, decision, now); err != nil {
			return stored, err
		}
	}
	stored.Control = aggregate.State()
	return stored, nil
}

func enqueueEventReplay(
	ctx context.Context,
	tx ports.Tx,
	tenantID string,
	decision replayTask,
	now time.Time,
) error {
	payload, err := json.Marshal(decision)
	if err != nil {
		return err
	}
	return tx.Outbox().Enqueue(ctx, ports.NewTask{
		Kind:     TaskReplay,
		TenantID: ids.TenantID(tenantID),
		DedupKey: TaskReplay + ":" + strconv.FormatInt(decision.EventID, 10) + ":" +
			strconv.FormatInt(decision.DecisionVersion, 10),
		Payload: payload,
		At:      now,
	})
}
