package httpkit

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

func TestRublesExactJSONAndBoundary(t *testing.T) {
	for _, tc := range []struct {
		kopecks int64
		json    string
	}{
		{0, "0.00"},
		{1, "0.01"},
		{10, "0.10"},
		{12345, "123.45"},
		{-12345, "-123.45"},
		{MaxPublicKopecks, "9999999999999.99"},
		{-MaxPublicKopecks, "-9999999999999.99"},
	} {
		raw, err := json.Marshal(Rubles(tc.kopecks))
		if err != nil || string(raw) != tc.json {
			t.Fatalf("%d: %s, %v", tc.kopecks, raw, err)
		}
		var restored Rubles
		if err := json.Unmarshal(raw, &restored); err != nil || restored != Rubles(tc.kopecks) {
			t.Fatalf("%s: %d, %v", raw, restored, err)
		}
	}
	for _, raw := range []string{
		`"123.45"`,
		"null",
		"1.001",
		"1e2",
		"+1",
		"01",
		"NaN",
		"true",
		"[]",
		"{}",
		"10000000000000",
		"-10000000000000",
		"9223372036854775807",
		"0.000",
	} {
		var value Rubles
		if err := json.Unmarshal([]byte(raw), &value); err == nil {
			t.Fatalf("принята некорректная публичная сумма %s", raw)
		}
	}
	if _, err := json.Marshal(Rubles(MaxPublicKopecks + 1)); err == nil {
		t.Fatal("сумма выше публичного диапазона сериализована")
	}
	// JSON домена, БД, провайдеров и индекса не меняет единицу и диапазон.
	raw, err := json.Marshal(money.FromKopecks(math.MaxInt64))
	if err != nil || string(raw) != "9223372036854775807" {
		t.Fatalf("изменился внутренний контракт: %s, %v", raw, err)
	}
}

func TestMoneyEncodingFailureNeverSendsPartialSuccess(t *testing.T) {
	response := httptest.NewRecorder()
	WriteJSON(response, http.StatusOK, struct {
		Price Rubles `json:"price"`
	}{Price: Rubles(MaxPublicKopecks + 1)})
	if response.Code != http.StatusInternalServerError || !json.Valid(response.Body.Bytes()) ||
		strings.Contains(response.Body.String(), `"price"`) {
		t.Fatalf("частичный ответ: %d %s", response.Code, response.Body.String())
	}
}
