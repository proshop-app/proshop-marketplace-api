package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type reader struct {
	env      func(string) (string, bool)
	problems []string
}

func (r *reader) fail(name, reason string) {
	r.problems = append(r.problems, name+": "+reason)
}

func (r *reader) err() error {
	if len(r.problems) == 0 {
		return nil
	}

	return errors.New("некорректное окружение:\n  " + strings.Join(r.problems, "\n  "))
}

func (r *reader) lookup(name string) (string, bool) {
	value, ok := r.env(name)
	value = strings.TrimSpace(value)

	return value, ok && value != ""
}

func (r *reader) str(name, fallback string) string {
	if value, ok := r.lookup(name); ok {
		return value
	}

	return fallback
}

func (r *reader) required(name string) string {
	value, ok := r.lookup(name)
	if !ok {
		r.fail(name, "обязательна")
	}

	return value
}

func (r *reader) list(name string) []string {
	raw := r.required(name)
	if raw == "" {
		return nil
	}

	var items []string
	for _, item := range strings.Split(raw, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		r.fail(name, "пустой список")
	}

	return items
}

func (r *reader) integer(name string, fallback int) (int, bool) {
	raw, ok := r.lookup(name)
	if !ok {
		return fallback, true
	}

	value, err := strconv.Atoi(raw)
	if err != nil {
		r.fail(name, "ожидается целое число")

		return fallback, false
	}

	return value, true
}

func (r *reader) positive(name string, fallback int) int {
	value, ok := r.integer(name, fallback)
	if ok && value <= 0 {
		r.fail(name, "ожидается число больше нуля")
	}

	return value
}

// connections — размер пула: от 1 до maxConnections; без переменной — fallback.
func (r *reader) connections(name string, fallback int32) int32 {
	raw, ok := r.lookup(name)
	if !ok {
		return fallback
	}

	value, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || value < 1 || value > maxConnections {
		r.fail(name, fmt.Sprintf("ожидается число от 1 до %d", maxConnections))

		return fallback
	}

	return int32(value)
}

func (r *reader) nonNegative(name string, fallback int) int {
	value, ok := r.integer(name, fallback)
	if ok && value < 0 {
		r.fail(name, "ожидается неотрицательное число")
	}

	return value
}

func (r *reader) duration(name string, fallback time.Duration) time.Duration {
	raw, ok := r.lookup(name)
	if !ok {
		return fallback
	}

	value, err := time.ParseDuration(raw)
	if err != nil || value <= 0 {
		r.fail(name, "ожидается положительная длительность (например, 30s, 5m, 24h)")

		return fallback
	}

	return value
}

func (r *reader) boolean(name string, fallback bool) bool {
	raw, ok := r.lookup(name)
	if !ok {
		return fallback
	}

	value, err := strconv.ParseBool(raw)
	if err != nil {
		r.fail(name, "ожидается true или false")

		return fallback
	}

	return value
}

func (r *reader) oneOf(name, fallback string, allowed ...string) string {
	value := r.str(name, fallback)
	for _, candidate := range allowed {
		if value == candidate {
			return value
		}
	}

	r.fail(name, "допустимо: "+strings.Join(allowed, ", "))

	return fallback
}
