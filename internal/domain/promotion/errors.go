package promotion

import (
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// Значения контракта продвижения не зависят от конкретного магазина.
var (
	ErrCardNotReady           = errs.New(errs.Conflict, "promotion.card_not_ready", "карточка магазина не готова")
	ErrRateLimited            = errs.New(errs.TooManyRequests, "promotion.rate_limited", "лимит маячков исчерпан")
	ErrUnauthorized           = errs.New(errs.Unauthorized, "promotion.unauthorized", "нужен служебный токен")
	ErrInvalid                = errs.New(errs.Invalid, "promotion.invalid", "некорректное размещение")
	ErrNotFound               = errs.New(errs.NotFound, "promotion.not_found", "размещение не найдено")
	ErrConflict               = errs.New(errs.Conflict, "promotion.conflict", "размещение изменено")
	ErrKindUnsupported        = errs.New(errs.Invalid, "promotion.kind_unsupported", "вид продвижения не поддерживается")
	ErrActionUnsupported      = errs.New(errs.Invalid, "promotion.action_unsupported", "действие не поддерживается")
	ErrMarkingRequired        = errs.New(errs.Invalid, "promotion.marking_required", "нужны реквизиты рекламодателя")
	ErrERIDRequired           = errs.New(errs.Invalid, "promotion.erid_required", "нужен erid")
	ErrOfferWithoutCategory   = errs.New(errs.Invalid, "promotion.offer_without_category", "нет категории площадки")
	ErrCreativeSize           = errs.New(errs.Invalid, "promotion.creative_size", "баннер не подходит по размеру")
	ErrNoCapacity             = errs.New(errs.Conflict, "promotion.no_capacity", "нет свободных слотов")
	ErrBannerCategoryRequired = errs.New(
		errs.Invalid,
		"promotion.banner_category_required",
		"Выберите категорию, в которой показывать баннер",
	)
	ErrShopCategoryUnknown = errs.New(
		errs.Conflict,
		"promotion.shop_category_unknown",
		"В этой категории у магазина нет товаров на площадке",
	)
	ErrPeriodStarted = errs.New(
		errs.Conflict,
		"promotion.period_started",
		"период показа уже начался: отклоните заявку, чтобы магазин выбрал новые недели",
	)
	ErrPaymentNotHeld = errs.New(
		errs.Conflict,
		"promotion.payment_not_held",
		"деньги за заявку ещё не заморожены на лицевом счёте",
	)
	ErrPaymentUnsettled = errs.New(
		errs.Conflict,
		"promotion.payment_unsettled",
		"деньги прошлой заявки ещё возвращаются на счёт, повторите через минуту",
	)
	ErrInsufficientFunds = errs.New(
		errs.Conflict,
		"promotion.insufficient_funds",
		"На лицевом счёте не хватает денег",
	)
	ErrAccountMissing = errs.New(
		errs.Conflict,
		"promotion.account_missing",
		"У магазина нет лицевого счёта в консоли",
	)
	ErrPaymentDisabled = errs.New(
		errs.Unavailable,
		"promotion.payment_disabled",
		"оплата рекламы не подключена",
	)
	ErrStoreNotShown = errs.New(
		errs.Conflict,
		"promotion.store_not_shown",
		"Магазин ещё не показывается на площадке: рекламировать можно подключённый магазин с опубликованными товарами",
	)
	ErrAlreadyPromoted = errs.New(
		errs.Conflict,
		"promotion.already_promoted",
		"Товар уже продвигается на этом месте в выбранные недели",
	)
)

// FundsError называет сумму, которой не хватило на счёте.
type FundsError struct{ Missing money.Money }

// CapacityError возвращает занятые недели вместе со стабильным ключом конфликта.
type CapacityError struct{ Weeks []string }

// Error сохраняет контракт продвижения между слоями.
func (e *FundsError) Error() string { return ErrInsufficientFunds.Error() }

// Unwrap сохраняет контракт продвижения между слоями.
func (e *FundsError) Unwrap() error { return ErrInsufficientFunds }

// Error сохраняет контракт продвижения между слоями.
func (e *CapacityError) Error() string { return ErrNoCapacity.Error() }

// Unwrap сохраняет контракт продвижения между слоями.
func (e *CapacityError) Unwrap() error { return ErrNoCapacity }
