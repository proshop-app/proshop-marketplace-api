package moneyrefund_test

import (
	"errors"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func TestRefundAllocationAcrossReceipts(t *testing.T) {
	share := moneyrefund.Share{Payment: &moneyrefund.Payment{
		Amount:   money.FromKopecks(222000),
		Outbound: money.FromKopecks(15000),
		Lines: []moneyrefund.PaidLine{
			{ItemID: "X", Quantity: 2, Paid: money.FromKopecks(180000)},
			{ItemID: "Y", Quantity: 1, Paid: money.FromKopecks(27000)},
		},
	}}
	first := acceptedReceipt("X", 1)
	if err := moneyrefund.NewTransition(&share, &first).Reserve(); err != nil {
		t.Fatal(err)
	}
	if first.Calculation.Amount.Kopecks() != 90000 || !first.Calculation.Outbound.IsZero() {
		t.Fatalf("первая приёмка: %+v", first.Calculation)
	}
	failure := moneyrefund.CashObservation{
		Result:  moneyrefund.CashResult{State: moneyrefund.Failed},
		Matches: true,
	}
	if err := moneyrefund.NewTransition(&share, &first).ApplyCash(failure); err != nil {
		t.Fatal(err)
	}

	last := acceptedReceipt("X", 1)
	last.Fact.Items = append(last.Fact.Items, moneyrefund.Accepted{ItemID: "Y", Quantity: 1, Accepted: 1})
	if err := moneyrefund.NewTransition(&share, &last).Reserve(); err != nil {
		t.Fatal(err)
	}
	if last.Calculation.Amount.Kopecks() != 132000 || last.Calculation.Outbound.Kopecks() != 15000 {
		t.Fatalf("получена вся группа: %+v", last.Calculation)
	}
	if err := moneyrefund.NewTransition(&share, &first).Retry(); err != nil || share.Reserved.Kopecks() != 222000 {
		t.Fatalf("старый резерв восстановлен: %+v, %v", share, err)
	}
	duplicateUnits := acceptedReceipt("X", 1)
	if err := moneyrefund.NewTransition(&share, &duplicateUnits).Reserve(); !errors.Is(err, moneyrefund.ErrBasis) {
		t.Fatalf("повторная выдача количества: %v", err)
	}
	unclaimed := moneyrefund.Operation{Fact: moneyrefund.Fact{Kind: moneyrefund.Unclaimed}}
	if err := moneyrefund.NewTransition(&share, &unclaimed).Reserve(); !errors.Is(err, moneyrefund.ErrBasis) {
		t.Fatalf("невыкуп после приёмки: %v", err)
	}
}

func TestRefundRemainderAndFreeLine(t *testing.T) {
	share := moneyrefund.Share{Payment: &moneyrefund.Payment{
		Amount:   money.FromKopecks(1011),
		Outbound: money.FromKopecks(10),
		Lines: []moneyrefund.PaidLine{
			{ItemID: "X", Quantity: 3, Paid: money.FromKopecks(1001)},
			{ItemID: "free", Quantity: 1},
		},
	}}
	zero := acceptedReceipt("X", 0)
	if err := moneyrefund.NewTransition(&share, &zero).Reserve(); err != nil || zero.State != moneyrefund.NotRequired {
		t.Fatalf("нулевая приёмка: %+v, %v", zero, err)
	}
	for _, expected := range []int64{333, 334, 334} {
		operation := acceptedReceipt("X", 1)
		transition := moneyrefund.NewTransition(&share, &operation)
		if err := transition.Reserve(); err != nil || operation.Calculation.Amount.Kopecks() != expected {
			t.Fatalf("ожидалось %d копеек: %+v, %v", expected, operation.Calculation, err)
		}
	}
	free := acceptedReceipt("free", 1)
	if err := moneyrefund.NewTransition(&share, &free).Reserve(); err != nil {
		t.Fatal(err)
	}
	if !free.Calculation.Goods.IsZero() || free.Calculation.Outbound.Kopecks() != 10 {
		t.Fatalf("последняя бесплатная единица и доставка: %+v", free.Calculation)
	}
}

func TestRefundUnclaimedIncludesAllPaidShipping(t *testing.T) {
	share := moneyrefund.Share{Payment: &moneyrefund.Payment{
		Amount:   money.FromKopecks(750),
		Outbound: money.FromKopecks(50),
		Lines:    []moneyrefund.PaidLine{{ItemID: "X", Quantity: 2, Paid: money.FromKopecks(700)}},
	}}
	o := moneyrefund.Operation{Fact: moneyrefund.Fact{Kind: moneyrefund.Unclaimed}}
	if err := moneyrefund.NewTransition(&share, &o).Reserve(); err != nil || o.Calculation.Amount.Kopecks() != 750 {
		t.Fatalf("невыкуп: %+v, %v", o.Calculation, err)
	}
	receipt := acceptedReceipt("X", 1)
	if err := moneyrefund.NewTransition(&share, &receipt).Reserve(); !errors.Is(err, moneyrefund.ErrBasis) {
		t.Fatalf("приёмка после невыкупа: %v", err)
	}
}

func acceptedReceipt(id ids.ProductID, quantity int) moneyrefund.Operation {
	return moneyrefund.Operation{
		State: moneyrefund.Pending,
		Fact: moneyrefund.Fact{
			Kind:  moneyrefund.Receipt,
			Items: []moneyrefund.Accepted{{ItemID: id, Quantity: 1, Accepted: quantity}},
		},
	}
}
