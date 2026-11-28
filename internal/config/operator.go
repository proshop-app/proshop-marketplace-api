package config

import (
	"net/mail"
	"net/url"
	"strings"
	"time"
)

// Operator — машинный токен и отдельная учётная запись платформы для панели.
type Operator struct {
	Email        string
	Name         string
	PasswordHash string
	SessionTTL   time.Duration
	Origin       string
	Token        string
}

func (r *reader) validateOperator(cfg Operator) {
	if cfg.Email == "" && cfg.PasswordHash == "" && cfg.Origin == "" {
		return
	}
	address, err := mail.ParseAddress(cfg.Email)
	if err != nil || address.Address != cfg.Email {
		r.fail("OPERATOR_EMAIL", "нужен email учётной записи платформы")
	}
	if cfg.PasswordHash == "" {
		r.fail("OPERATOR_PASSWORD_HASH", "обязателен вместе с OPERATOR_EMAIL")
	}
	origin, err := url.Parse(cfg.Origin)
	if err != nil || origin.Scheme != "https" || origin.Host == "" || origin.User != nil ||
		origin.RawQuery != "" || origin.Fragment != "" || origin.Path != "" || strings.HasSuffix(cfg.Origin, "/") {
		r.fail("OPERATOR_ORIGIN", "нужен HTTPS origin панели без пути, например https://admin.example")
	}
	if cfg.SessionTTL.Hours() > 24 {
		r.fail("OPERATOR_SESSION_TTL", "не больше 24h")
	}
}

func (r *reader) operator() Operator {
	return Operator{
		Token:        r.required("OPERATOR_TOKEN"),
		Email:        r.str("OPERATOR_EMAIL", ""),
		Name:         r.str("OPERATOR_NAME", "Оператор"),
		PasswordHash: r.str("OPERATOR_PASSWORD_HASH", ""),
		SessionTTL:   r.duration("OPERATOR_SESSION_TTL", 8*time.Hour),
		Origin:       r.str("OPERATOR_ORIGIN", ""),
	}
}
