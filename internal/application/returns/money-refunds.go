package returns

import (
	"slices"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
)

func receiptFact(event Event) (moneyrefund.Fact, error) {
	s := event.Snapshot
	r := s.Receipt
	if r == nil || event.MoneyRefundBasisVersion == 0 {
		return moneyrefund.Fact{}, nil
	}
	if event.MoneyRefundBasisVersion != 1 || s.Status != "approved" || s.ShippingPayer != "store" ||
		s.CompletedAt == nil || r.AcceptedAt.IsZero() || !r.AcceptedAt.Equal(*s.CompletedAt) ||
		(s.Dispute != nil && s.Dispute.Status != "resolved") || len(r.Items) != len(s.Items) {
		return moneyrefund.Fact{}, moneyrefund.ErrBasis
	}

	items := make(map[string]int, len(s.Items))
	for _, item := range s.Items {
		items[string(item.ItemID)] = item.Quantity
	}
	f := moneyrefund.Fact{
		Address: moneyrefund.Address{
			PurchaseID:         event.PurchaseID,
			TenantID:           s.TenantID,
			GroupID:            s.GroupID,
			OrderID:            s.OrderID,
			ExternalCheckoutID: s.ExternalCheckoutID,
		},
		Kind:    moneyrefund.Receipt,
		BasisID: string(s.ID),
		At:      r.AcceptedAt.UTC(),
	}
	for _, item := range r.Items {
		id := string(item.ItemID)
		if item.Quantity < 1 || items[id] != item.Quantity || item.AcceptedQuantity < 0 ||
			item.AcceptedQuantity > item.Quantity || item.DifferenceQuantity != item.Quantity-item.AcceptedQuantity {
			return moneyrefund.Fact{}, moneyrefund.ErrBasis
		}
		delete(items, id)
		f.Items = append(f.Items, moneyrefund.Accepted{
			ItemID:   item.ItemID,
			Quantity: item.Quantity,
			Accepted: item.AcceptedQuantity,
		})
	}
	slices.SortFunc(f.Items, func(a, b moneyrefund.Accepted) int {
		return strings.Compare(string(a.ItemID), string(b.ItemID))
	})
	return f, nil
}
