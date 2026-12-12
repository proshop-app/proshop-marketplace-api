package checkout

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

type checkoutReadResponse struct {
	Items  []json.RawMessage       `json:"items"`
	Issues []appcheckout.ReadIssue `json:"issues"`
	Next   string                  `json:"next"`
	Error  httpkit.ErrorDetail     `json:"error"`
}

func TestCheckoutGetClassifiesInvalidSnapshotHTTP(t *testing.T) {
	const id ids.UUID = "f0000000-0000-4000-8000-000000000001"
	const owner ids.UUID = "f0000000-0000-4000-8000-000000000002"
	now := time.Date(2026, time.October, 23, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name      string
		createdAt time.Time
		goods     money.Money
	}{
		{name: "итоги", createdAt: now, goods: money.FromKopecks(1)},
		{name: "дата вне JSON", createdAt: now.AddDate(8000, 0, 0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := fake.NewStore()
			service := appcheckout.NewService(store, nil, nil, nil, nil, fake.NewClock(now), appcheckout.Config{})
			handlers := &Handlers{checkouts: service}
			state := checkout.State{
				ID:             id,
				BuyerID:        owner,
				IdempotencyKey: "invalid-snapshot",
				CreatedAt:      tc.createdAt,
				GoodsTotal:     tc.goods,
				Groups:         []checkout.Group{{TenantID: "t1"}},
			}
			if err := store.Do(context.Background(), func(ctx context.Context, tx ports.Tx) error {
				return tx.Checkouts().Add(ctx, checkout.Restore(state))
			}); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.SetPathValue("checkoutId", string(id))
			record := httptest.NewRecorder()
			handlers.Get(record, httpkit.WithBuyer(req, owner))
			var body checkoutReadResponse
			if err := json.Unmarshal(record.Body.Bytes(), &body); err != nil ||
				record.Code != http.StatusInternalServerError || body.Error.Code != checkout.ErrUnreadable.Key() {
				t.Fatalf("повреждённый снимок: %d %s", record.Code, record.Body)
			}
		})
	}
}
