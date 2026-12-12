package http_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	appreturns "github.com/proshop-app/proshop-marketplace/internal/application/returns"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	transport "github.com/proshop-app/proshop-marketplace/internal/interfaces/http"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type buyerPhotoRequest struct {
	address returns.Address
	buyer   ids.UUID
}

type buyerPhotoShop struct {
	ports.SellerReturns
	calls chan buyerPhotoRequest
	link  ports.ReturnPhotoLink
}

func TestBuyerReturnPhotos(t *testing.T) {
	store := fake.NewStore()
	shop := &buyerPhotoShop{
		calls: make(chan buyerPhotoRequest, 2),
		link: ports.ReturnPhotoLink{
			PhotoID:   "00000000-0000-4000-8000-000000000004",
			URL:       "https://bucket.example/signed-photo",
			ExpiresAt: t0.Add(5 * time.Minute),
		},
	}
	e := newEnv(t, func(deps *transport.Deps) {
		deps.Returns.Service = appreturns.NewService(store, store, shop, nil, nil)
	})
	cookie := e.login(t)
	me := e.session(t, http.MethodGet, "/api/v1/me", "", cookie)
	buyer := ids.UUID(me.body["id"].(string))
	const other ids.UUID = "00000000-0000-4000-8000-000000000009"

	ownPath, ownAddress := seedPhotoReturn(
		t,
		store,
		buyer,
		"10000000-0000-4000-8000-000000000001",
		"20000000-0000-4000-8000-000000000001",
	)
	otherPath, _ := seedPhotoReturn(
		t,
		store,
		other,
		"10000000-0000-4000-8000-000000000002",
		"20000000-0000-4000-8000-000000000002",
	)

	t.Run("владелец получает ссылку одним вызовом магазина", func(t *testing.T) {
		assertBuyerPhotoResponse(t, e, ownPath, cookie, shop.link)
		if len(shop.calls) != 1 {
			t.Fatalf("вызовов магазина: %d, ожидался один", len(shop.calls))
		}
		if called := <-shop.calls; called.address != ownAddress || called.buyer != buyer {
			t.Fatalf("адрес и покупатель для магазина: %+v", called)
		}
	})
	t.Run("чужая покупка даёт 404 до вызова магазина", func(t *testing.T) {
		path := otherPath + "?buyerId=" + string(other)
		r := e.session(t, http.MethodGet, path, "", cookie, "X-Marketplace-Money-Unit", "")
		if r.status != http.StatusNotFound || errorCode(r) != "returns.not_found" || len(shop.calls) != 0 {
			t.Fatalf("чужая покупка: %+v, вызовов магазина: %d", r, len(shop.calls))
		}
	})
}

func (s *buyerPhotoShop) BuyerReturnPhotoLinks(
	_ context.Context, address returns.Address, buyer ids.UUID,
) ([]ports.ReturnPhotoLink, error) {
	select {
	case s.calls <- buyerPhotoRequest{address: address, buyer: buyer}:
		return []ports.ReturnPhotoLink{s.link}, nil
	default:
		return nil, returns.ErrUnavailable
	}
}

func seedPhotoReturn(
	t *testing.T, store *fake.Store, buyer, purchase, id ids.UUID,
) (string, returns.Address) {
	t.Helper()
	ctx := context.Background()
	line := checkout.Line{
		Offer:    ids.OfferID{Tenant: "t1", Product: "p1"},
		Quantity: 1,
	}
	c, err := checkout.New(purchase, buyer, string(purchase), []checkout.Line{line}, t0)
	if err != nil {
		t.Fatal(err)
	}
	address := returns.Address{
		TenantID:           "t1",
		ExternalCheckoutID: c.State().Groups[0].ExternalCheckoutID,
		GroupID:            "t1",
		ID:                 id,
	}
	snapshot := returns.Snapshot{
		Address:  address,
		Revision: 1,
	}
	if err := store.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		if err := tx.Checkouts().Add(ctx, c); err != nil {
			return err
		}
		return tx.Returns().Apply(ctx, purchase, snapshot)
	}); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/checkout/" + string(purchase) + "/returns/t1/" + string(id) + "/photos"
	return path, address
}

func assertBuyerPhotoResponse(t *testing.T, e *env, path, cookie string, want ports.ReturnPhotoLink) {
	t.Helper()
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, e.server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.AddCookie(&http.Cookie{Name: httpkit.SessionCookie, Value: cookie})
	response, err := e.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	var photos []ports.ReturnPhotoLink
	if err := json.NewDecoder(response.Body).Decode(&photos); err != nil {
		t.Fatalf("HTTP %d: %v", response.StatusCode, err)
	}
	if response.StatusCode != http.StatusOK || len(photos) != 1 || photos[0] != want ||
		response.Header.Get("Cache-Control") != "private, no-store" ||
		response.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("фото владельца: HTTP %d, заголовки %v, фото %+v", response.StatusCode, response.Header, photos)
	}
}
