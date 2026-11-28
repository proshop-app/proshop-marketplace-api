package ports

import (
	"encoding/json"
	"time"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Имена задач стабильны: уже записанные строки outbox переживают обновление сервиса.
const (
	TaskModerationOfferStatus       = "moderation.offer.status"
	TaskModerationParticipantStatus = "moderation.participant.status"
)

// TaskReevaluate отделяет переоценку политики от синхронизации индекса.
const TaskReevaluate = "moderation.tenant.reevaluate"

// TaskAllowTrusted продолжает фоновое одобрение по одной странице на аренду outbox.
const TaskAllowTrusted = "moderation.tenant.allow_trusted"

// ModerationStatusPayload хранит ключ для публикации последнего состояния.
type ModerationStatusPayload struct {
	TenantID  ids.TenantID  `json:"tenantId"`
	ProductID ids.ProductID `json:"productId,omitempty"`
}

// ModerationTaskPayload хранит участника и позицию продолжения обхода.
type ModerationTaskPayload struct {
	TenantID     ids.TenantID  `json:"tenantId"`
	After        ids.UUID      `json:"after,omitempty"`
	ProductAfter ids.ProductID `json:"productAfter,omitempty"`
	Traversal    int64         `json:"traversal,omitempty"`
}

// ModerationOfferStatusTask склеивает ожидающие изменения карточки и вердикта одного предложения.
func ModerationOfferStatusTask(tenant ids.TenantID, product ids.ProductID, now time.Time) NewTask {
	body, _ := json.Marshal(ModerationStatusPayload{TenantID: tenant, ProductID: product})
	return NewTask{
		Kind:     TaskModerationOfferStatus,
		TenantID: tenant,
		DedupKey: TaskModerationOfferStatus + ":" + (ids.OfferID{Tenant: tenant, Product: product}).String(),
		Payload:  body,
		At:       now,
	}
}

// ModerationParticipantStatusTask склеивает решения участника: обработчик прочитает последнее.
func ModerationParticipantStatusTask(tenant ids.TenantID, now time.Time) NewTask {
	body, _ := json.Marshal(ModerationStatusPayload{TenantID: tenant})
	return NewTask{
		Kind:     TaskModerationParticipantStatus,
		TenantID: tenant,
		DedupKey: TaskModerationParticipantStatus + ":" + string(tenant),
		Payload:  body,
		At:       now,
	}
}

// ReevaluateTask склеивает ожидающие задачи одного участника.
func ReevaluateTask(tenant ids.TenantID, now time.Time) NewTask {
	payload, _ := json.Marshal(ModerationTaskPayload{TenantID: tenant})
	return NewTask{
		Kind:     TaskReevaluate,
		TenantID: tenant,
		DedupKey: TaskReevaluate + ":" + string(tenant),
		Payload:  payload,
		At:       now,
	}
}

// AllowTrustedTask не запускает переоценку дел с другими причинами.
func AllowTrustedTask(tenant ids.TenantID, after ids.UUID, now time.Time) NewTask {
	payload, _ := json.Marshal(ModerationTaskPayload{TenantID: tenant, After: after})
	return NewTask{
		Kind:     TaskAllowTrusted,
		TenantID: tenant,
		DedupKey: TaskAllowTrusted + ":" + string(tenant) + ":" + string(after),
		Payload:  payload,
		At:       now,
	}
}
