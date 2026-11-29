// Package catalogitem реализует сценарии оператора каталога площадки.
package catalogitem

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Page задаёт фильтры и последнюю позицию операторской страницы.
type Page struct {
	ItemID     int64
	NamePrefix string
	Category   string
	State      string
	After      int64
	AfterOffer ids.OfferID
	Limit      int
}

// Reader читает записи, предложения и противоречия по ключу или страницами.
type Reader interface {
	Items(context.Context, Page) ([]catalog.ItemRecord, error)
	Item(context.Context, int64) (catalog.ItemRecord, error)
	Offers(context.Context, int64, Page) ([]catalog.LinkedOffer, error)
	Conflicts(context.Context, Page) ([]catalog.ItemConflict, error)
	Conflict(context.Context, int64) (catalog.ItemConflict, error)
}

// Writer записывает операторские изменения с проверкой ожидаемой версии.
type Writer interface {
	EditItem(context.Context, catalog.ItemRecord, string, string) error
	MergeItems(context.Context, catalog.ItemRecord, catalog.ItemRecord, string) error
	DetachOffer(context.Context, int64, ids.OfferID, int64) (bool, error)
	ResolveConflict(context.Context, catalog.ItemConflict, *int64, string) error
	MoveMergePage(context.Context, int) (int, error)
}

// OptionalText хранит явную очистку или новое значение текстового поля.
type OptionalText struct {
	Present bool
	Value   *string
}

// Edit содержит поля, переданные оператором для изменения записи.
type Edit struct {
	Name        *string
	Model       OptionalText
	Article     OptionalText
	Description OptionalText
	Images      *[]string
}

// Operator выполняет действия оператора над товарами площадки.
type Operator struct {
	Reader
	write Writer
	audit *slog.Logger
}

// NewOperator подключает чтение каталога и запись проверенных изменений.
func NewOperator(read Reader, write Writer, audit *slog.Logger) *Operator {
	return &Operator{Reader: read, write: write, audit: audit}
}

func (o *Operator) record(ctx context.Context, actor, action string, before, after slog.Attr) {
	o.audit.LogAttrs(
		ctx,
		slog.LevelInfo,
		"оператор изменил каталог площадки",
		slog.String("operatorId", actor),
		slog.String("action", action),
		before,
		after,
	)
}

// Edit меняет переданные поля и проверяет уникальность обновлённого ключа.
func (o *Operator) Edit(ctx context.Context, id, version int64, patch Edit, actor string) (catalog.ItemRecord, error) {
	item, err := o.Item(ctx, id)
	if err != nil {
		return item, err
	}
	if item.Version != version || item.State != "active" {
		return item, catalog.ErrItemStale
	}
	before := item.ItemContent
	if patch.Name != nil {
		item.Name = strings.TrimSpace(*patch.Name)
		if item.Name == "" || utf8.RuneCountInString(item.Name) > 256 {
			return item, catalog.ErrItemInvalid
		}
	}
	for _, field := range []OptionalText{patch.Model, patch.Article} {
		if field.Value != nil && (strings.TrimSpace(*field.Value) == "" || utf8.RuneCountInString(*field.Value) > 120) {
			return item, catalog.ErrItemInvalid
		}
	}
	if patch.Model.Present {
		item.Model = patch.Model.Value
	}
	if patch.Article.Present {
		item.ManufacturerArticle = patch.Article.Value
	}
	if patch.Description.Present {
		item.Description = patch.Description.Value
	}
	if patch.Images != nil {
		for _, image := range *patch.Images {
			if !catalog.ValidItemImage(image) {
				return item, catalog.ErrItemInvalid
			}
		}
		item.Images = *patch.Images
		item.ImageURL = nil
		if len(item.Images) > 0 {
			item.ImageURL = &item.Images[0]
		}
	}
	key := catalog.ItemMatchKey(item.Root, item.BrandKey, item.Model, item.ManufacturerArticle)
	if err := o.write.EditItem(ctx, item, key, actor); err != nil {
		return item, err
	}
	o.record(
		ctx,
		actor,
		"item.edit",
		slog.Group("old", slog.Int64("itemId", id), slog.Any("content", before)),
		slog.Group("new", slog.Int64("itemId", id), slog.Any("content", item.ItemContent)),
	)
	return o.Item(ctx, id)
}

// Merge оставляет указатель и назначает фоновый перенос предложений.
func (o *Operator) Merge(
	ctx context.Context, id, version, target, targetVersion int64, actor string,
) (catalog.ItemRecord, error) {
	from, err := o.Item(ctx, id)
	if err != nil {
		return from, err
	}
	to, err := o.Item(ctx, target)
	if err != nil {
		return from, err
	}
	if from.Target != nil && *from.Target == target && from.Version == version+1 {
		return from, nil
	}
	if from.Version != version || to.Version != targetVersion {
		return from, catalog.ErrItemStale
	}
	if id == target || from.State != "active" || to.State != "active" || from.CategoryID != to.CategoryID {
		return from, catalog.ErrItemMerge
	}
	if err := o.write.MergeItems(ctx, from, to, actor); err != nil {
		return from, err
	}
	o.record(ctx, actor, "item.merge", slog.Int64("old", id), slog.Int64("new", target))
	return o.Item(ctx, id)
}

// Detach блокирует повторную автоматическую привязку предложения.
func (o *Operator) Detach(ctx context.Context, id int64, key ids.OfferID, version int64, actor string) error {
	changed, err := o.write.DetachOffer(ctx, id, key, version)
	if err == nil && changed {
		o.record(
			ctx,
			actor,
			"offer.detach",
			slog.Group(
				"old",
				slog.String(
					"offerId",
					key.String(),
				),
				slog.Int64(
					"itemId",
					id,
				),
			),
			slog.Group("new", slog.Bool("blocked", true)),
		)
	}
	return err
}

// Resolve сохраняет выбор оператора для открытого противоречия.
func (o *Operator) Resolve(
	ctx context.Context, id, version int64, target *int64, actor string,
) (catalog.ItemConflict, error) {
	issue, err := o.Conflict(ctx, id)
	if err != nil {
		return issue, err
	}
	if issue.Resolved != nil && issue.Version == version+1 {
		sameTarget := target != nil && issue.Target != nil && *issue.Target == strconv.FormatInt(*target, 10)
		if target == nil && issue.Action == "detach" || sameTarget {
			return issue, nil
		}
	}
	if issue.Version != version || issue.Resolved != nil {
		return issue, catalog.ErrItemStale
	}
	if target != nil {
		item, err := o.Item(ctx, *target)
		if err != nil {
			return issue, err
		}
		if item.State != "active" {
			return issue, catalog.ErrItemStale
		}
	}
	if err := o.write.ResolveConflict(ctx, issue, target, actor); err != nil {
		return issue, err
	}
	o.record(
		ctx,
		actor,
		"conflict.resolve",
		slog.Group(
			"old",
			slog.Int64(
				"conflictId",
				id,
			),
			slog.Int64(
				"requested",
				issue.Requested,
			),
		),
		slog.Group("new", slog.Any("itemId", target), slog.Bool("blocked", target == nil)),
	)
	return o.Conflict(ctx, id)
}

// MoveOffers переносит очередную пачку незавершённого объединения.
func (o *Operator) MoveOffers(ctx context.Context) (int, error) {
	return o.write.MoveMergePage(ctx, 200)
}
