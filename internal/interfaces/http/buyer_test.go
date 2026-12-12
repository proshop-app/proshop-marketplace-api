package http_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	transport "github.com/proshop-app/proshop-marketplace/internal/interfaces/http"
	httpbuyer "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/buyer"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// session — запрос с кукой сессии покупателя.
var w3BuyerDelivery = participant.DeliverySettings{Regions: []string{"RU-MOW"}, Carriers: []string{"cdek", "yandex"}}

func (e *env) session(t *testing.T, method, path, body, cookie string, headers ...string) response {
	t.Helper()

	request, err := http.NewRequest(method, e.server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if cookie != "" {
		request.AddCookie(&http.Cookie{Name: httpkit.SessionCookie, Value: cookie})
	}
	request.Header.Set("X-Marketplace-Money-Unit", "RUB")
	if method == http.MethodPost && path == "/api/v1/cart/lines" {
		key := e.session(t, http.MethodGet, "/api/v1/cart/add-key", "", cookie)
		if key.status == http.StatusOK {
			request.Header.Set("Idempotency-Key", key.body["key"].(string))
		}
	}
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i+1] == "" {
			request.Header.Del(headers[i])
		} else {
			request.Header.Set(headers[i], headers[i+1])
		}
	}

	raw, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Body.Close() }()
	out := response{status: raw.StatusCode, header: raw.Header}
	data, _ := io.ReadAll(raw.Body)
	if len(data) > 0 && strings.HasPrefix(raw.Header.Get("Content-Type"), "application/json") {
		out.body = decode(t, data)
	} else if len(data) > 0 {
		out.body = map[string]any{"text": string(data)}
	}

	return out
}

// login проходит вход по звонку и отдаёт токен из куки.
func (e *env) login(t *testing.T) string {
	t.Helper()
	started := e.session(t, http.MethodPost, "/api/v1/auth/call", `{"phone":"+7 925 123-45-67"}`, "")
	if started.status != http.StatusCreated || started.body["callPhonePretty"] != "+7 (800) 500-8275" ||
		started.body["status"] != "pending" {
		t.Fatalf("начало входа: %+v", started)
	}
	challenge := started.body["challengeId"].(string)
	pending := e.session(t, http.MethodPost, "/api/v1/auth/call/check", `{"challengeId":"`+challenge+`"}`, "")
	if pending.status != http.StatusOK || pending.body["status"] != "pending" ||
		pending.header.Get("Set-Cookie") != "" {
		t.Fatalf("звонка ещё не было: %+v", pending)
	}
	form := url.Values{"data[0]": {"callcheck_status\nref-1\n401\n1500000000"}}
	e.calls.Set("ref-1", buyer.CallConfirmed)

	ack, err := http.PostForm(e.server.URL+"/api/v1/auth/webhooks/smsru", form)
	if err != nil {
		t.Fatal(err)
	}
	text, _ := io.ReadAll(ack.Body)
	_ = ack.Body.Close()
	if string(text) != "100" {
		t.Fatalf("ответ шлюзу: %q", text)
	}
	confirmed := e.session(t, http.MethodPost, "/api/v1/auth/call/check", `{"challengeId":"`+challenge+`"}`, "")
	if confirmed.status != http.StatusOK || confirmed.body["status"] != "confirmed" || confirmed.body["buyer"] == nil {
		t.Fatalf("вход состоялся: %+v", confirmed)
	}
	if _, leaked := confirmed.body["token"]; leaked {
		t.Fatal("токен сессии не уходит в тело ответа")
	}

	var cookie *http.Cookie
	for _, c := range (&http.Response{Header: confirmed.header}).Cookies() {
		if c.Name == httpbuyer.RefreshCookie {
			e.refreshKey = c.Value
		}
		if c.Name == httpkit.SessionCookie {
			cookie = c
		}
	}
	if cookie == nil || !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode ||
		cookie.Path != "/" {
		t.Fatalf("кука __Host-: %+v", cookie)
	}

	return cookie.Value
}

func TestLoginFlow(t *testing.T) {
	e := newEnv(t)
	token := e.login(t)
	r := e.session(t, http.MethodGet, "/api/v1/me", "", "")
	if r.status != http.StatusUnauthorized || errorCode(r) != "buyer.unauthorized" {
		t.Fatalf("без сессии: %+v", r)
	}

	r = e.session(t, http.MethodGet, "/api/v1/me", "", token)
	if r.status != http.StatusOK || r.body["phone"] != "79251234567" {
		t.Fatalf("покупатель сессии: %+v", r)
	}

	r = e.session(t, http.MethodGet, "/api/v1/me", "", "", "Authorization", "Bearer "+token)
	if r.status != http.StatusOK {
		t.Fatalf("сессия заголовком для серверного рендера: %+v", r)
	}

	r = e.session(t, http.MethodPost, "/api/v1/auth/call", `{"phone":"12"}`, "")
	if r.status != http.StatusBadRequest || errorCode(r) != "buyer.invalid_phone" {
		t.Fatalf("неверный номер: %+v", r)
	}
	out := e.session(t, http.MethodPost, "/api/v1/auth/logout", "", token)
	if out.status != http.StatusNoContent || !strings.Contains(out.header.Get("Set-Cookie"), "Max-Age=0") {
		t.Fatalf("выход стирает куку: %+v", out)
	}
	if r := e.session(t, http.MethodGet, "/api/v1/me", "", token); r.status != http.StatusOK {
		t.Fatalf("скопированный JWT после выхода действует до exp: %+v", r)
	}
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t)

	for range 10 {
		e.session(t, http.MethodPost, "/api/v1/auth/call", `{"phone":"79251234567"}`, "")
	}
	r := e.session(t, http.MethodPost, "/api/v1/auth/call", `{"phone":"79251234567"}`, "")
	if r.status != http.StatusTooManyRequests || errorCode(r) != "buyer.too_many_attempts" {
		t.Fatalf("лимит попыток — 429: %+v", r)
	}
}

// Лимит входа на адрес не обходится подделкой X-Forwarded-For: без настройки заголовок не
// читается, за двумя прокси учитывается только звено, которое записал дальний из них.
func TestLoginIPLimitIgnoresForgedForwardedFor(t *testing.T) {
	for _, tc := range []struct {
		name    string
		trusted int
		chain   string
	}{
		{name: "без настройки", chain: "203.0.113.7"},
		{name: "два доверенных прокси", trusted: 2, chain: "203.0.113.7, 10.0.0.2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, func(deps *transport.Deps) { deps.Buyer.TrustedProxies = tc.trusted })
			start := func(phone, forwarded string) response {
				body := `{"phone":"` + phone + `"}`
				return e.session(t, http.MethodPost, "/api/v1/auth/call", body, "", "X-Forwarded-For", forwarded)
			}

			for i := range 10 {
				phone := fmt.Sprintf("7925123450%d", i)
				if r := start(phone, fmt.Sprintf("198.51.100.%d, %s", i, tc.chain)); r.status != http.StatusCreated {
					t.Fatalf("попытка %d в пределах лимита: %+v", i, r)
				}
			}
			r := start("79251234599", "198.51.100.99, "+tc.chain)
			if r.status != http.StatusTooManyRequests || errorCode(r) != "buyer.too_many_attempts" {
				t.Fatalf("новый левый адрес не даёт новых попыток: %+v", r)
			}
			if tc.trusted == 0 {
				return
			}
			if r := start("79251234598", "198.51.100.99, 203.0.113.8, 10.0.0.2"); r.status != http.StatusCreated {
				t.Fatalf("у другого клиента за теми же прокси свой счётчик: %+v", r)
			}
		})
	}
}

func (e *env) seedCartDelivery() {
	e.store.SeedReadyOffer(ids.OfferID{Tenant: "t1", Product: "p1"}, money.FromKopecks(199000))
	ctx := context.Background()

	e.store.SeedTenant(participant.TenantState{TenantID: "t1", Status: participant.TenantActive})
	e.store.SeedParticipant(participant.State{
		TenantID: "t1",
		Slug:     "s1",
		Name:     "Магазин",
		Stage:    participant.StageConnected,
		Enabled:  true,
		Delivery: w3BuyerDelivery,

		Version:   1,
		CreatedAt: t0,
		UpdatedAt: t0,
	})
	offer := ports.OfferDocument{
		ID:        "t1~p1",
		TenantID:  "t1",
		ProductID: "p1",
		Name:      "Чайник",

		Available:         3,
		Visible:           true,
		Listed:            true,
		CheckoutAvailable: true,
		Version:           1,
		Price:             money.FromKopecks(199000).Kopecks(),
		BasePrice:         money.FromKopecks(199000).Kopecks(),
	}
	_ = e.index.Put(ctx, []ports.OfferDocument{offer})

	point, _ := delivery.NewPickupPoint(
		"cdek",
		"MSK1",
		"Пункт",
		"ул. Примерная, 1",
		"Город",
		delivery.Location{Lat: 55.7, Lon: 37.6},
		"Пн-Пт",
	)
	point.RegionCode = "RU-MOW"
	e.pickups.Points = []delivery.PickupPoint{point}
	e.platform.SetPickupPoints("t1", ports.PickupPoints{Available: true, Items: []delivery.PickupPoint{point}})
	e.platform.SetItem(
		"t1",
		ports.ItemCheck{ProductID: "p1", Exists: true, Price: money.FromKopecks(199000), Available: 3},
	)
	e.platform.SetQuote("t1", delivery.Offered{Available: true, Cost: money.FromKopecks(30000), MinDays: 2, MaxDays: 4})

}

func TestCartDeliveryCheckout(t *testing.T) {
	e := newEnv(t)
	token := e.login(t)
	e.seedCartDelivery()

	if r := e.session(t, http.MethodGet, "/api/v1/cart", "", ""); r.status != http.StatusUnauthorized {
		t.Fatalf("корзина только с сессией: %+v", r)
	}
	added := e.session(t, http.MethodPost, "/api/v1/cart/lines", `{"offerId":"t1~p1","quantity":2}`, token)
	if added.status != http.StatusOK || added.body["total"] != float64(3980) {
		t.Fatalf("добавление: %+v", added)
	}
	r := e.session(t, http.MethodPost, "/api/v1/cart/lines", `{"offerId":"t1~p1","quantity":5}`, token)
	if r.status != http.StatusConflict || errorCode(r) != "cart.not_enough_stock" {
		t.Fatalf("сверх остатка: %+v", r)
	}

	r = e.session(t, http.MethodPut, "/api/v1/cart/lines/t1~p1", `{"quantity":1}`, token)
	if r.status != http.StatusOK || r.body["total"] != float64(1990) {
		t.Fatalf("количество: %+v", r)
	}
	if r := e.session(t, http.MethodPost, "/api/v1/cart/verify", "", token); r.status != http.StatusOK {
		t.Fatalf("перепроверка: %+v", r)
	}
	carriers := e.session(t, http.MethodGet, "/api/v1/delivery/carriers", "", "")
	if items, _ := carriers.body["items"].([]any); carriers.status != http.StatusOK || len(items) != 2 {
		t.Fatalf("перевозчики: %+v", carriers)
	}
	points := e.session(
		t,
		http.MethodGet,
		"/api/v1/delivery/pickup-points?carrier=cdek&city=Город",
		"",
		"",
	)
	if items, _ := points.body["items"].([]any); points.status != http.StatusOK || len(items) != 1 {
		t.Fatalf("пункты города: %+v", points)
	}

	r = e.session(t, http.MethodGet, "/api/v1/delivery/pickup-points?carrier=cdek&bbox=1,2,3", "", "")
	if r.status != http.StatusBadRequest || errorCode(r) != "http.invalid_query" {
		t.Fatalf("неверная область: %+v", r)
	}

	r = e.session(t, http.MethodGet, "/api/v1/delivery/pickup-points?carrier=ozon&city=Город", "", "")
	if r.status != http.StatusBadRequest || errorCode(r) != "delivery.invalid_carrier" {
		t.Fatalf("неподдерживаемый перевозчик: %+v", r)
	}

	r = e.session(t, http.MethodPost, "/api/v1/checkout", "", token)
	if r.status != http.StatusBadRequest || errorCode(r) != "checkout.invalid_idempotency_key" {
		t.Fatalf("без ключа идемпотентности: %+v", r)
	}
	created := e.session(t, http.MethodPost, "/api/v1/checkout", "", token, "Idempotency-Key", "checkout-key-0001")
	if created.status != http.StatusCreated || created.body["status"] != "draft" ||
		created.body["goodsTotal"] != float64(1990) {
		t.Fatalf("покупка: %+v", created)
	}
	id := created.body["id"].(string)
	again := e.session(t, http.MethodPost, "/api/v1/checkout", "", token, "Idempotency-Key", "checkout-key-0001")
	if again.body["id"] != id || created.body["number"] != "1" || again.body["number"] != "1" {
		t.Fatalf("тот же ключ — та же покупка с тем же номером: %+v", again)
	}
	quoted := e.session(
		t,
		http.MethodPost,
		"/api/v1/checkout/"+id+"/delivery/quotes",
		`{"carrier":"cdek","pickupPointCode":"MSK1","city":"Город"}`,
		token,
	)
	groups, _ := quoted.body["groups"].([]any)
	if quoted.status != http.StatusOK || len(groups) != 1 || quoted.body["deliveryTotal"] != float64(0) {
		t.Fatalf("расчёт доставки: %+v", quoted)
	}
	confirmed := e.session(t, http.MethodPost, "/api/v1/checkout/"+id+"/confirm", "", token)
	if confirmed.status != http.StatusOK || confirmed.body["status"] != "confirmed" ||
		confirmed.body["total"] != float64(1990) ||
		confirmed.body["confirmedAt"] == nil {
		t.Fatalf("подтверждение: %+v", confirmed)
	}

	returned := e.session(
		t,
		http.MethodGet,
		"/api/v1/checkout/"+id+"/return",
		"",
		token,
		"X-Marketplace-Money-Unit",
		"",
	)
	if returned.status != http.StatusOK || returned.body["status"] != "checking_payment" ||
		returned.header.Get("X-Marketplace-Money-Unit") != "RUB" {
		t.Fatalf("возврат браузера без денежного заголовка: %+v", returned)
	}

	r = e.session(t, http.MethodGet, "/api/v1/checkout/"+id, "", token)
	if r.status != http.StatusOK || r.body["status"] != "confirmed" {
		t.Fatalf("покупка после подтверждения: %+v", r)
	}
	if r := e.session(t, http.MethodGet, "/api/v1/checkout/not-a-uuid", "", token); r.status != http.StatusNotFound {
		t.Fatalf("чужой формат идентификатора: %+v", r)
	}

}

// Корзина читает предложение из проекции каталога в PostgreSQL: недоступный поиск её не останавливает.
func TestCartAddWorksWhileSearchIsDown(t *testing.T) {
	e := newEnv(t)
	token := e.login(t)
	e.seedCartDelivery()
	searchDown := errs.New(errs.Unavailable, "search.unavailable", "поиск недоступен")
	e.index.BeforeGet = func(context.Context, string) error { return searchDown }

	added := e.session(t, http.MethodPost, "/api/v1/cart/lines", `{"offerId":"t1~p1","quantity":2}`, token)
	if added.status != http.StatusOK || added.body["total"] != float64(3980) {
		t.Fatalf("добавление без поиска: %+v", added)
	}
	changed := e.session(t, http.MethodPut, "/api/v1/cart/lines/t1~p1", `{"quantity":1}`, token)
	if changed.status != http.StatusOK || changed.body["total"] != float64(1990) {
		t.Fatalf("изменение количества без поиска: %+v", changed)
	}
}
