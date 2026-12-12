package httpkit

import (
	"net/http"
	"strings"

	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

// MoneyUnitHeader задаёт заголовок версии денежного контракта.
const MoneyUnitHeader = "X-Marketplace-Money-Unit"

// RubleGuard описывает обязательность денежного заголовка по HTTP-методу.
type RubleGuard uint8

// Варианты проверки денежного заголовка.
const (
	RublesRequired RubleGuard = iota + 1
	RublesForGet
	RublesExceptDelete
	RublesExceptGetDelete
)

var errMoneyUnitRequired = errs.New(
	errs.Conflict,
	"api.money_unit_required",
	"обновите приложение: денежный контракт требует X-Marketplace-Money-Unit: RUB",
)

// Required проверяет обязательный доступ или заголовок для запроса.
func (guard RubleGuard) Required(method string) bool {
	switch guard {
	case RublesRequired:
		return true
	case RublesForGet:
		return method == http.MethodGet
	case RublesExceptDelete:
		return method != http.MethodDelete
	case RublesExceptGetDelete:
		return method != http.MethodGet && method != http.MethodDelete
	default:
		return false
	}
}

// MoneyContract публикует единицу денег и проверяет допустимость клиента.
func MoneyContract(path string, guard RubleGuard, next http.HandlerFunc) http.HandlerFunc {
	if !strings.HasPrefix(path, "/api/v1/") || strings.HasPrefix(path, "/api/v1/internal/") {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(MoneyUnitHeader, "RUB")
		if guard.Required(r.Method) {
			w.Header().Add("Vary", MoneyUnitHeader)
			if values := r.Header.Values(MoneyUnitHeader); len(values) != 1 || values[0] != "RUB" {
				w.Header().Set("Cache-Control", "no-store")
				WriteError(w, r, errMoneyUnitRequired)
				return
			}
		}
		next(w, r)
	}
}
