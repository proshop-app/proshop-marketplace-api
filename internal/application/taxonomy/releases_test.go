package taxonomy_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	apptaxonomy "github.com/proshop-app/proshop-marketplace/internal/application/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/pkg/errs"
)

type releaseTrace struct {
	ports.UnitOfWork
	calls         []string
	queueErr      error
	dictionaryErr error
	closedEntries []*reference.Entry
}

type tracedReleaseTx struct {
	ports.Tx
	trace *releaseTrace
}

type tracedTaxonomy struct {
	taxonomy.Repository
	trace *releaseTrace
}

type tracedReference struct {
	reference.Repository
	trace *releaseTrace
}

func TestReleasePublicationOrder(t *testing.T) {
	store, release := publicationFixture(t)
	trace := &releaseTrace{UnitOfWork: store}
	service := apptaxonomy.NewService(trace, fake.NewClock(time.Now()), nil)
	load := []string{"transaction", "lock", "current", "latest"}
	publish := []string{"lock:a0", "confirmed:a0", "lock:a1", "entries:a1", "save", "record", "queue"}

	for _, step := range []struct {
		name     string
		change   func(context.Context, taxonomy.Release) (taxonomy.ReleaseResult, error)
		calls    []string
		version  int64
		changed  bool
		rollback bool
	}{
		{name: "публикация", change: service.Apply, calls: slices.Concat(load, publish), version: 2, changed: true},
		{name: "повтор публикации", change: service.Apply, calls: load, version: 2},
		{
			name:     "откат",
			change:   service.Rollback,
			calls:    slices.Concat(load, []string{"save", "rollback", "queue"}),
			version:  3,
			changed:  true,
			rollback: true,
		},
		{name: "повтор отката", change: service.Rollback, calls: load, version: 3, rollback: true},
	} {
		t.Run(step.name, func(t *testing.T) {
			trace.calls = nil
			got, err := step.change(context.Background(), release)
			want := taxonomy.ReleaseResult{
				Release:         release.Version,
				SnapshotVersion: step.version,
				Changed:         step.changed,
				RolledBack:      step.rollback,
			}
			if err != nil || got != want {
				t.Fatalf("результат %+v, ошибка %v, ожидалось %+v", got, err, want)
			}
			if !slices.Equal(trace.calls, step.calls) {
				t.Fatalf("вызовы %v, ожидались %v", trace.calls, step.calls)
			}
		})
	}
}

func TestReleaseQueueFailureDiscardsSnapshotAndHistory(t *testing.T) {
	ctx := context.Background()
	store, release := publicationFixture(t)
	failure := errors.New("сбой постановки перепроверки")
	trace := &releaseTrace{UnitOfWork: store, queueErr: failure}
	service := apptaxonomy.NewService(trace, fake.NewClock(time.Now()), nil)

	result, err := service.Apply(ctx, release)
	if !errors.Is(err, failure) || result.Changed || result.SnapshotVersion != 1 {
		t.Fatalf("результат %+v, ошибка %v", result, err)
	}
	if err := store.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		repo := tx.Taxonomy()
		current, err := repo.Current(ctx)
		if err != nil {
			return err
		}
		latest, err := repo.LatestRelease(ctx)
		if err != nil {
			return err
		}
		if current.Version != 1 || latest != nil {
			t.Errorf("после сбоя остались версия %d или запись истории %+v", current.Version, latest)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	trace.queueErr = nil
	result, err = service.Apply(ctx, release)
	if err != nil || !result.Changed || result.SnapshotVersion != 2 {
		t.Fatalf("повтор: результат %+v, ошибка %v", result, err)
	}
}

func TestReleaseKeepsDictionaryFailureCauses(t *testing.T) {
	store, release := publicationFixture(t)
	trace := &releaseTrace{UnitOfWork: store}
	service := apptaxonomy.NewService(trace, fake.NewClock(time.Now()), nil)
	ctx := context.Background()

	trace.dictionaryErr = reference.ErrDictionaryNotFound
	_, err := service.Apply(ctx, release)
	requireReleaseDictionaryError(t, err, "словарь не существует: a0")
	if !errors.Is(err, trace.dictionaryErr) {
		t.Fatalf("потеряна причина ошибки блокировки словаря: %v", err)
	}

	trace.dictionaryErr = nil
	trace.closedEntries = []*reference.Entry{reference.RestoreEntry(reference.EntryState{
		CanonicalName: "v2",
		Status:        reference.StatusConfirmed,
		Metadata:      json.RawMessage(`{"order":"не число"}`),
	})}
	_, err = service.Apply(ctx, release)
	requireReleaseDictionaryError(t, err, "неверный порядок значений словаря: a1")
	var invalidOrder *json.UnmarshalTypeError
	if !errors.As(err, &invalidOrder) {
		t.Fatalf("потеряна причина ошибки метаданных: %v", err)
	}
}

func requireReleaseDictionaryError(t *testing.T, err error, message string) {
	t.Helper()
	typed, ok := errs.As(err)
	if !ok || typed.Code() != errs.Invalid || typed.Key() != taxonomy.ErrInvalid.Key() || typed.Message() != message {
		t.Fatalf("ошибка %v, ожидалось сообщение %q", err, message)
	}
}

func publicationFixture(t *testing.T) (*fake.Store, taxonomy.Release) {
	t.Helper()
	store := fake.NewStore()
	definition := schema(1)
	definition.Attributes = append(definition.Attributes, taxonomy.Attribute{
		Code:                "a0",
		Name:                "Строка",
		Type:                "string",
		Dictionary:          "a0",
		DictionarySelection: true,
	})
	definition.Schemas["s1"] = taxonomy.Schema{Attributes: []string{"a1", "a0"}}
	store.SeedTaxonomy(definition)
	store.SeedReferenceDictionary(reference.DictionaryState{Code: "a0", Kind: reference.KindOpen})
	seedValues(t, store, "v2")

	return store, taxonomy.Release{
		Version:         4,
		Checksum:        "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Categories:      definition.Categories,
		Attributes:      definition.Attributes,
		Schemas:         definition.Schemas,
		ExpectedVersion: definition.Version,
	}
}

func (u *releaseTrace) Do(ctx context.Context, fn func(context.Context, ports.Tx) error) error {
	u.calls = append(u.calls, "transaction")
	return u.UnitOfWork.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		return fn(ctx, tracedReleaseTx{Tx: tx, trace: u})
	})
}

func (tx tracedReleaseTx) Taxonomy() taxonomy.Repository {
	return tracedTaxonomy{Repository: tx.Tx.Taxonomy(), trace: tx.trace}
}

func (tx tracedReleaseTx) Reference() reference.Repository {
	return tracedReference{Repository: tx.Tx.Reference(), trace: tx.trace}
}

func (r tracedTaxonomy) Lock(ctx context.Context) error {
	r.trace.calls = append(r.trace.calls, "lock")
	return r.Repository.Lock(ctx)
}

func (r tracedTaxonomy) Current(ctx context.Context) (taxonomy.Definition, error) {
	r.trace.calls = append(r.trace.calls, "current")
	return r.Repository.Current(ctx)
}

func (r tracedTaxonomy) LatestRelease(ctx context.Context) (*taxonomy.ReleaseRecord, error) {
	r.trace.calls = append(r.trace.calls, "latest")
	return r.Repository.LatestRelease(ctx)
}

func (r tracedTaxonomy) Save(ctx context.Context, d taxonomy.Definition, expected int64) error {
	r.trace.calls = append(r.trace.calls, "save")
	return r.Repository.Save(ctx, d, expected)
}

func (r tracedTaxonomy) RecordRelease(
	ctx context.Context,
	release taxonomy.Release,
	version int64,
	previous taxonomy.Definition,
) error {
	r.trace.calls = append(r.trace.calls, "record")
	return r.Repository.RecordRelease(ctx, release, version, previous)
}

func (r tracedTaxonomy) MarkRollback(ctx context.Context, release int64, version int64) error {
	r.trace.calls = append(r.trace.calls, "rollback")
	return r.Repository.MarkRollback(ctx, release, version)
}

func (r tracedTaxonomy) QueueRevalidation(ctx context.Context, version int64, categories []string) error {
	r.trace.calls = append(r.trace.calls, "queue")
	if r.trace.queueErr != nil {
		return r.trace.queueErr
	}
	return r.Repository.QueueRevalidation(ctx, version, categories)
}

func (r tracedReference) LockDictionary(ctx context.Context, code string) (*reference.Dictionary, error) {
	r.trace.calls = append(r.trace.calls, "lock:"+code)
	if r.trace.dictionaryErr != nil {
		return nil, r.trace.dictionaryErr
	}
	return r.Repository.LockDictionary(ctx, code)
}

func (r tracedReference) ConfirmedEntries(ctx context.Context, code string) ([]*reference.Entry, error) {
	r.trace.calls = append(r.trace.calls, "confirmed:"+code)
	return r.Repository.ConfirmedEntries(ctx, code)
}

func (r tracedReference) AllEntries(ctx context.Context, code string) ([]*reference.Entry, error) {
	r.trace.calls = append(r.trace.calls, "entries:"+code)
	if r.trace.closedEntries != nil {
		return r.trace.closedEntries, nil
	}
	return r.Repository.AllEntries(ctx, code)
}
