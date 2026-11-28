package checkout

func (c *Checkout) rollup() {
	if (c.Status() == StatusDraft || c.Status() == StatusConfirmed) && !c.HasPaidGroups() {
		return
	}
	paid, cancelled, pending := 0, 0, 0
	for _, g := range c.state.Groups {
		if g.Paid() {
			paid++
			continue
		}
		switch g.EffectiveStatus() {
		case GroupCancellationRequested, GroupRejected, GroupCancelled,
			GroupPriceChanged, GroupDeliveryUnavailable, GroupUnconfirmed:
			cancelled++
		case GroupCreating, GroupSellerUnreachable, GroupCreationExpired:
			pending++
		}
	}
	switch {
	case paid > 0 && paid+cancelled == len(c.state.Groups):
		c.state.Status = StatusPaid
	case paid > 0:
		c.state.Status = StatusPartiallyPaid
	case cancelled == len(c.state.Groups):
		c.state.Status = StatusCancelled
	case pending > 0:
		c.state.Status = StatusCreatingOrders
	default:
		c.state.Status = StatusAwaitingPayment
	}
}

// allowed — порядок исполнения заказа. Пропуск шагов допустим; назад заказ идёт
// только из собранного в работу: до передачи перевозчику магазин вправе вернуть его на сборку.
func allowed(from, to GroupStatus) bool {
	if from == to {
		return orderStage(from) > 0
	}
	switch from {
	case GroupAwaitingPayment:
		return orderStage(to) > 0
	case GroupAssembled:
		return to == GroupPaid || fulfilment(from, to)
	case GroupPaid, GroupShipped, GroupAwaitingPickup, GroupDelivered:
		return fulfilment(from, to)
	}
	return false
}

// ShopOrderStatus отличает словарь статусов заказа магазина от локальных статусов группы.
func ShopOrderStatus(status GroupStatus) bool { return orderStage(status) > 0 }

// fulfilment — движение оплаченного заказа вперёд; отмена неоплаченного сюда не входит.
func fulfilment(from, to GroupStatus) bool {
	return to != GroupCancelled && orderStage(to) > orderStage(from)
}

// orderStage — место статуса заказа магазина на его пути; ноль — локальный статус группы.
func orderStage(status GroupStatus) int {
	switch status {
	case GroupAwaitingPayment:
		return 1
	case GroupPaid:
		return 2
	case GroupAssembled:
		return 3
	case GroupShipped:
		return 4
	case GroupAwaitingPickup:
		return 5
	case GroupDelivered:
		return 6
	case GroupReturned, GroupCancelled:
		return 7
	}
	return 0
}
