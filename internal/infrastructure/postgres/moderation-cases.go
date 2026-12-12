package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	// moderationWaiting соответствует состоянию moderation.Open и предикату индексов открытых дел.
	moderationWaiting = `status = '` + string(moderation.Open) + `'`

	moderationOpenStats = `SELECT tenant_id, count(*), min(opened_at)
 FROM moderation_cases WHERE ` + moderationWaiting + ` GROUP BY tenant_id`
	caseColumns = `id, tenant_id, product_id, revision,
 source, status, reasons, note,
 opened_at, decided_at, version, card`
	selectModerationCase  = `SELECT ` + caseColumns + ` FROM moderation_cases WHERE id = $1`
	moderationCaseReasons = `SELECT id, reasons FROM moderation_cases WHERE id = ANY($1::uuid[])`
	insertModerationCase  = `INSERT INTO moderation_cases (
 id, tenant_id, product_id, revision,
 source, status, reasons, note,
 opened_at, decided_at, version, card
 ) VALUES (
 $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12
 ) ON CONFLICT DO NOTHING`
	updateModerationCase = `UPDATE moderation_cases SET
 tenant_id = $2,
 product_id = $3,
 revision = $4,
 source = $5,
 status = $6,
 reasons = $7,
 note = $8,
 opened_at = $9,
 decided_at = $10,
 version = $11,
 card = $12,
 updated_at = clock_timestamp()
 WHERE id = $1 AND version = $13 AND status = $14`
	countModerationCases = `SELECT count(*) FROM moderation_cases
 WHERE ($1 = '' OR status = $1) AND ($2 = '' OR tenant_id = $2) AND ($3 = '' OR source = $3)
 AND ($4 = '' OR reasons @> jsonb_build_array(jsonb_build_object('key', $4::text)))`
	listModerationCases = `SELECT ` + caseColumns + ` FROM moderation_cases

 WHERE ($1 = '' OR status = $1) AND ($2 = '' OR tenant_id = $2) AND ($3 = '' OR source = $3)
 AND ($4 = '' OR reasons @> jsonb_build_array(jsonb_build_object('key', $4::text)))
 ORDER BY
 CASE WHEN $5 = 'newest' THEN opened_at END DESC,
 CASE WHEN $5 = 'newest' THEN id END DESC,
 opened_at ASC, id ASC LIMIT $6 OFFSET $7`
	openModerationCase = `SELECT ` + caseColumns + ` FROM moderation_cases
 WHERE tenant_id = $1 AND product_id = $2 AND ` + moderationWaiting
	// selectOpenCaseBatch читает открытые дела списка ключей по индексу единственного открытого дела.
	selectOpenCaseBatch = `SELECT ` + caseColumns + `
		FROM moderation_cases
		WHERE ` + moderationWaiting + ` AND (tenant_id, product_id) IN (SELECT * FROM unnest($1::text[], $2::text[]))`
)

// ModerationCases сохраняет дела условно по исходной версии и статусу.
type ModerationCases struct {
	db *gorm.DB
}

// Get читает исходное состояние для условного сохранения.
func (r *ModerationCases) Get(ctx context.Context, id ids.UUID) (*moderation.Case, error) {
	return scanModerationCase(core.RawSQL(ctx, r.db, selectModerationCase, id).Row())
}

// Reasons читает причины одной пачкой без снимков карточек и восстановления агрегатов.
func (r *ModerationCases) Reasons(ctx context.Context, cases []ids.UUID) (map[ids.UUID][]moderation.Reason, error) {
	result := make(map[ids.UUID][]moderation.Reason)
	if len(cases) == 0 {
		return result, nil
	}
	rows, err := core.RawSQL(ctx, r.db, moderationCaseReasons, uuidStrings(cases)).Rows()
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = rows.Close()
	}()
	for rows.Next() {
		var id ids.UUID
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		var reasons []moderation.Reason
		if err := json.Unmarshal(raw, &reasons); err != nil {
			return nil, err
		}
		result[id] = reasons
	}
	return result, rows.Err()
}

func scanModerationCase(row rowScanner) (*moderation.Case, error) {
	var s moderation.CaseState
	var reasons, card []byte
	err := row.Scan(
		&s.ID,
		&s.TenantID,
		&s.ProductID,
		&s.Revision,
		&s.Source,
		&s.Status,
		&reasons,
		&s.Note,
		&s.OpenedAt,
		&s.DecidedAt,
		&s.Version,
		&card,
	)
	if core.NotFound(err) {
		return nil, moderation.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(reasons, &s.Reasons); err != nil {
		return nil, err
	}
	if len(card) > 0 {
		if err := json.Unmarshal(card, &s.Card); err != nil {
			return nil, err
		}
	}
	return moderation.RestoreCase(s), nil
}

// Save не допускает тихой перезаписи конкурентного изменения.
func (r *ModerationCases) Save(ctx context.Context, value *moderation.Case) error {
	s := value.State()
	reasons, err := json.Marshal(s.Reasons)
	if err != nil {
		return err
	}
	var card []byte
	if s.Card != nil {
		card, err = json.Marshal(s.Card)
		if err != nil {
			return err
		}
	}
	args := []any{
		s.ID,
		s.TenantID,
		s.ProductID,
		s.Revision,
		s.Source,
		s.Status,
		reasons,
		s.Note,
		s.OpenedAt,
		s.DecidedAt,
		s.Version,
		card,
	}
	query := insertModerationCase
	if value.Origin().Version > 0 {
		query = updateModerationCase
		args = append(args, value.Origin().Version, value.Origin().Status)
	}
	affected, err := core.ExecSQL(ctx, r.db, query, args...)
	if core.IsUnique(err, "moderation_case_open") {
		return moderation.ErrCaseConflict
	}
	if err != nil {
		return err
	}
	if affected == 0 {
		current, err := r.Get(ctx, s.ID)
		if errors.Is(err, moderation.ErrNotFound) {
			current, err = r.Open(ctx, s.TenantID, s.ProductID)
		}
		if err != nil {
			if errors.Is(err, moderation.ErrNotFound) {
				return moderation.ErrCaseConflict
			}
			return err
		}
		return &moderation.CaseConflict{Current: current.State()}
	}
	value.MarkSaved()
	return nil
}

// List ограничивает объём чтения для операторского сценария.
func (r *ModerationCases) List(ctx context.Context, f moderation.Filter) ([]moderation.CaseState, int, error) {
	var total int
	row := core.RawSQL(ctx, r.db, countModerationCases, f.Status, f.TenantID, f.Source, f.Reason).Row()
	if err := row.Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := core.RawSQL(
		ctx,
		r.db,
		listModerationCases,
		f.Status,
		f.TenantID,
		f.Source,
		f.Reason,
		f.Order,
		f.Limit,
		f.Offset,
	).Rows()
	if err != nil {
		return nil, 0, err
	}
	defer func() {
		_ = rows.Close()
	}()
	items := []moderation.CaseState{}
	for rows.Next() {
		value, err := scanModerationCase(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, value.State())
	}
	return items, total, rows.Err()
}

// Open находит единственное незакрытое дело предложения.
func (r *ModerationCases) Open(
	ctx context.Context,
	tenant ids.TenantID,
	product ids.ProductID,
) (*moderation.Case, error) {
	return scanModerationCase(core.RawSQL(ctx, r.db, openModerationCase, tenant, product).Row())
}

// OpenStats не загружает сами дела для подсчёта очереди.
func (r *ModerationCases) OpenStats(ctx context.Context) ([]moderation.OpenStat, error) {
	rows, err := core.RawSQL(ctx, r.db, moderationOpenStats).Rows()
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = rows.Close()
	}()
	result := []moderation.OpenStat{}
	for rows.Next() {
		var stat moderation.OpenStat
		if err := rows.Scan(&stat.TenantID, &stat.Count, &stat.Oldest); err != nil {
			return nil, err
		}
		result = append(result, stat)
	}
	return result, rows.Err()
}

// OpenMany читает открытые дела списка одним запросом по индексу единственного открытого дела.
func (r *ModerationCases) OpenMany(ctx context.Context, keys []ids.OfferID) (map[ids.OfferID]*moderation.Case, error) {
	tenants, products := core.OfferKeyColumns(keys)
	rows, err := core.RawSQL(ctx, r.db, selectOpenCaseBatch, tenants, products).Rows()
	if err != nil {
		return nil, fmt.Errorf("пачка дел: %w", err)
	}
	defer func() { _ = rows.Close() }()
	found := make(map[ids.OfferID]*moderation.Case, len(keys))
	for rows.Next() {
		open, err := scanModerationCase(rows)
		if err != nil {
			return nil, fmt.Errorf("пачка дел: %w", err)
		}
		state := open.State()
		found[ids.OfferID{Tenant: state.TenantID, Product: state.ProductID}] = open
	}
	return found, rows.Err()
}
