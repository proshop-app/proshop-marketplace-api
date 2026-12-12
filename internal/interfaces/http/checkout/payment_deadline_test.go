package checkout

import (
	"testing"
	"time"

	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	checkoutview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/checkout/view"
)

func TestCheckoutResponseUsesEffectivePaymentDeadline(t *testing.T) {
	due := time.Date(2026, 11, 22, 10, 10, 0, 0, time.UTC)
	for _, held := range []time.Time{{}, due.Add(-time.Minute), due.Add(4 * time.Minute)} {
		group := checkout.Group{
			ExpiresAt:        due,
			PaymentHeldUntil: held,
		}
		view, err := appcheckout.GroupSnapshot(group)
		response := checkoutview.Group(view)
		want := due
		if !held.IsZero() {
			want = held
		}
		if err != nil || response.ExpiresAt == nil || !response.ExpiresAt.Equal(want) {
			t.Fatal("публичный срок должен учитывать удержание", response, err)
		}
	}
}
