package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

const (
	signalsColumns = `
		o.tenant_id, o.product_id, o.available, o.stock_at, o.price, o.price_at, o.version, o.updated_at,
		o.sales_count, o.stock_revision`

	selectSignals = `
		SELECT ` + signalsColumns + `
		FROM offers o
		WHERE o.tenant_id = $1 AND o.product_id = $2`

	insertSignals = `
		INSERT INTO offers (tenant_id, product_id, available, stock_at, price, price_at, version, updated_at,
			sales_count, stock_revision)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`

	updateSignals = `
		UPDATE offers
		SET available = $3,
			stock_at = $4,
			price = $5,
			price_at = $6,
			version = $7,
			updated_at = $8,
			sales_count = $9,
			stock_revision = $10
		WHERE tenant_id = $1 AND product_id = $2 AND version = $11`
)

// Signals — проекция остатков и цен в PostgreSQL.
type Signals struct {
	connection *core.Connection
}

// signalsRow — строка сигналов; в модели чтения предложений её может не быть вовсе.
type signalsRow struct {
	tenantID, productID *string
	available           *int
	stockAt             *time.Time
	price               *int64
	priceAt             *time.Time
	salesCount          *int64
	stockRevision       *int64
	version             *int64
	updatedAt           *time.Time
}

// Get — сигналы товара.
func (r *Signals) Get(ctx context.Context, tenantID ids.TenantID, productID ids.ProductID) (*catalog.Signals, error) {
	var row signalsRow

	err := r.connection.ScanNative(ctx, selectSignals, []any{string(tenantID), string(productID)}, row.targets()...)
	if core.NotFound(err) {
		return nil, catalog.ErrSignalsNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("сигналы %s/%s: %w", tenantID, productID, err)
	}

	return row.signals(), nil
}

// Save заводит сигналы или обновляет их условно по версии.
func (r *Signals) Save(ctx context.Context, signals *catalog.Signals) error {
	s := signals.State()

	var available, stockAt, price, priceAt any

	if s.HasStock {
		available = s.Available
		stockAt = core.NullTime(s.StockAt)
	}

	if s.HasPrice {
		price = s.Price.Kopecks()
		priceAt = core.NullTime(s.PriceAt)
	}

	args := []any{
		string(s.TenantID),
		string(s.ProductID),
		available,
		stockAt,
		price,
		priceAt,
		s.Version,
		s.UpdatedAt,
		s.SalesCount,
		s.StockRevision,
	}

	if err := r.writeSignals(ctx, signals.OriginVersion(), args); err != nil {
		if errors.Is(err, catalog.ErrConflict) {
			return err
		}
		return fmt.Errorf("сигналы %s/%v: %w", s.TenantID, s.ProductID, err)
	}
	signals.MarkSaved()
	return nil
}

func (r *Signals) writeSignals(ctx context.Context, version int64, args []any) error {
	if version == 0 {
		_, err := r.connection.ExecNative(ctx, insertSignals, args...)
		if core.IsUnique(err, "offers_pkey") {
			return catalog.ErrConflict
		}
		return err
	}

	affected, err := r.connection.ExecNative(ctx, updateSignals, append(args, version)...)
	if err == nil && affected == 0 {
		return catalog.ErrConflict
	}
	return err
}

func (r *signalsRow) targets() []any {
	return r.targetsWithTimes(&r.stockAt, &r.priceAt, &r.updatedAt)
}

func (r *signalsRow) targetsWithTimes(stock, price, updated any) []any {
	return []any{
		&r.tenantID,
		&r.productID,
		&r.available,
		stock,
		&r.price,
		price,
		&r.version,
		updated,
		&r.salesCount,
		&r.stockRevision,
	}
}

func (r *signalsRow) signals() *catalog.Signals {
	if r.tenantID == nil {
		return nil
	}

	state := catalog.SignalsState{
		TenantID:      ids.TenantID(*r.tenantID),
		ProductID:     ids.ProductID(*r.productID),
		Version:       *r.version,
		SalesCount:    r.salesCount,
		StockRevision: *r.stockRevision,
		UpdatedAt:     *r.updatedAt,
	}

	if r.available != nil {
		state.HasStock = true
		state.Available = *r.available
		state.StockAt = *r.stockAt
	}

	if r.price != nil {
		state.HasPrice = true
		state.Price = money.FromKopecks(*r.price)
		state.PriceAt = *r.priceAt
	}

	return catalog.RestoreSignals(state)
}
