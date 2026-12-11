package moneyrefund

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// UpdateProjection поднимает версии и переносит вклад операции без чтения других операций.
func (s *Share) UpdateProjection(before Operation, current *Operation, now time.Time) error {
	current.advance(now)
	s.Version++
	return s.updateSummary(before, *current)
}

func (s *Share) updateSummary(before, current Operation) error {
	s.Summary.Currency = RUB
	if s.Confirmed {
		s.Summary.Mode = Test
	}
	s.Summary.UpdatedAt = current.UpdatedAt
	if err := s.Summary.adjust(before, -1); err != nil {
		return err
	}
	return s.Summary.adjust(current, 1)
}

func (s *Summary) adjust(o Operation, direction int) error {
	var amount money.Money
	if o.Calculation != nil {
		var err error
		amount, err = o.Calculation.Amount.MulRatio(int64(direction), 1)
		if err != nil {
			return err
		}
	}
	var err error
	switch o.State {
	case Pending:
		s.PendingCount += direction
		if o.Calculation == nil {
			s.PendingUnknownCount += direction
		}
		s.PendingKnown, err = s.PendingKnown.Add(amount)
	case Succeeded:
		s.Succeeded, err = s.Succeeded.Add(amount)
	case Failed:
		s.FailedCount += direction
		if o.Calculation == nil {
			s.FailedUnknownCount += direction
		}
		s.FailedKnown, err = s.FailedKnown.Add(amount)
	case NotRequired:
		s.NotRequiredCount += direction
	}
	return err
}
