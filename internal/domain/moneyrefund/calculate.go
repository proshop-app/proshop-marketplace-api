package moneyrefund

import (
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// Reserve закрепляет диапазоны единиц и доставку за одним обязательством.
func (s *Share) Reserve(o *Operation) error {
	if s.Payment == nil || s.Blocked || (s.Kind != "" && s.Kind != o.Fact.Kind) {
		return ErrBasis
	}
	calculation, err := s.calculate(o.Fact)
	if err != nil {
		return err
	}
	assigned, err := s.Assigned.Add(calculation.Amount)
	if err != nil || assigned.Cmp(s.Payment.Amount) > 0 {
		return ErrBasis
	}
	reserved, err := s.Reserved.Add(calculation.Amount)
	if err != nil {
		return err
	}
	s.Assigned, s.Reserved = assigned, reserved
	s.bind(o.Fact.Kind, calculation)
	o.Calculation = &calculation
	if calculation.Amount.IsZero() {
		o.State = NotRequired
		o.deferWork("", "", nil)
		return nil
	}
	o.deferWork(Queued, "", nil)
	return nil
}

func (s *Share) bind(kind string, calculation Calculation) {
	s.Kind = kind
	if len(calculation.Ranges) == 0 {
		return
	}
	if s.Accepted == nil {
		s.Accepted = make(map[ids.ProductID]int)
	}
	for _, item := range calculation.Ranges {
		s.Accepted[item.ItemID] = item.End
	}
}

func (s *Share) calculate(fact Fact) (Calculation, error) {
	result := Calculation{Version: 1}
	targets := make(map[ids.ProductID]Accepted, len(fact.Items))
	for _, item := range fact.Items {
		targets[item.ItemID] = item
	}
	full := true
	for _, line := range s.Payment.Lines {
		item, present := targets[line.ItemID]
		if present {
			delete(targets, line.ItemID)
		}
		start, quantity := s.Accepted[line.ItemID], item.Accepted
		if fact.Kind == Unclaimed {
			quantity = line.Quantity
		}
		if item.Quantity > line.Quantity || quantity < 0 || quantity > line.Quantity-start {
			return Calculation{}, ErrBasis
		}
		full = full && start+quantity == line.Quantity
		if quantity == 0 {
			continue
		}
		part, err := unitRange(line, start, start+quantity)
		if err != nil {
			return Calculation{}, err
		}
		result.Ranges = append(result.Ranges, part)
		result.Goods, err = result.Goods.Add(part.Amount)
		if err != nil {
			return Calculation{}, err
		}
	}
	if len(targets) != 0 {
		return Calculation{}, ErrBasis
	}
	if full && len(result.Ranges) > 0 {
		result.Outbound = s.Payment.Outbound
	}
	var err error
	result.Amount, err = result.Goods.Add(result.Outbound)
	return result, err
}

func unitRange(line PaidLine, start, end int) (Range, error) {
	quantity := int64(line.Quantity)
	base := money.FromKopecks(line.Paid.Kopecks() / quantity)
	threshold := quantity - line.Paid.Kopecks()%quantity
	ordinary, err := base.MulRatio(int64(end-start), 1)
	if err != nil {
		return Range{}, err
	}
	extra := max(0, int64(end)-threshold) - max(0, int64(start)-threshold)
	amount, err := ordinary.Add(money.FromKopecks(extra))
	return Range{ItemID: line.ItemID, Start: start, End: end, Amount: amount}, err
}

// Finalize снимает активный резерв по авторитетному результату кассы.
func (s *Share) Finalize(o *Operation, state string) error {
	reserved, err := s.Reserved.Sub(o.Calculation.Amount)
	if err != nil || reserved.IsNegative() {
		return ErrConflict
	}
	s.Reserved = reserved
	if state == Succeeded {
		s.Succeeded, err = s.Succeeded.Add(o.Calculation.Amount)
	}
	o.State, o.Stage, o.NextCheckAt = state, "", nil
	return err
}

// Retry повторно резервирует ту же сумму в прежнем обязательстве.
func (s *Share) Retry(o *Operation) error {
	if !o.CanRetry(*s) || o.Calculation == nil {
		return ErrConflict
	}
	reserved, err := s.Reserved.Add(o.Calculation.Amount)
	if err != nil {
		return err
	}
	s.Reserved = reserved
	o.State, o.Stage, o.Failure, o.ReceiptStatus = Pending, Queued, "", ""
	return nil
}
