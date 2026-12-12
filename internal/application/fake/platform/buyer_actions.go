package platform

import "github.com/proshop-app/proshop-marketplace/internal/domain/checkout"

// CancelPaid переводит оплаченный заказ в отменённый до передачи перевозчику.
func CancelPaid(order *checkout.SellerOrder) error {
	switch {
	case order.Status == checkout.GroupPaid || order.Status == checkout.GroupAssembled:
		order.Status, order.Reason = checkout.GroupReturned, checkout.CancelledBeforeShipment
		order.Revision++
	case order.Status == checkout.GroupReturned && order.Reason == checkout.CancelledBeforeShipment:
	default:
		return checkout.ErrOrderNotCancellable
	}
	return nil
}
