package checkout

import (
	"github.com/proshop-app/proshop-marketplace/internal/domain/cart"
)

func cloneState(state State) State {
	state.Groups = append([]Group(nil), state.Groups...)
	for i := range state.Groups {
		g := &state.Groups[i]
		g.Lines = append([]Line(nil), g.Lines...)
		for j := range g.Lines {
			g.Lines[j].Discounts = append([]cart.Discount(nil), g.Lines[j].Discounts...)
		}
		if g.Carriers != nil {
			g.Carriers = append([]string{}, g.Carriers...)
		}
		g.Regions = append([]string(nil), g.Regions...)
		g.Tracking = cloneTracking(g.Tracking)
		g.Steps = append([]OrderStep(nil), g.Steps...)
		g.ReturnRequest = cloneReturnRequest(g.ReturnRequest)
		g.CurrentPrices = append([]PriceChange(nil), g.CurrentPrices...)
		g.ReturnRemaining = append([]Line(nil), g.ReturnRemaining...)
		for j := range g.ReturnRemaining {
			g.ReturnRemaining[j].Discounts = append([]cart.Discount(nil), g.ReturnRemaining[j].Discounts...)
		}
		if g.Quote != nil {
			q := *g.Quote
			g.Quote = &q
		}
	}
	if state.Delivery != nil {
		d := *state.Delivery
		state.Delivery = &d
	}
	return state
}

// cloneTracking отделяет указатель номера от снимка заказа.
func cloneTracking(value *Tracking) *Tracking {
	if value == nil {
		return nil
	}
	result := *value
	if value.Number != nil {
		number := *value.Number
		result.Number = &number
	}
	return &result
}
