package catalog

import (
	"context"
	"strconv"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

const itemProjectionBatch = 100

// ItemProjection публикует ревизии из фоновой очереди.
type ItemProjection struct {
	store ports.ItemProjectionStore
	index ports.ItemIndex
}

// NewItemProjection соединяет источник документов с их публикацией.
func NewItemProjection(store ports.ItemProjectionStore, index ports.ItemIndex) *ItemProjection {
	return &ItemProjection{store: store, index: index}
}

// Publish фиксирует только успешно доставленные ревизии. Новое изменение останется в очереди.
func (p *ItemProjection) Publish(ctx context.Context) (int, error) {
	if err := p.store.RefreshItemPermissions(ctx, itemProjectionBatch); err != nil {
		return 0, err
	}
	docs, err := p.store.PendingItems(ctx, itemProjectionBatch)
	if err != nil || len(docs) == 0 {
		return 0, err
	}
	if err := p.index.PutItemDocuments(ctx, "", docs); err != nil {
		return 0, err
	}
	return len(docs), p.store.ConfirmItems(ctx, docs)
}

// RebuildItems наполняет строящееся поколение в порядке номеров.
func (p *ItemProjection) RebuildItems(ctx context.Context, generation string) error {
	var after int64
	for {
		docs, err := p.store.ItemPage(ctx, after, 100)
		if err != nil || len(docs) == 0 {
			return err
		}
		if err := p.index.PutItemDocuments(ctx, generation, docs); err != nil {
			return err
		}
		after, err = strconv.ParseInt(docs[len(docs)-1].ItemID, 10, 64)
		if err != nil {
			return err
		}
	}
}
