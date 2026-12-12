package postgres

import (
	"context"
	"database/sql"
	"errors"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	recordOfferVisibility = `SELECT record_shop_offer_visibility($1, $2, $3)`
	selectOfferVisibility = `
		SELECT offer_revision, NOT (offer_enabled AND offer_active)
		FROM shop_directory_changes WHERE tenant_id = $1`
	selectChangedOfferVisibility = `
		SELECT tenant_id, offer_revision, NOT (offer_enabled AND offer_active)
		FROM shop_directory_changes WHERE tenant_id > $1 AND offer_revision > 0
		ORDER BY tenant_id LIMIT $2`
)

// SetOfferVisibility меняет признак участника или реестра в справочнике.
func (r *StoreCards) SetOfferVisibility(
	ctx context.Context,
	tenant ids.TenantID,
	source ports.ShopVisibilitySource,
	available bool,
) (bool, error) {
	var changed bool
	fromParticipant := source == ports.ShopVisibilityParticipant
	row := core.RawSQL(ctx, r.db, recordOfferVisibility, string(tenant), fromParticipant, available).Row()
	err := row.Scan(&changed)
	return changed, err
}

// OfferVisibility читает текущую дельту предложений магазина.
func (r *StoreCards) OfferVisibility(ctx context.Context, tenant ids.TenantID) (ports.ShopOfferVisibility, error) {
	change := ports.ShopOfferVisibility{TenantID: tenant}
	err := core.RawSQL(ctx, r.db, selectOfferVisibility, string(tenant)).Row().Scan(&change.Revision, &change.Hidden)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return change, err
}

// ChangedOfferVisibility читает страницу ревизий, включая повторно открытые магазины.
func (r *StoreCards) ChangedOfferVisibility(
	ctx context.Context,
	after ids.TenantID,
	limit int,
) ([]ports.ShopOfferVisibility, error) {
	rows, err := core.RawSQL(ctx, r.db, selectChangedOfferVisibility, string(after), limit).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var changes []ports.ShopOfferVisibility
	for rows.Next() {
		var change ports.ShopOfferVisibility
		if err := rows.Scan(&change.TenantID, &change.Revision, &change.Hidden); err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}
	return changes, rows.Err()
}
