package postgres

import (
	"context"
	"encoding/json"

	"gorm.io/gorm"

	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/money"
)

// Значения контракта продвижения не зависят от конкретного магазина.
const (
	promotionGet   = `SELECT state, price, payment_amount FROM promotion_campaigns WHERE id=$1`
	promotionWhere = ` WHERE ($1='' OR status=$1) AND ($2='' OR kind=$2) AND ($3='' OR tenant_id=$3)
 AND ($4='' OR placement_code=$4) AND ($5='' OR date_to>=NULLIF($5,'')::date)
 AND ($6='' OR date_from<=NULLIF($6,'')::date) AND ($7='' OR product_id=$7)`
	promotionList = `SELECT state, price, payment_amount FROM promotion_campaigns` + promotionWhere +
		` ORDER BY created_at DESC, id DESC LIMIT NULLIF($8,0) OFFSET $9`
	promotionSelection = `SELECT state, price, payment_amount FROM promotion_campaigns` + promotionWhere + `
 AND ($8='' OR category_id=$8) AND (NOT $9 OR status IN ('review','approved','active'))
 AND ($10='' OR id>NULLIF($10,'')::uuid) AND ($12='' OR date_to<NULLIF($12,'')::date)
 `
	promotionSelectOffers = ` AND (tenant_id,product_id) IN (SELECT * FROM unnest($13::text[], $14::text[]))`
	promotionSelectPlaces = ` AND placement_code = ANY($13::text[])`
	promotionSelectOrder  = ` ORDER BY created_at DESC, id DESC LIMIT NULLIF($11,0)`
	promotionSelectCursor = ` ORDER BY id LIMIT NULLIF($11,0)`
	promotionTotal        = `SELECT count(*) FROM promotion_campaigns` + promotionWhere
	promotionInsert       = `INSERT INTO promotion_campaigns
 (id,tenant_id,kind,placement_code,position,category_id,date_from,date_to,price,payment_amount,status,version,state,
 created_at,updated_at,product_id)
 VALUES ($1,$2,$3,$4,$5,$6,$7::text::date,$8::text::date,$9,$10,$11,$12,$13,$14,$15,$16) ON CONFLICT DO NOTHING`
	promotionUpdate = `UPDATE promotion_campaigns SET
 tenant_id=$2,
 kind=$3,
 placement_code=$4,
 position=$5,
 category_id=$6,
 date_from=$7::text::date,
 date_to=$8::text::date,
 price=$9,
 payment_amount=$10,
 status=$11,
 version=$12,
 state=$13,
 created_at=$14,
 updated_at=$15,
 product_id=$16
 WHERE id=$1 AND version=$17 AND status=$18`
	promotionOccupancy = `SELECT w.day, count(c.id)
 FROM unnest($1::text[]) AS w(day) LEFT JOIN promotion_campaigns c
 ON c.placement_code=$2 AND c.position=$3 AND ($4='global' OR c.category_id=$5)
 AND ($6 = '' OR c.id <> NULLIF($6,'')::uuid) AND c.status IN ('review','approved','active')
 AND c.date_from<=w.day::date AND c.date_to>=w.day::date
 GROUP BY w.day ORDER BY w.day`
)

// Promotions связывает репозитории продвижения одной транзакцией PostgreSQL.
type Promotions struct {
	db *gorm.DB
}

func scanPromotion(row rowScanner) (*promotion.Campaign, error) {
	var stored storedCampaignState
	var raw []byte
	var price, amount int64
	if err := row.Scan(&raw, &price, &amount); err != nil {
		if core.NotFound(err) {
			return nil, promotion.ErrNotFound
		}
		return nil, err
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, err
	}
	state := domainState(stored)
	state.Price = money.FromKopecks(price)
	state.Payment.Amount = money.FromKopecks(amount)
	return promotion.RestoreCampaign(state), nil
}

// Get читает размещение с проверкой области доступа.
func (r *Promotions) Get(ctx context.Context, id ids.UUID) (*promotion.Campaign, error) {
	return scanPromotion(core.RawSQL(ctx, r.db, promotionGet, id).Row())
}

// List возвращает страницу размещений и полное число совпадений.
func (r *Promotions) List(ctx context.Context, f promotion.Filter) ([]promotion.CampaignState, int, error) {
	args := []any{f.Status, f.Kind, f.TenantID, f.PlacementCode, f.From, f.To, f.ProductID}
	var total int
	if err := core.RawSQL(ctx, r.db, promotionTotal, args...).Row().Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := core.RawSQL(ctx, r.db, promotionList, append(args, f.Limit, f.Offset)...).Rows()
	if err != nil {
		return nil, 0, err
	}
	defer func() {
		_ = rows.Close()
	}()
	result := []promotion.CampaignState{}
	for rows.Next() {
		campaign, err := scanPromotion(rows)
		if err != nil {
			return nil, 0, err
		}
		result = append(result, campaign.State())
	}
	return result, total, rows.Err()
}

// Save записывает агрегат условно по исходным статусу и версии.
func (r *Promotions) Save(ctx context.Context, c *promotion.Campaign) error {
	s := c.State()
	raw, err := json.Marshal(storageState(s))
	if err != nil {
		return err
	}
	args := []any{
		s.ID,
		s.TenantID,
		s.Kind,
		s.PlacementCode,
		s.Position,
		s.Target.CategoryID,
		s.Period.From,
		s.Period.To,
		s.Price.Kopecks(),
		s.Payment.Amount.Kopecks(),
		s.Status,
		s.Version,
		raw,
		s.CreatedAt,
		s.UpdatedAt,
		s.Target.OfferID.Product,
	}
	query := promotionInsert
	if c.Origin().Version > 0 {
		query = promotionUpdate
		args = append(args, c.Origin().Version, c.Origin().Status)
	}
	tag, err := core.ExecSQL(ctx, r.db, query, args...)
	if err != nil {
		return err
	}
	if tag == 0 {
		return promotion.ErrConflict
	}
	c.MarkSaved()
	return nil
}

// Occupancy считает занятые недели без редактируемого размещения.
func (r *Promotions) Occupancy(
	ctx context.Context,
	s promotion.CampaignState,
	scope promotion.Scope,
	weeks []string,
	exclude ids.UUID,
) ([]promotion.Week, error) {
	rows, err := core.RawSQL(
		ctx,
		r.db,
		promotionOccupancy,
		weeks,
		s.PlacementCode,
		s.Position,
		scope,
		s.Target.CategoryID,
		exclude,
	).Rows()
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = rows.Close()
	}()
	result := []promotion.Week{}
	for rows.Next() {
		var week promotion.Week
		if err := rows.Scan(&week.From, &week.Sold); err != nil {
			return nil, err
		}
		result = append(result, week)
	}
	return result, rows.Err()
}

// Select отбирает кампании до чтения товаров и не считает ненужное общее число.
func (r *Promotions) Select(ctx context.Context, q promotion.Selection) ([]promotion.CampaignState, error) {
	query, args := selectionQuery(q)
	rows, err := core.RawSQL(ctx, r.db, query, args...).Rows()
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = rows.Close()
	}()
	result := []promotion.CampaignState{}
	for rows.Next() {
		c, err := scanPromotion(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, c.State())
	}
	return result, rows.Err()
}

func selectionQuery(q promotion.Selection) (string, []any) {
	f := q.Filter
	query, args := promotionSelection, []any{
		f.Status,
		f.Kind,
		f.TenantID,
		f.PlacementCode,
		f.From,
		f.To,
		f.ProductID,
		q.CategoryID,
		q.Occupying,
		q.After,
		q.Limit,
		q.EndBefore,
	}
	switch {
	case q.Offers != nil:
		tenants, products := make([]string, len(q.Offers)), make([]string, len(q.Offers))
		for i, offer := range q.Offers {
			tenants[i], products[i] = string(offer.Tenant), string(offer.Product)
		}
		// Отдельная форма без OR позволяет построить индексный JOIN от выбранных товаров.
		query += promotionSelectOffers
		args = append(args, tenants, products)
	case q.Places != nil:
		query += promotionSelectPlaces
		args = append(args, q.Places)
	}
	if q.ByID {
		return query + promotionSelectCursor, args
	}
	return query + promotionSelectOrder, args
}
