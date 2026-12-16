package httpkit

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

var (
	// ErrForbidden — недоверенный браузерный origin.
	ErrForbidden = errs.New(errs.Forbidden, "http.origin_forbidden", "недопустимый источник запроса")
	// ErrInvalidBody — тело запроса не разбирается.
	ErrInvalidBody = errs.New(errs.Invalid, "http.invalid_body", "тело запроса не разбирается")
	// ErrInvalidQuery — параметры адреса не разбираются.
	ErrInvalidQuery = errs.New(errs.Invalid, "http.invalid_query", "некорректные параметры запроса")
	// ErrUnauthorized — нет служебного токена оператора или он неверен.
	ErrUnauthorized = errs.New(errs.Unauthorized, "http.unauthorized", "нужен служебный токен оператора")
	// ErrRouteNotFound — нет такого адреса.
	ErrRouteNotFound = errs.New(errs.NotFound, "http.not_found", "адрес не найден")
)

// statusByCode — единственная таблица перевода ошибок в коды ответа. Доменная
// ошибка несёт класс, транспорт выбирает ответ только по нему.
var statusByCode = map[errs.Code]int{
	errs.Forbidden:       http.StatusForbidden,
	errs.Invalid:         http.StatusBadRequest,
	errs.Unprocessable:   http.StatusUnprocessableEntity,
	errs.PayloadTooLarge: http.StatusRequestEntityTooLarge,
	errs.NotFound:        http.StatusNotFound,
	errs.Conflict:        http.StatusConflict,
	errs.Unauthorized:    http.StatusUnauthorized,
	errs.TooManyRequests: http.StatusTooManyRequests,
	errs.Unavailable:     http.StatusServiceUnavailable,
	errs.CorruptData:     http.StatusInternalServerError,
	errs.Internal:        http.StatusInternalServerError,
}

// ErrorBody содержит публичную ошибку и допустимые данные конфликта.
type ErrorBody struct {
	Weeks []string `json:"weeks,omitempty"`
	// MissingKopecks — сколько не хватило на лицевом счёте для отправки рекламы.
	MissingKopecks int64       `json:"missingKopecks,omitempty"`
	MissingRubles  Rubles      `json:"missingRubles,omitempty"`
	Case           any         `json:"case,omitempty"`
	Error          ErrorDetail `json:"error"`
	Checkout       any         `json:"checkout,omitempty"`
	Event          any         `json:"event,omitempty"`
}

// ErrorDetail содержит стабильный код и сообщение для клиента.
type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// WriteError отвечает по общей таблице, скрывая внутренние ошибки.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	WriteErrorWith(w, r, err, nil)
}

// WriteErrorWith позволяет контексту добавить данные к уже классифицированной ошибке.
func WriteErrorWith(w http.ResponseWriter, r *http.Request, err error, enrich func(error, *ErrorBody)) {
	if errors.Is(r.Context().Err(), context.DeadlineExceeded) {
		err = ErrRequestTimeout
	}
	code := errs.CodeOf(err)
	status := statusByCode[code]

	detail := PublicError(err)

	if status >= http.StatusInternalServerError {
		LoggerFrom(r.Context()).Error("http: запрос не выполнен", slog.Int("status", status), slog.Any("error", err))
	}

	switch detail.Code {
	case "event.idempotency_key_reused", "moderation.idempotency_key_reused":
		detail.Code = "IDEMPOTENCY_KEY_REUSED"
	case "checkout.delivery_changed":
		detail.Code = "DELIVERY_CHANGED"
	case "reference.entry_changed":
		detail.Code = "REFERENCE_ENTRY_CHANGED"
	case "reference.key_taken":
		detail.Code = "REFERENCE_KEY_TAKEN"
	}
	body := ErrorBody{Error: detail}
	if enrich != nil {
		enrich(err, &body)
	}
	WriteJSON(w, status, body)
}

// PublicError преобразует ошибку приложения в публичный код и сообщение.
func PublicError(err error) ErrorDetail {
	detail := ErrorDetail{Code: string(errs.Internal), Message: "внутренняя ошибка"}
	if typed, ok := errs.As(err); ok && typed.Code() != errs.Internal {
		detail = ErrorDetail{Code: typed.Key(), Message: typed.Message()}
	}

	return detail
}
