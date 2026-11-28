package config

import (
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Redis — сессии покупателей и лимиты частоты.
type Redis struct {
	URL string
}

// Режимы шлюза проверки звонком.
const (
	SmsRuLive    = "live"
	SmsRuSandbox = "sandbox"
)

// SmsRu — шлюз проверки звонком. Песочница сама подтверждает любой номер и
// включается только явно: на бою это вход в чужой аккаунт.
type SmsRu struct {
	Mode                string
	APIID               string
	BaseURL             string
	CallbackURL         string
	SandboxConfirmAfter time.Duration
}

// Limit — не больше Count попыток за Window.
type Limit struct {
	Count  int
	Window time.Duration
}

// Login — сроки и лимиты входа покупателя.
type Login struct {
	ChallengeTTL  time.Duration
	CheckInterval time.Duration
	SessionTTL    time.Duration
	PhoneLimit    Limit
	IPLimit       Limit
}

// Cart — корзины.
type Cart struct {
	TTL time.Duration
}

// Checkout — расчёты доставки.
type Checkout struct {
	PaymentStub    bool
	ReturnBaseURL  string
	OrdersInterval time.Duration
	QuoteTTL       time.Duration
	QuoteTimeout   time.Duration
}

// Delivery — кэш и предел обращений к магазинам.
type Delivery struct {
	CacheTTL time.Duration
	Attempts int
}

func (r *reader) smsRu() SmsRu {
	return SmsRu{
		Mode:                r.oneOf("SMSRU_MODE", SmsRuLive, SmsRuLive, SmsRuSandbox),
		APIID:               r.str("SMSRU_API_ID", ""),
		BaseURL:             r.str("SMSRU_BASE_URL", "https://sms.ru"),
		CallbackURL:         r.str("SMSRU_CALLBACK_URL", ""),
		SandboxConfirmAfter: r.duration("SMSRU_SANDBOX_CONFIRM_AFTER", 10*time.Second),
	}
}

func (r *reader) login() Login {
	return Login{
		ChallengeTTL:  r.duration("LOGIN_CHALLENGE_TTL", 5*time.Minute),
		CheckInterval: r.duration("LOGIN_CHECK_INTERVAL", 2*time.Second),
		SessionTTL:    r.duration("SESSION_TTL", 30*24*time.Hour),
		PhoneLimit:    r.limit("LOGIN_PHONE_LIMIT", Limit{Count: 3, Window: 10 * time.Minute}),
		IPLimit:       r.limit("LOGIN_IP_LIMIT", Limit{Count: 20, Window: time.Hour}),
	}
}

func (r *reader) checkout() Checkout {
	return Checkout{
		PaymentStub:    r.boolean("PAYMENT_STUB", false),
		ReturnBaseURL:  r.httpURL("MARKETPLACE_PUBLIC_URL"),
		OrdersInterval: r.duration("ORDERS_SYNC_INTERVAL", 30*time.Second),
		QuoteTTL:       r.duration("QUOTE_TTL", 30*time.Minute),
		QuoteTimeout:   r.duration("QUOTE_TIMEOUT", 5*time.Second),
	}
}

func (r *reader) delivery() Delivery {
	return Delivery{
		CacheTTL: r.duration("PICKUP_CACHE_TTL", time.Hour),
		Attempts: r.positive("PICKUP_MAX_ATTEMPTS", 3),
	}
}

func (r *reader) redisURL() string {
	raw := r.required("REDIS_URL")
	if raw != "" {
		parsed, err := url.Parse(raw)
		if err != nil || (parsed.Scheme != "redis" && parsed.Scheme != "rediss") {
			r.fail("REDIS_URL", "ожидается адрес redis://…")
		}
	}

	return raw
}

// limit — лимит вида «3/10m»: столько попыток за такое окно.
func (r *reader) limit(name string, fallback Limit) Limit {
	raw, ok := r.lookup(name)
	if !ok {
		return fallback
	}

	count, window, found := strings.Cut(raw, "/")
	value, err := strconv.Atoi(count)
	duration, durationErr := time.ParseDuration(window)

	if !found || err != nil || durationErr != nil || value <= 0 || duration <= 0 {
		r.fail(name, "ожидается «попыток/окно», например 3/10m")

		return fallback
	}

	return Limit{Count: value, Window: duration}
}
