package participant

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	appcatalog "github.com/proshop-app/proshop-marketplace/internal/application/catalog"
	appmoderation "github.com/proshop-app/proshop-marketplace/internal/application/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/application/moderationstatus"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moderation"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	actionEnable  = "enable"
	actionDisable = "disable"
	actionReturn  = "return"
	actionTrust   = "trust"
)

// DecisionPage сохраняет окно журнала вместе с общим числом записей.
type DecisionPage struct {
	Items  []participant.DecisionRecord
	Total  int
	Limit  int
	Offset int
}

// SetTrust не увеличивает версию при повторе того же уровня доверия.
func (s *Service) SetTrust(
	ctx context.Context,
	tenant ids.TenantID,
	trust string,
	decision participant.Decision,
) (View, error) {
	return s.decide(ctx, tenant, actionTrust, trust, decision)
}

func (s *Service) decide(
	ctx context.Context,
	tenant ids.TenantID,
	action string,
	value string,
	decision participant.Decision,
) (View, error) {
	decision.Note = strings.TrimSpace(decision.Note)
	if utf8.RuneCountInString(decision.Note) > 2000 || (action != actionEnable && decision.Note == "") {
		return View{}, participant.ErrInvalidNote
	}
	var view View
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		p, err := tx.Participants().Get(ctx, tenant)
		if err != nil {
			return err
		}
		message, err := moderation.ResolveReason(ctx, tx.ModerationRules(), decision.Reason)
		if err != nil {
			return err
		}
		decision.ReasonMessage = message
		previous := p.State().Trust
		if action != actionTrust {
			previous = string(p.Stage())
		}
		now := s.clock.Now()
		changed := false
		switch action {
		case actionEnable:
			changed, err = p.Enable(now)
		case actionDisable:
			if p.Stage() != participant.StageConnected && p.Stage() != participant.StageDisconnected {
				return participant.ErrConflict
			}
			changed = p.Disable(now)
		case actionReturn:
			changed, err = p.Return(now)
		case actionTrust:
			changed, err = p.SetTrust(value, now)
		}
		if err != nil {
			return err
		}
		if changed {
			record := participant.DecisionRecord{
				ID:            s.ids.NewUUID(),
				TenantID:      tenant,
				Decision:      decision,
				Actor:         "operator",
				Action:        action,
				Value:         value,
				PreviousValue: previous,
				At:            now,
			}
			if err := saveParticipantDecision(ctx, tx, p, record); err != nil {
				return err
			}
		}
		view, err = s.withTenant(ctx, tx, p)
		return err
	})
	return view, err
}

func saveParticipantDecision(
	ctx context.Context,
	tx ports.Tx,
	p *participant.Participant,
	record participant.DecisionRecord,
) error {
	if record.Action != actionTrust {
		p.RecordDecision(record)
	}
	if err := tx.Participants().Update(ctx, p); err != nil {
		return err
	}
	if err := tx.ParticipantDecisions().Add(ctx, record); err != nil {
		return err
	}
	if err := scheduleDecisionCatalog(ctx, tx, p, record.Action, record.At); err != nil {
		return err
	}
	if err := tx.Outbox().Enqueue(ctx, ports.StoreCardTask(record.TenantID, record.At)); err != nil {
		return err
	}
	if err := tx.Outbox().Enqueue(ctx, moderationstatus.ParticipantTask(record.TenantID, record.At)); err != nil {
		return err
	}
	if record.Action == actionTrust {
		task := appmoderation.ReevaluateTask(record.TenantID, record.At)
		if record.Value == participant.Trusted {
			task = appmoderation.AllowTrustedTask(record.TenantID, "", record.At)
		}
		return tx.Outbox().Enqueue(ctx, task)
	}
	return nil
}

func scheduleDecisionCatalog(
	ctx context.Context,
	tx ports.Tx,
	p *participant.Participant,
	action string,
	now time.Time,
) error {
	source := ports.ShopVisibilityParticipant
	switch action {
	case actionEnable:
		scheduled, err := appcatalog.ScheduleShopVisibility(ctx, tx, p.TenantID(), source, true, now)
		if err != nil || scheduled {
			return err
		}
		return tx.Outbox().Enqueue(ctx, appcatalog.SyncTenantTask(p.TenantID(), now))
	case actionDisable:
		_, err := appcatalog.ScheduleShopVisibility(ctx, tx, p.TenantID(), source, false, now)
		return err
	case actionTrust:
		return tx.Outbox().Enqueue(ctx, appcatalog.SyncTenantTask(p.TenantID(), now))
	default:
		return nil
	}
}

// ListDecisions ограничивает объём истории участника.
func (s *Service) ListDecisions(ctx context.Context, tenant ids.TenantID, page participant.Page) (DecisionPage, error) {
	if page.Limit <= 0 || page.Limit > MaxPageLimit {
		page.Limit = 50
	}
	if page.Offset < 0 {
		page.Offset = 0
	}
	result := DecisionPage{Limit: page.Limit, Offset: page.Offset}
	err := s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		if _, err := tx.Participants().Get(ctx, tenant); err != nil {
			return err
		}
		var err error
		result.Items, result.Total, err = tx.ParticipantDecisions().List(ctx, tenant, page)
		return err
	})
	return result, err
}
