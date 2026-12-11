package ports

import (
	"context"
	"time"
)

// OperatorList — список, для которого оператор запрашивает новые поступления.
type OperatorList string

// Списки, для которых сводка поддерживает подсчёт поступлений.
const (
	OperatorParticipants OperatorList = "participants"
	OperatorModeration   OperatorList = "moderation"
)

// OperatorSection — версия списка и число записей, ожидающих решения.
type OperatorSection struct {
	Version int64 `json:"version,string"`
	Waiting int64 `json:"waiting"`
}

// OperatorVersion — версия очереди, для которой нужен только признак изменения.
type OperatorVersion struct {
	Version int64 `json:"version,string"`
}

// OperatorUpdates — согласованный снимок очередей оператора.
type OperatorUpdates struct {
	MoneyRefunds   OperatorSection `json:"moneyRefunds"`
	Participants   OperatorSection `json:"participants"`
	Moderation     OperatorSection `json:"moderation"`
	ReturnDisputes OperatorVersion `json:"returnDisputes"`
	ObservedAt     int64           `json:"observedAt,string"`
}

// OperatorUpdatesReader читает согласованный снимок разделов оператора.
type OperatorUpdatesReader interface {
	ReadOperatorUpdates(ctx context.Context) (OperatorUpdates, error)
	CountOperatorArrivals(ctx context.Context, section OperatorList, after, through time.Time) (int64, error)
}
