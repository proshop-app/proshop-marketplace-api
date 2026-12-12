package operator

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/operator"
)

type operatorProfileJSON struct {
	operator.Principal
	Exp int64 `json:"exp"`
}

type loginOperatorJSON struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type eventNoteJSON struct {
	Note            string `json:"note"`
	ExpectedVersion int64  `json:"expectedVersion"`
}

type parkedEventJSON struct {
	ID         string         `json:"id"`
	Type       string         `json:"type"`
	TenantID   string         `json:"tenantId"`
	OccurredAt time.Time      `json:"occurredAt"`
	Attempts   int            `json:"attempts"`
	Error      string         `json:"error"`
	Payload    map[string]any `json:"payload"`
	Status     string         `json:"status"`
	Resolution string         `json:"resolution"`
	OperatorID string         `json:"operatorId"`
	UpdatedAt  time.Time      `json:"updatedAt"`
	Version    int64          `json:"version"`
}

type eventListJSON struct {
	Items  []parkedEventJSON `json:"items"`
	Total  int               `json:"total"`
	Limit  int               `json:"limit"`
	Offset int               `json:"offset"`
}
