package offerview

import (
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
)

func TestSalesCountFollowsStockRevisionAndAcceptsReturns(t *testing.T) {
	at := time.Unix(100, 0)
	product := catalog.ProductState{SalesCount: 9, StockRevision: 10}
	signals := catalog.NewSignals("shop", "sku")
	for _, step := range []struct {
		revision int64
		count    int64
		changed  bool
		want     int64
	}{
		{9, 8, true, 9},
		{11, 10, true, 10},
		{11, 10, false, 10},
		{10, 9, false, 10},
		{12, 9, true, 9},
	} {
		signal := catalog.StockSignal{
			At:         at,
			Available:  5,
			SalesCount: &step.count,
			Revision:   step.revision,
		}
		changed, err := signals.ApplyStock(signal, at)
		if err != nil || changed != step.changed {
			t.Fatalf("ревизия %d: changed = %v, ошибка %v", step.revision, changed, err)
		}
		if count := catalog.SalesCountOf(product, signals); count != step.want {
			t.Fatalf("ревизия %d: продаж %d, ожидалось %d", step.revision, count, step.want)
		}
		signals.MarkSaved()
	}
}
