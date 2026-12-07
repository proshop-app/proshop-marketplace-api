package participant

import (
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// CardLogo — ключ логотипа в постмодерации.
	CardLogo = "logo"

	// CardCover — ключ обложки шапки в постмодерации.
	CardCover = "cover"

	// ActionCardHide — запись журнала о скрытии пункта карточки.
	ActionCardHide = "card_hide"

	// ActionCardShow — запись журнала о восстановлении пункта карточки.
	ActionCardShow = "card_show"

	// ActorSystem — автоматическое решение при изменении скрытого значения.
	ActorSystem = "system"
)

// Returns — условия возврата в снимке настроек.
type Returns struct {
	Days     int    `json:"days"`
	Shipping string `json:"shipping"`
	How      string `json:"how"`
}

// Profile — профиль принадлежит серверу, маркетплейс хранит его снимок.
// Logo — широкий логотип шапки, Mark — квадратный знак плитки; постмодерация CardLogo скрывает оба.
type Profile struct {
	Name  string  `json:"name"`
	Logo  *string `json:"logo"`
	Mark  *string `json:"mark"`
	Cover *string `json:"cover"`
}

// CardReadiness — серверный чеклист без повторного вычисления на площадке.
type CardReadiness struct {
	Ready   bool     `json:"ready"`
	Missing []string `json:"missing"`
}

// CardHidden — основание скрытия, доступное магазину до исправления поля.
type CardHidden struct {
	Key    string    `json:"key"`
	Reason string    `json:"reason"`
	At     time.Time `json:"at"`
}

// StoreCard — хранит исходные значения отдельно от операторского скрытия.
type StoreCard struct {
	Profile   Profile       `json:"profile"`
	Readiness CardReadiness `json:"card"`
	Returns   *Returns      `json:"returns"`
	Hidden    []CardHidden  `json:"hidden"`
}

// Clone отделяет изменяемые списки от снимка агрегата.
func (c StoreCard) Clone() StoreCard {
	c.Profile.Logo = cloneString(c.Profile.Logo)
	c.Profile.Mark = cloneString(c.Profile.Mark)
	c.Profile.Cover = cloneString(c.Profile.Cover)
	c.Readiness.Missing = slices.Clone(c.Readiness.Missing)
	if c.Returns != nil {
		value := *c.Returns
		c.Returns = &value
	}
	c.Hidden = slices.Clone(c.Hidden)
	return c
}

// ApplyStoreCard доверяет серверному чеклисту: повторный расчёт создал бы два источника истины.
func (p *Participant) ApplyStoreCard(
	profile Profile,
	card CardReadiness,
	returns *Returns,
	now time.Time,
) (bool, error) {
	if name, err := normalizeName(profile.Name); err == nil {
		profile.Name = name
	} else {
		profile.Name = p.Name()
	}
	next := StoreCard{
		Profile: profile,

		Readiness: card,
		Returns:   returns,
		Hidden:    p.state.StoreCard.Hidden,
	}
	next = next.Clone()
	next.Hidden = slices.DeleteFunc(next.Hidden, func(h CardHidden) bool {
		return p.state.StoreCard.Profile.fieldChanged(h.Key, profile)
	})
	changed := !reflect.DeepEqual(next, p.state.StoreCard)
	renamed, err := p.Rename(profile.Name, now)
	if err != nil {
		return false, err
	}
	changed = changed || renamed
	if changed {
		p.state.StoreCard = next
		p.touch(now)
	}
	return changed, nil
}

// CardReady не пересчитывает серверный чеклист.
func (p *Participant) CardReady() bool { return p.state.StoreCard.Readiness.Ready }

// HideCard не меняет готовность: скрытие и заполненность независимы.
func (p *Participant) HideCard(key, reason string, now time.Time) (bool, error) {
	if key != CardLogo && key != CardCover {
		return false, ErrInvalidCardKey
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || utf8.RuneCountInString(reason) > 2000 {
		return false, ErrInvalidNote
	}
	for i, h := range p.state.StoreCard.Hidden {
		if h.Key != key {
			continue
		}
		if h.Reason == reason {
			return false, nil
		}
		p.state.StoreCard.Hidden[i] = CardHidden{Key: key, Reason: reason, At: now.UTC()}
		p.touch(now)
		return true, nil
	}
	p.state.StoreCard.Hidden = append(p.state.StoreCard.Hidden, CardHidden{Key: key, Reason: reason, At: now.UTC()})
	p.touch(now)
	return true, nil
}

// ShowCard снимает запрет без изменения исходного значения.
func (p *Participant) ShowCard(key string, now time.Time) (bool, error) {
	if key != CardLogo && key != CardCover {
		return false, ErrInvalidCardKey
	}
	before := len(p.state.StoreCard.Hidden)
	p.state.StoreCard.Hidden = slices.DeleteFunc(p.state.StoreCard.Hidden, func(h CardHidden) bool {
		return h.Key == key
	})
	changed := before != len(p.state.StoreCard.Hidden)
	if changed {
		p.touch(now)
	}
	return changed, nil
}

// PublicProfile применяет скрытие перед выдачей покупателю.
func (p *Participant) PublicProfile() Profile {
	profile := p.state.StoreCard.Clone().Profile
	for _, h := range p.state.StoreCard.Hidden {
		switch h.Key {
		case CardLogo:
			profile.Logo, profile.Mark = nil, nil
		case CardCover:
			profile.Cover = nil
		}
	}
	return profile
}

// FieldValue — исходное значение для журнала постмодерации.
func (p Profile) FieldValue(key string) string {
	var value *string
	switch key {
	case CardLogo:
		value = p.Logo
	case CardCover:
		value = p.Cover
	}
	if value == nil {
		return ""
	}
	return *value
}

// fieldChanged снимает скрытие только у изменившегося поля.
func (p Profile) fieldChanged(key string, next Profile) bool {
	switch key {
	case CardLogo:
		return !reflect.DeepEqual(p.Logo, next.Logo) || !reflect.DeepEqual(p.Mark, next.Mark)
	case CardCover:
		return !reflect.DeepEqual(p.Cover, next.Cover)
	default:
		return false
	}
}

func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}
