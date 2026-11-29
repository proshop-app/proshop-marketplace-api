package catalog

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/pkg/errs"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Ошибки изменения записи или связи оператора.
var (
	// ErrItemInvalid обозначает недопустимое значение изменения каталога.
	ErrItemInvalid = errs.New(errs.Invalid, "catalog_item.invalid", "Некорректный запрос")
	ErrItemMissing = errs.New(errs.NotFound, "catalog_item.not_found", "Запись не найдена")
	ErrItemStale   = errs.New(errs.Conflict, "catalog_item.stale_version", "Запись уже изменилась")
	ErrItemBusy    = errs.New(errs.Conflict, "catalog_item.merge_busy", "Запись участвует в объединении")
	ErrItemTaken   = errs.New(errs.Conflict, "catalog_item.identity_taken", "Ключ занят")
	ErrItemMerge   = errs.New(errs.Conflict, "catalog_item.merge_incompatible", "Объединение невозможно")
)

// ItemRecord содержит текущее содержимое записи и состояние объединения.
type ItemRecord struct {
	ItemContent
	ID       int64
	Version  int64
	Root     string
	BrandKey string
	State    string
	Target   *int64
	Created  time.Time
	Updated  time.Time
	Sellers  int
	Pending  bool
	Moved    int
}

// LinkedOffer описывает магазинную карточку в записи оператора.
type LinkedOffer struct {
	Key     ids.OfferID
	Name    string
	Shop    string
	Source  string
	Visible bool
	Version int64
}

// ItemConflict фиксирует причину отклонения выбранного магазином номера.
type ItemConflict struct {
	ID        int64
	Key       ids.OfferID
	Revision  int64
	Requested int64
	Reason    string
	Version   int64
	Evidence  ItemContent
	Created   time.Time
	Updated   time.Time
	Resolved  *time.Time
	Operator  *string
	Action    string
	Target    *string
}
