package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	// participantWaiting соответствует Participant.InQueue и предикату индекса participants_queue.
	participantWaiting = `stage = '` + string(participant.StageCandidate) + `'
		AND awaiting_review AND delivery_valid AND card_ready`

	participantColumns = `
		tenant_id, slug, name, stage, enabled, awaiting_review,
		settings_synced_at, version, created_at, updated_at,
		delivery_settings, trust, approved_offers, last_decision, store_card, allow_content_copy`

	selectParticipant = `
		SELECT ` + participantColumns + `
		FROM participants
		WHERE tenant_id = $1`

	countParticipants = `SELECT count(*) FROM participants WHERE ($1 = '' OR trust = $1)
		AND ($2 = '' OR stage = $2) AND (NOT $3 OR (` + participantWaiting + `))`

	listParticipants = `
		SELECT ` + participantColumns + `
		FROM participants WHERE ($3 = '' OR trust = $3)
		AND ($4 = '' OR stage = $4) AND (NOT $5 OR (` + participantWaiting + `))
		ORDER BY created_at, tenant_id
		LIMIT $1 OFFSET $2`

	listParticipantTenantIDs = `SELECT tenant_id FROM participants WHERE tenant_id > $1 ORDER BY tenant_id LIMIT $2`

	insertParticipant = `
		INSERT INTO participants (
			tenant_id, slug, name, stage, enabled, awaiting_review,
			settings_synced_at, version, created_at, updated_at,
			delivery_settings, trust, approved_offers, delivery_valid,
			last_decision, store_card, card_ready, allow_content_copy
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
		ON CONFLICT DO NOTHING`

	// selectInsertConflict говорит, чья строка помешала вставке: тот же магазин или
	// чужой с тем же слагом.
	selectInsertConflict = `
		SELECT tenant_id = $1
		FROM participants
		WHERE tenant_id = $1 OR slug = $2
		ORDER BY tenant_id = $1 DESC
		LIMIT 1`

	updateParticipant = `
		UPDATE participants
		SET slug = $4,
			name = $5,
			stage = $6,
			enabled = $7,
			awaiting_review = $8,
			settings_synced_at = $9,
			version = $10,
			updated_at = $11,
			delivery_settings = $12,
			trust = $13,
			approved_offers = $14,
			delivery_valid = $15,
			last_decision = $16,
			store_card = $17,
			card_ready = $18,
			allow_content_copy = $19
		WHERE tenant_id = $1 AND stage = $2 AND version = $3`
)

// Participants — участники в PostgreSQL.
type Participants struct {
	connection *core.Connection
}

// rowScanner объединяет чтение одной строки и набора строк database/sql.
type rowScanner interface {
	Scan(dest ...any) error
}

// Get — участник.
func (r *Participants) Get(ctx context.Context, tenantID ids.TenantID) (*participant.Participant, error) {
	p, err := readNativeRow(
		ctx,
		r.connection,
		nativeStatement{text: selectParticipant, args: []any{string(tenantID)}},
		scanParticipant,
	)
	if core.NotFound(err) {
		return nil, participant.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("участник %s: %w", tenantID, err)
	}

	return p, nil
}

// TenantIDsAfter читает только ключи следующей страницы через первичный индекс.
func (r *Participants) TenantIDsAfter(ctx context.Context, after ids.TenantID, limit int) ([]ids.TenantID, error) {
	return readNativeRows(
		ctx,
		r.connection,
		nativeStatement{text: listParticipantTenantIDs, args: []any{string(after), limit}},
		func(rows core.Rows) ([]ids.TenantID, error) {
			keys := make([]ids.TenantID, 0, limit)
			for rows.Next() {
				var key ids.TenantID
				if err := rows.Scan(&key); err != nil {
					return nil, err
				}
				keys = append(keys, key)
			}
			return keys, nil
		},
	)
}

// List — участники по времени создания.
func (r *Participants) List(ctx context.Context, page participant.Page) ([]*participant.Participant, int, error) {
	var total int
	args := []any{page.Trust, page.Stage, page.Queue}
	if err := r.connection.ScanNative(ctx, countParticipants, args, &total); err != nil {
		return nil, 0, fmt.Errorf("число участников: %w", err)
	}

	pageArgs := []any{page.Limit, page.Offset, page.Trust, page.Stage, page.Queue}
	items, err := readNativeRows(
		ctx,
		r.connection,
		nativeStatement{text: listParticipants, args: pageArgs},
		func(rows core.Rows) ([]*participant.Participant, error) {
			items := make([]*participant.Participant, 0, page.Limit)

			for rows.Next() {
				p, err := scanParticipant(rows)
				if err != nil {
					return nil, err
				}

				items = append(items, p)
			}

			return items, nil
		},
	)
	if err != nil {
		return nil, 0, fmt.Errorf("список участников: %w", err)
	}
	return items, total, nil
}

// Add сохраняет нового участника.
func (r *Participants) Add(ctx context.Context, p *participant.Participant) error {
	s := p.State()

	card, err := encodeStoreCard(s.StoreCard)
	if err != nil {
		return fmt.Errorf("карточка участника %s: %w", s.TenantID, err)
	}

	affected, err := r.insert(ctx, p, s, card)

	switch {
	case err == nil && affected == 0:
		return r.insertConflict(ctx, s)
	case core.IsForeignKey(err):
		return participant.ErrTenantUnknown
	case err != nil:
		return fmt.Errorf("новый участник %s: %w", s.TenantID, err)
	}

	p.MarkSaved()

	return nil
}

func (r *Participants) insert(
	ctx context.Context,
	p *participant.Participant,
	s participant.State,
	card string,
) (int64, error) {
	return r.connection.ExecNative(
		ctx,
		insertParticipant,
		string(s.TenantID),
		s.Slug,
		s.Name,
		string(s.Stage),
		s.Enabled,
		s.AwaitingReview,
		core.NullTime(s.SettingsSyncedAt),
		s.Version,
		s.CreatedAt,
		s.UpdatedAt,
		encodeDelivery(s.Delivery),
		s.Trust,
		s.ApprovedOffers,
		p.DeliveryValid(),
		encodeLastDecision(s.LastDecision),
		card,
		p.CardReady(),
		s.AllowContentCopy,
	)
}

// Update сохраняет изменения условно: статус и версия в базе должны совпасть
// с прочитанными, иначе ErrConflict.
func (r *Participants) Update(ctx context.Context, p *participant.Participant) error {
	s := p.State()

	card, err := encodeStoreCard(s.StoreCard)
	if err != nil {
		return fmt.Errorf("карточка участника %s: %w", s.TenantID, err)
	}

	affected, err := r.update(ctx, p, s, card)

	switch {
	case core.IsUnique(err, "participants_slug_key"):
		return participant.ErrSlugTaken
	case err != nil:
		return fmt.Errorf("участник %s: %w", s.TenantID, err)
	case affected == 0:
		return participant.ErrConflict
	}

	p.MarkSaved()

	return nil
}

func (r *Participants) update(
	ctx context.Context,
	p *participant.Participant,
	s participant.State,
	card string,
) (int64, error) {
	origin := p.Origin()
	return r.connection.ExecNative(
		ctx,
		updateParticipant,
		string(s.TenantID),
		string(origin.Stage),
		origin.Version,
		s.Slug,
		s.Name,
		string(s.Stage),
		s.Enabled,
		s.AwaitingReview,
		core.NullTime(s.SettingsSyncedAt),
		s.Version,
		s.UpdatedAt,
		encodeDelivery(s.Delivery),
		s.Trust,
		s.ApprovedOffers,
		p.DeliveryValid(),
		encodeLastDecision(s.LastDecision),
		card,
		p.CardReady(),
		s.AllowContentCopy,
	)
}

func scanParticipant(row rowScanner) (*participant.Participant, error) {
	var (
		state    participant.State
		tenantID string
		stage    string
		synced   *time.Time
		delivery []byte
		decision []byte
		card     []byte
	)

	err := row.Scan(
		&tenantID,
		&state.Slug,
		&state.Name,
		&stage,
		&state.Enabled,
		&state.AwaitingReview,
		&synced,
		&state.Version,
		&state.CreatedAt,
		&state.UpdatedAt,
		&delivery,
		&state.Trust,
		&state.ApprovedOffers,
		&decision,
		&card,
		&state.AllowContentCopy,
	)
	if err != nil {
		return nil, err
	}

	if err := json.Unmarshal(card, &state.StoreCard); err != nil {
		return nil, fmt.Errorf("карточка участника %s: %w", state.TenantID, err)
	}
	if len(decision) > 0 {
		if err := json.Unmarshal(decision, &state.LastDecision); err != nil {
			return nil, err
		}
	}
	if err := json.Unmarshal(delivery, &state.Delivery); err != nil {
		return nil, err
	}
	state.TenantID = ids.TenantID(tenantID)
	state.Stage = participant.Stage(stage)

	if synced != nil {
		state.SettingsSyncedAt = *synced
	}

	return participant.Restore(state), nil
}

func encodeDelivery(d participant.DeliverySettings) string {
	raw, _ := json.Marshal(d)
	return string(raw)
}

func encodeLastDecision(d *participant.LastDecision) any {
	if d == nil {
		return nil
	}
	raw, _ := json.Marshal(d)
	return string(raw)
}

// Count считает участников и очередь без чтения снимков.
func (r *Participants) Count(ctx context.Context, page participant.Page) (int, error) {
	var total int
	args := []any{page.Trust, page.Stage, page.Queue}
	err := r.connection.ScanNative(ctx, countParticipants, args, &total)
	return total, err
}

// insertConflict различает гонку за тот же магазин и занятый слаг. ON CONFLICT с целью
// tenant_id гасит только конфликт по первичному ключу: при одновременной вставке того же
// магазина проигравшая транзакция упиралась в индекс слага и получала «слаг занят».
// Без цели вставка ничего не делает при любом конфликте уникальности, а причину читает этот
// запрос: в READ COMMITTED он видит строку, закоммиченную соседней транзакцией.
func (r *Participants) insertConflict(ctx context.Context, s participant.State) error {
	var sameTenant bool

	err := r.connection.ScanNative(ctx, selectInsertConflict, []any{string(s.TenantID), s.Slug}, &sameTenant)

	switch {
	case core.NotFound(err):
		return fmt.Errorf("новый участник %s: вставка не выполнена, конфликтующей строки нет", s.TenantID)
	case err != nil:
		return fmt.Errorf("новый участник %s: %w", s.TenantID, err)
	case sameTenant:
		return participant.ErrAlreadyExists
	default:
		return participant.ErrSlugTaken
	}
}

func encodeStoreCard(c participant.StoreCard) (string, error) {
	raw, err := json.Marshal(c)
	return string(raw), err
}
