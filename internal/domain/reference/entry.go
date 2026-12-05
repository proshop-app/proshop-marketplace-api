// Package reference описывает словари, их записи и журнал изменений.
package reference

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Status — статус записи.
type Status string

// Source — откуда пришла запись или вариант.
type Source string

const (
	// StatusCandidate — запись встретилась, но не подтверждена; точное совпадение разрешается.
	StatusCandidate Status = "candidate"
	// StatusConfirmed — подтверждённая запись.
	StatusConfirmed Status = "confirmed"
	// StatusMerged — запись объединена и навсегда разрешается в MergedInto.
	StatusMerged Status = "merged"
	// StatusDeprecated — запись выведена из оборота; её ключи помнятся, совпадением не считаются.
	StatusDeprecated Status = "deprecated"
	// StatusRejected — кандидат отклонён; ключ помнится, повторный кандидат считается встречей.
	StatusRejected Status = "rejected"
)

// Источники пополнения первого этапа.
const (
	SourceSeed       Source = "seed"
	SourceOperator   Source = "operator"
	SourceCatalog    Source = "catalog"
	SourceShopImport Source = "shop_import"
)

// transitions — переходы статуса, доступные методу ChangeStatus; объединение — только MergeInto.
var transitions = map[Status][]Status{
	StatusCandidate: {StatusConfirmed, StatusRejected},
	StatusConfirmed: {StatusDeprecated},
}

// EntryState — плоский снимок записи. Поля без JSON-имени не входят в образы
// журнала: версия, ревизия, счётчик встреч и время правки меняются при
// каждом сохранении и не описывают содержимое записи.
type EntryState struct {
	ID            ids.UUID        `json:"id"`
	Dictionary    string          `json:"dictionary"`
	CanonicalName string          `json:"canonicalName"`
	CanonicalKey  string          `json:"canonicalKey"`
	Status        Status          `json:"status"`
	MergedInto    ids.UUID        `json:"mergedInto,omitempty"`
	Source        Source          `json:"source"`
	Metadata      json.RawMessage `json:"metadata"`
	Aliases       []AliasState    `json:"aliases"`
	CreatedAt     time.Time       `json:"createdAt"`
	Occurrences   int64           `json:"-"`
	Revision      int64           `json:"-"`
	Version       int64           `json:"-"`
	UpdatedAt     time.Time       `json:"-"`
}

// NewEntryInput — новая запись: каноническое имя становится её первым вариантом.
type NewEntryInput struct {
	Occurrences      int64
	ID               ids.UUID
	CanonicalAliasID ids.UUID
	Name             string
	Status           Status
	Source           Source
	Metadata         json.RawMessage
	Aliases          []AliasInput
}

// Origin — состояние записи на момент чтения: по нему репозиторий строит
// условное обновление, а сохранение — разницу вариантов.
type Origin struct {
	Status  Status
	Version int64
	Aliases []AliasState
}

// Entry — запись словаря. Меняется только своими методами; методы сообщают,
// изменилось ли содержимое, повтор — не изменение.
type Entry struct {
	state  EntryState
	origin Origin
}

// NewEntry заводит запись кандидатом или подтверждённой. Каноническое имя
// хранится и как вариант: одна уникальность ключей на весь словарь.
func NewEntry(dict *Dictionary, input NewEntryInput, now time.Time) (*Entry, error) {
	if input.Status != StatusCandidate && input.Status != StatusConfirmed {
		return nil, ErrTransition.WithMessage("новая запись — кандидат или подтверждённая")
	}
	name, key, err := dict.CanonicalSpelling(input.Name)
	if err != nil {
		return nil, err
	}
	metadata, err := CleanMetadata(input.Metadata)
	if err != nil {
		return nil, err
	}
	if input.Occurrences < 0 {
		return nil, ErrInvalid
	}
	if input.Occurrences == 0 {
		input.Occurrences = 1
	}
	now = moment(now)
	e := &Entry{state: EntryState{
		ID:            input.ID,
		Dictionary:    dict.Code(),
		CanonicalName: name,
		CanonicalKey:  key,
		Status:        input.Status,
		Source:        input.Source,
		Metadata:      metadata,
		Aliases: []AliasState{{
			ID:     input.CanonicalAliasID,
			Text:   name,
			Key:    key,
			Kind:   AliasSpelling,
			Source: input.Source,
		}},
		CreatedAt:   now,
		UpdatedAt:   now,
		Occurrences: input.Occurrences,
	}}
	for _, alias := range input.Aliases {
		if _, _, err := e.AddAlias(dict, alias, input.Source, now); err != nil {
			return nil, err
		}
	}
	return e, nil
}

// RestoreEntry поднимает запись из хранилища. Свободные поля приводятся к
// каноническому виду: jsonb переставляет ключи, а образ журнала сравнивается побайтно.
// Повреждённые метаданные сохраняются в исходном виде для диагностики потребителем.
func RestoreEntry(state EntryState) *Entry {
	state = cloneState(state)
	if metadata, err := canonicalJSON(state.Metadata); err == nil {
		state.Metadata = metadata
	}
	return &Entry{state: state, origin: Origin{
		Status:  state.Status,
		Version: state.Version,
		Aliases: slices.Clone(state.Aliases),
	}}
}

// RevivedEntry — запись, удалённая ревизией, восстанавливается из её образа как новая строка.
func RevivedEntry(image EntryState, now time.Time) *Entry {
	state := cloneState(image)
	state.Version = 0
	state.UpdatedAt = moment(now)
	return &Entry{state: state}
}

// State — снимок записи; варианты упорядочены по ключу.
func (e *Entry) State() EntryState { return cloneState(e.state) }

// Origin — исходное состояние для условного обновления.
func (e *Entry) Origin() Origin {
	origin := e.origin
	origin.Aliases = slices.Clone(e.origin.Aliases)
	return origin
}

// IsNew — записи ещё нет в хранилище.
func (e *Entry) IsNew() bool { return e.origin.Version == 0 }

// MarkSaved — сохранённое состояние становится исходным.
func (e *Entry) MarkSaved() {
	e.origin = Origin{Status: e.state.Status, Version: e.state.Version, Aliases: slices.Clone(e.state.Aliases)}
}

// ID — идентификатор записи.
func (e *Entry) ID() ids.UUID { return e.state.ID }

// Status — статус записи.
func (e *Entry) Status() Status { return e.state.Status }

// MergedInto — запись, в которую объединена эта; пусто — не объединена.
func (e *Entry) MergedInto() ids.UUID { return e.state.MergedInto }

// Revision — ревизия журнала, которая последней меняла запись; по ней If-Match.
func (e *Entry) Revision() int64 { return e.state.Revision }

// Resolvable — точное совпадение с ключом записи считается совпадением.
func (e *Entry) Resolvable() bool {
	return e.state.Status == StatusCandidate || e.state.Status == StatusConfirmed
}

// Touch отмечает сохранение ревизией журнала: версия растёт на единицу за сохранение.
func (e *Entry) Touch(revision int64, now time.Time) {
	e.state.Revision = revision
	e.Bump(now)
}

// Bump — сохранение без ревизии журнала, например счётчик встреч.
func (e *Entry) Bump(now time.Time) {
	e.state.Version = e.origin.Version + 1
	e.state.UpdatedAt = moment(now)
}

// Meet считает повторную встречу ключа: кандидат и отклонённый ключ не
// заводятся заново, очередь кандидатов ранжируется этим счётчиком.
func (e *Entry) Meet(now time.Time) {
	e.state.Occurrences++
	e.Bump(now)
}

// ChangeStatus — переход статуса: кандидат подтверждается или отклоняется,
// подтверждённая запись выводится из оборота. Повтор статуса — не изменение.
func (e *Entry) ChangeStatus(target Status, _ time.Time) (bool, error) {
	if e.state.Status == target {
		return false, nil
	}
	if !slices.Contains(transitions[e.state.Status], target) {
		message := "переход " + string(e.state.Status) + " → " + string(target) + " недопустим"
		return false, ErrTransition.WithMessage(message)
	}
	e.state.Status = target
	return true, nil
}

// Repoint переносит объединённую запись на нового выжившего: цепочки
// схлопываются при записи, и глубина разрешения не растёт.
func (e *Entry) Repoint(target ids.UUID) bool {
	if e.state.Status != StatusMerged || e.state.MergedInto == target {
		return false
	}
	e.state.MergedInto = target
	return true
}

// Revert возвращает записи содержимое образа журнала; версия продолжает расти.
func (e *Entry) Revert(image EntryState) bool {
	if SameContent(&e.state, &image) {
		return false
	}
	restored := cloneState(image)
	restored.Occurrences = e.state.Occurrences
	restored.Revision = e.state.Revision
	restored.Version = e.state.Version
	restored.UpdatedAt = e.state.UpdatedAt
	e.state = restored
	return true
}

func (e *Entry) editable() error {
	if e.state.Status == StatusCandidate || e.state.Status == StatusConfirmed {
		return nil
	}
	return ErrTransition.WithMessage("запись в статусе " + string(e.state.Status) + " не меняется")
}

// moment — время с точностью базы: образ из журнала и строка из базы совпадают.
func moment(t time.Time) time.Time {
	return t.UTC().Truncate(time.Microsecond)
}
