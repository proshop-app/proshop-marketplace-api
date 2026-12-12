package checkout_test

import (
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func TestCheckoutPaidTotalKeepsLastConfirmedStatus(t *testing.T) {
	state := checkout.State{}
	for i, status := range []checkout.GroupStatus{
		checkout.GroupPaid,
		checkout.GroupShipped,
		checkout.GroupDelivered,
		checkout.GroupAwaitingPayment,
		checkout.GroupCancelled,
		checkout.GroupReturned,
		checkout.GroupSellerUnreachable,
	} {
		group := checkout.Group{
			Status:        status,
			Goods:         money.FromKopecks(100),
			DeliveryPrice: money.FromKopecks(10),
			Lines:         []checkout.Line{{Price: money.FromKopecks(100), Quantity: 1}},
		}
		if i == 6 {
			group.OrderID = "accepted-order"
			group.LastOrderStatus = checkout.GroupPaid
		}
		state.Groups = append(state.Groups, group)
	}
	state.GoodsTotal = money.FromKopecks(600)
	state.DeliveryTotal = money.FromKopecks(60)
	state.Total = money.FromKopecks(660)
	body, err := toCheckoutJSON(state)
	if err != nil || body.PaidTotal != 550 || body.BaseTotal != 600 || body.Discount != 0 || body.Total != 660 {
		t.Fatalf("смешанные статусы: %+v, %v", body, err)
	}
}
