package reference

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// AliasKind — вид варианта написания.
type AliasKind string

// Виды вариантов написания.
const (
	AliasSpelling     AliasKind = "spelling"
	AliasTranslit     AliasKind = "translit"
	AliasAbbreviation AliasKind = "abbreviation"
	AliasFormer       AliasKind = "former"
	AliasLocale       AliasKind = "locale"
)

const maxAliasWeight = 100

var localePattern = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})?$`)

// AliasState — вариант написания записи; ключ уникален в пределах словаря.
type AliasState struct {
	ID     ids.UUID  `json:"id"`
	Text   string    `json:"text"`
	Key    string    `json:"key"`
	Kind   AliasKind `json:"kind"`
	Locale string    `json:"locale,omitempty"`
	Source Source    `json:"source"`
	Weight int16     `json:"weight"`
}

// AliasInput — новый вариант написания.
type AliasInput struct {
	ID     ids.UUID
	Text   string
	Kind   AliasKind
	Locale string
	Weight int16
}

// Keys — ключи всех вариантов записи.
func (e *Entry) Keys() []string {
	keys := make([]string, 0, len(e.state.Aliases))
	for _, alias := range e.state.Aliases {
		keys = append(keys, alias.Key)
	}
	return keys
}

// Alias — вариант записи по ключу.
func (e *Entry) Alias(key string) (AliasState, bool) {
	for _, alias := range e.state.Aliases {
		if alias.Key == key {
			return alias, true
		}
	}
	return AliasState{}, false
}

// Rename меняет каноническое имя. Новый ключ становится вариантом записи,
// прежний вариант остаётся: старое написание продолжает разрешаться.
func (e *Entry) Rename(dict *Dictionary, name string, aliasID ids.UUID, now time.Time) (bool, error) {
	if err := e.editable(); err != nil {
		return false, err
	}
	clean, key, err := dict.CanonicalSpelling(name)
	if err != nil {
		return false, err
	}
	if clean == e.state.CanonicalName {
		return false, nil
	}
	if _, ok := e.Alias(key); !ok {
		spelling := AliasInput{ID: aliasID, Text: clean, Kind: AliasSpelling}
		if _, _, err := e.AddAlias(dict, spelling, SourceOperator, now); err != nil {
			return false, err
		}
	}
	e.state.CanonicalName = clean
	e.state.CanonicalKey = key
	return true, nil
}

// AddAlias добавляет вариант. Тот же ключ у этой записи — повтор, вариант не
// меняется; занятость ключа другой записью проверяет сценарий по хранилищу.
func (e *Entry) AddAlias(dict *Dictionary, input AliasInput, source Source, _ time.Time) (AliasState, bool, error) {
	if err := e.editable(); err != nil {
		return AliasState{}, false, err
	}
	text, key, err := dict.Spelling(input.Text)
	if err != nil {
		return AliasState{}, false, err
	}
	if existing, ok := e.Alias(key); ok {
		return existing, false, nil
	}
	kind := input.Kind
	if kind == "" {
		kind = AliasSpelling
	}
	if !dict.AllowsKind(kind) {
		return AliasState{}, false, ErrInvalid.WithMessage("словарь не принимает вариант вида " + string(kind))
	}
	if input.Locale != "" && !localePattern.MatchString(input.Locale) {
		return AliasState{}, false, ErrInvalid.WithMessage("locale — код языка BCP 47")
	}
	if input.Weight < 0 || input.Weight > maxAliasWeight {
		return AliasState{}, false, ErrInvalid.WithMessage("вес варианта — от 0 до 100")
	}
	if len(e.state.Aliases) >= dict.Limits().MaxAliases {
		return AliasState{}, false, ErrLimit.WithMessage(
			"у записи не больше " + strconv.Itoa(dict.Limits().MaxAliases) + " вариантов",
		)
	}
	alias := AliasState{
		ID:     input.ID,
		Text:   text,
		Key:    key,
		Kind:   kind,
		Locale: input.Locale,
		Source: source,
		Weight: input.Weight,
	}
	e.state.Aliases = sortedAliases(append(e.state.Aliases, alias))
	return alias, true, nil
}

// RemoveAlias удаляет вариант. Вариант канонического имени удаляется только
// переименованием: иначе запись перестала бы разрешаться своим именем.
func (e *Entry) RemoveAlias(id ids.UUID, _ time.Time) (AliasState, error) {
	if err := e.editable(); err != nil {
		return AliasState{}, err
	}
	for i, alias := range e.state.Aliases {
		if alias.ID != id {
			continue
		}
		if alias.Key == e.state.CanonicalKey {
			return AliasState{}, ErrCanonicalAlias
		}
		e.state.Aliases = slices.Delete(slices.Clone(e.state.Aliases), i, i+1)
		return alias, nil
	}
	return AliasState{}, ErrAliasNotFound
}

// MergeInto объединяет запись в target: варианты переходят к выжившей записи
// с теми же id, эта запись получает merged и навсегда разрешается в target.
func (e *Entry) MergeInto(dict *Dictionary, target *Entry, _ time.Time) (bool, error) {
	if e.state.Status == StatusMerged && e.state.MergedInto == target.ID() {
		return false, nil
	}
	shopCandidate := dict.Code() == BrandDictionary && e.state.Source == SourceShopImport &&
		e.state.Status == StatusCandidate
	if e.ID() == target.ID() || target.state.Status != StatusConfirmed ||
		(e.state.Status != StatusConfirmed && !shopCandidate) {
		return false, ErrMergeTarget
	}
	if len(e.state.Aliases)+len(target.state.Aliases) > dict.Limits().MaxAliases {
		return false, ErrLimit.WithMessage(
			"после объединения у записи больше " + strconv.Itoa(dict.Limits().MaxAliases) + " вариантов",
		)
	}
	target.state.Aliases = sortedAliases(append(target.state.Aliases, e.state.Aliases...))
	e.state.Aliases = []AliasState{}
	e.state.Status = StatusMerged
	e.state.MergedInto = target.ID()
	return true, nil
}

func sortedAliases(aliases []AliasState) []AliasState {
	sort.Slice(aliases, func(i, j int) bool { return aliases[i].Key < aliases[j].Key })
	return aliases
}
