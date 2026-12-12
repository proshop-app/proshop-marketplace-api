package postgres

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/postgres/core"
)

const (
	listModerationReasons  = `SELECT code, text FROM moderation_reasons ORDER BY code`
	updateModerationReason = `UPDATE moderation_reasons SET text = $2 WHERE code = $1`
	insertModerationReason = `INSERT INTO moderation_reasons (code, text) VALUES ($1, $2) ON CONFLICT DO NOTHING`
)

// ListReasons возвращает операторский словарь без встроенных тематик.
func (r *ModerationRules) ListReasons(ctx context.Context) ([]moderation.ReasonCode, error) {
	result := []moderation.ReasonCode{}
	err := r.connection.QueryNative(ctx, listModerationReasons, nil, func(rows core.Rows) error {
		for rows.Next() {
			var reason moderation.ReasonCode
			if err := rows.Scan(&reason.Code, &reason.Text); err != nil {
				return err
			}
			result = append(result, reason)
		}
		return nil
	})
	return result, err
}

// PutReason проверяет код и текст до записи словаря.
func (r *ModerationRules) PutReason(ctx context.Context, reason moderation.ReasonCode) error {
	if err := reason.Validate(); err != nil {
		return err
	}
	affected, err := r.connection.ExecNative(ctx, updateModerationReason, reason.Code, reason.Text)
	if err != nil {
		return err
	}
	if affected == 0 {
		return moderation.ErrNotFound
	}
	return nil
}

// AddReason не перезаписывает занятый код при одновременном создании.
func (r *ModerationRules) AddReason(ctx context.Context, reason moderation.ReasonCode) error {
	if err := reason.Validate(); err != nil {
		return err
	}
	affected, err := r.connection.ExecNative(ctx, insertModerationReason, reason.Code, reason.Text)
	if err != nil {
		return err
	}
	if affected == 0 {
		return moderation.ErrReasonExists
	}
	return nil
}
