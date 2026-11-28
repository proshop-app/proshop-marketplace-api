package fake

import (
	"context"
	"slices"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

// Claim повторяет обход взятия в PostgreSQL: полосы «вид × магазин» по кругу от курсора, не больше
// ports.ClaimLaneVisits посещений на вид; полоса готова, только если отдаёт задачу.
func (s *Store) Claim(_ context.Context, request ports.ClaimRequest) (ports.ClaimResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.lanePauses[request.Gate.Key].After(request.Now) {
		request.ExcludeKinds = slices.Concat(request.ExcludeKinds, request.Gate.Kinds)
	}
	walk := claimWalk{request: request, rows: s.data.outbox}
	kinds := walk.kinds()
	if len(kinds) == 0 {
		return ports.ClaimResult{Next: request.After}, nil
	}
	for _, kind := range kinds {
		walk.visit(kind)
	}
	tasks := walk.take()
	taken := make(map[int64]int, len(tasks))
	for n := range tasks {
		taken[tasks[n].ID] = n
	}
	for n := range s.data.outbox {
		if len(taken) == 0 {
			break
		}
		row := &s.data.outbox[n]
		index, claimed := taken[row.ID]
		if claimed {
			row.Attempts++
			row.NextAt = request.LeaseUntil
			tasks[index].Attempts = row.Attempts
			delete(taken, row.ID)
		}
	}
	return ports.ClaimResult{
		Tasks: tasks,
		Next:  walk.next(),
	}, nil
}

// Complete отмечает задачу выполненной.
func (s *Store) Complete(_ context.Context, id int64, attempts int, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.data.outbox {
		row := &s.data.outbox[i]
		if row.ID == id && row.Attempts == attempts && attempts > 0 && row.DoneAt == nil && row.FailedAt == nil {
			row.DoneAt = &at
			row.LastError = ""

			return nil
		}
	}

	return ports.ErrTaskClaimConflict
}

// Retry откладывает задачу.
func (s *Store) Retry(_ context.Context, id int64, attempts int, nextAt time.Time, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.data.outbox {
		row := &s.data.outbox[i]
		if row.ID == id && row.Attempts == attempts && attempts > 0 && row.DoneAt == nil && row.FailedAt == nil {
			row.NextAt = nextAt
			row.LastError = reason

			return nil
		}
	}

	return ports.ErrTaskClaimConflict
}

// Purge удаляет служебные записи старше границ.
func (s *Store) Purge(_ context.Context, request ports.PurgeRequest) (ports.PurgeResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var result ports.PurgeResult
	for key, failure := range s.data.revalidationFailures {
		state, exists := s.data.products[key]
		if !exists || !activeRevalidationFailure(state, failure) {
			delete(s.data.revalidationFailures, key)
			result.RevalidationFailures++
		}
	}

	for id, at := range s.data.processed {
		if at.Before(request.ProcessedBefore) {
			delete(s.data.processed, id)
			result.Processed++
		}
	}

	kept := s.data.outbox[:0]
	for _, row := range s.data.outbox {
		expired := row.FailedAt != nil && row.FailedAt.Before(request.PurchaseQuarantineBefore)
		if row.Kind == "search.purchase" && expired {
			result.PurchaseQuarantine++

			continue
		}

		kept = append(kept, row)
	}
	s.data.outbox = kept

	for key, event := range s.data.parked {
		if event.Control.Status == "resolved" && event.Control.UpdatedAt.Before(request.ParkedBefore) {
			delete(s.data.parked, key)
			result.Parked++
		}
	}

	for id, challenge := range s.data.challenges {
		if challenge.ExpiresAt.Before(request.ChallengesBefore) {
			delete(s.data.challenges, id)
			result.Challenges++
		}
	}

	for key, cached := range s.data.moderation.cachedBulk {
		if cached.ExpiresAt.Before(request.BulkBefore) {
			delete(s.data.moderation.cachedBulk, key)
			result.BulkApprovals++
		}
	}

	for buyerID, state := range s.data.carts {
		if state.ExpiresAt.Before(request.CartsBefore) {
			delete(s.data.carts, buyerID)
			result.Carts++
		}
	}

	return result, nil
}
