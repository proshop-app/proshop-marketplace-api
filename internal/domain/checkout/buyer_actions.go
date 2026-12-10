package checkout

// CancelledBeforeShipment — причина returned у оплаченного заказа, отменённого до отправки.
const CancelledBeforeShipment = "cancelled_before_shipment"

// CancellationByBuyer решает, нужна ли команда магазину. Повтор состоявшейся отмены — не ошибка;
// заказ у перевозчика не отменяется, неоплаченный убирают из покупки отдельной командой.
func (g Group) CancellationByBuyer() (bool, error) {
	if g.OrderID == "" || g.Abandoned {
		return false, ErrOrderNotCancellable
	}
	switch g.EffectiveStatus() {
	case GroupPaid, GroupAssembled:
		return true, nil
	case GroupReturned:
		if g.Reason == CancelledBeforeShipment {
			return false, nil
		}
	}
	return false, ErrOrderNotCancellable
}
