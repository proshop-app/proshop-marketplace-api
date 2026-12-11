package moneyrefund

import "github.com/proshop-app/proshop-marketplace/pkg/money"

// UpdateSummary переносит вклад операции между состояниями без чтения других операций.
func (s *Share) UpdateSummary(before, current Operation) error {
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
