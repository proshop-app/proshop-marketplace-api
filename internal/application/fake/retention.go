package fake

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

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
