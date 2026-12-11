package returns

import "github.com/proshop-app/proshop-marketplace/pkg/errs"

// Ошибки возвратов с постоянными публичными ключами.
var (
	ErrNotFound    = errs.New(errs.NotFound, "returns.not_found", "Заявка или покупка не найдена")
	ErrNotReceived = errs.New(errs.Conflict, "returns.order_not_received", "Заказ ещё не получен")
	ErrQuantity    = errs.New(
		errs.Conflict,
		"returns.quantity_unavailable",
		"Указанное количество уже недоступно для возврата",
	)
	ErrTransition  = errs.New(errs.Conflict, "returns.transition_conflict", "Состояние заявки изменилось")
	ErrKeyConflict = errs.New(errs.Conflict, "returns.id_conflict", "Ключ уже использован для другой заявки")
	ErrItems       = errs.New(errs.Unprocessable, "returns.invalid_items", "Проверьте позиции и количество товаров")
	ErrPhoto       = errs.New(
		errs.Unprocessable,
		"returns.invalid_photo",
		"Используйте действительное фото JPEG, PNG или WebP",
	)
	ErrPhotoSize   = errs.New(errs.PayloadTooLarge, "returns.photo_too_large", "Размер фото превышает 5 МиБ")
	ErrInput       = errs.New(errs.Invalid, "returns.invalid_input", "Проверьте обязательные поля заявки")
	ErrPage        = errs.New(errs.Invalid, "returns.invalid_page", "Некорректные параметры страницы")
	ErrUnavailable = errs.New(
		errs.Unavailable,
		"returns.unavailable",
		"Магазин недоступен. Повторите запрос позже",
	)
	ErrRouteUnsupported   = errs.New(errs.Unprocessable, "returns.route_unsupported", "Этот пункт сдачи недоступен")
	ErrCarrierUnavailable = errs.New(
		errs.Unprocessable,
		"returns.carrier_unavailable",
		"Перевозчик возврата недоступен",
	)
	ErrLimited = errs.New(errs.TooManyRequests, "returns.rate_limit", "Слишком много запросов. Повторите позже")
)
