// Package reference предоставляет HTTP-доступ к реестру и его снимкам.
package reference

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"

	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Dependencies содержит сценарии и настройки, нужные обработчикам контекста.
type Dependencies struct {
	Service serviceScenarios
	Intake  intakeScenarios
}

// Handlers обрабатывает HTTP-запросы контекста.
type Handlers struct {
	service  serviceScenarios
	intake   intakeScenarios
	resolves *prometheus.CounterVec
}

type serviceScenarios interface {
	AddAlias(ctx context.Context, cmd appreference.AddAliasCommand) (appreference.EntryResult, error)
	BatchSnapshot(
		ctx context.Context,
		req appreference.BatchSnapshotRequest,
		sink appreference.BatchSnapshotSink,
	) (string, error)
	Create(ctx context.Context, cmd appreference.CreateCommand) (appreference.EntryResult, error)
	Dictionaries(ctx context.Context) ([]appreference.DictionaryView, error)
	DictionarySummaries(ctx context.Context) ([]appreference.DictionarySummary, error)
	Get(ctx context.Context, code string, id ids.UUID) (appreference.EntryView, error)
	Import(ctx context.Context, actor string, input reference.ImportPackage) ([]appreference.ImportResult, error)
	List(ctx context.Context, code string, filter reference.ListFilter) (appreference.EntryPage, error)
	Merge(ctx context.Context, cmd appreference.MergeCommand) (appreference.EntryResult, error)
	RemoveAlias(ctx context.Context, cmd appreference.RemoveAliasCommand) (appreference.EntryResult, error)
	Resolve(ctx context.Context, code string, text string) (appreference.Resolution, error)
	Review(ctx context.Context, command appreference.ReviewCommand) (appreference.ReviewResult, error)
	SnapshotView(ctx context.Context, code string, since *int64, cursor string) (appreference.SnapshotView, error)
	Update(ctx context.Context, cmd appreference.UpdateCommand) (appreference.EntryResult, error)
}

type intakeScenarios interface {
	SubmitBrands(context.Context, ids.TenantID, []appreference.CandidateRequest) ([]appreference.CandidateResult, error)
}
