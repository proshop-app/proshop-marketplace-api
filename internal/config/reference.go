package config

import (
	"fmt"
	"time"
)

// Reference — доступ потребителей к чтению реестра справочных сущностей.
type Reference struct {
	CandidatesInterval time.Duration
	// ReadToken открывает только снимок, resolve и чтение записей: бэкенды
	// поиска и сервера не получают прав оператора площадки. Пусто — читает только оператор.
	ReadToken string
}

func (r *reader) optionalInterval(name string, fallback time.Duration) time.Duration {
	raw, ok := r.lookup(name)
	if !ok {
		return fallback
	}
	value, err := time.ParseDuration(raw)
	if err != nil || value < 0 {
		r.fail(name, "ожидается неотрицательная длительность")
		return fallback
	}
	return value
}

func (r *reader) reference() Reference {
	return Reference{
		ReadToken:          r.str("REFERENCE_READ_TOKEN", ""),
		CandidatesInterval: r.optionalInterval("REFERENCE_CANDIDATES_INTERVAL", time.Hour),
	}
}

// validateReference: токен читателя не совпадает с секретами, дающими больше прав.
func (r *reader) validateReference(cfg Config) {
	token := cfg.Reference.ReadToken
	if token == "" {
		return
	}
	if len(token) < minOperatorTokenLength {
		r.fail("REFERENCE_READ_TOKEN", fmt.Sprintf("не короче %d символов", minOperatorTokenLength))
	}
	if token == cfg.Operator.Token || token == cfg.Platform.Token || token == cfg.Identity.Secret ||
		token == cfg.Identity.OperatorSecret || token == cfg.Search.Token || token == cfg.Search.CandidatesToken {
		reason := "отличается от операторского, служебных токенов магазина и поиска и секретов identity-hub"
		r.fail("REFERENCE_READ_TOKEN", reason)
	}
}
