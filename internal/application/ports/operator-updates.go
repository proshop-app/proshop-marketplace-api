package ports

import (
	"context"
	"time"
)

// OperatorList — список, для которого оператор запрашивает новые поступления.
type OperatorList string

// Списки, доступные в сводке оператора.
const (
	OperatorParticipants OperatorList = "participants"
	OperatorModeration   OperatorList = "moderation"
)

// OperatorSection — версия списка и число записей, ожидающих решения.
type OperatorSection struct {
	Version int64 `json:"version,string"`
	Waiting int64 `json:"waiting"`
}

// OperatorUpdates — согласованный снимок двух очередей.
type OperatorUpdates struct {
	Participants OperatorSection `json:"participants"`
	Moderation   OperatorSection `json:"moderation"`
	ObservedAt   int64           `json:"observedAt,string"`
}

// OperatorUpdatesReader читает согласованный снимок разделов оператора.
type OperatorUpdatesReader interface {
	ReadOperatorUpdates(ctx context.Context) (OperatorUpdates, error)
	CountOperatorArrivals(ctx context.Context, section OperatorList, after, through time.Time) (int64, error)
}
