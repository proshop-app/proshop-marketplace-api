package config

import (
	"time"
	// В scratch нет системной базы IANA, поэтому календарь входит в бинарник.
	_ "time/tzdata"
)

// Promotion хранит настройки календаря и учёта маячков.
type Promotion struct {
	Location             *time.Location
	SearchRelevanceDepth int
	ServerAPIToken       string
	EventsPerMinute      int
	TickInterval         time.Duration
	// ConsoleURL — консоль с лицевым счётом; пусто — отправка заявок закрыта.
	ConsoleURL string
}

func (r *reader) promotion() Promotion {
	p := Promotion{
		EventsPerMinute: r.positive("PROMOTION_EVENTS_PER_MINUTE", 120),
		TickInterval:    r.duration("PROMOTION_TICK_INTERVAL", 15*time.Minute),
	}
	timezone := r.required("PROMOTION_TIMEZONE")
	p.SearchRelevanceDepth = r.positive("PROMOTION_SEARCH_RELEVANCE_DEPTH", 100)
	if r.str("CONSOLE_API_URL", "") != "" {
		p.ConsoleURL = r.httpURL("CONSOLE_API_URL")
	}
	p.ServerAPIToken = r.str("SERVER_API_TOKEN", "")
	location, err := time.LoadLocation(timezone)
	if err != nil || timezone == "" || timezone == "Local" {
		r.fail("PROMOTION_TIMEZONE", "нужен явный часовой пояс IANA")
	} else {
		p.Location = location
	}
	if p.SearchRelevanceDepth < 10 || p.SearchRelevanceDepth > 100 {
		r.fail("PROMOTION_SEARCH_RELEVANCE_DEPTH", "от 10 до 100")
	}
	return p
}

func (r *reader) validatePromotion(c Config) {
	token := c.Promotion.ServerAPIToken
	if token == "" {
		return
	}
	if len(token) < max(minOperatorTokenLength, len(c.Operator.Token)) {
		r.fail("SERVER_API_TOKEN", "не короче OPERATOR_TOKEN и 32 символов")
	}
	others := []string{
		c.Operator.Token,
		c.Platform.Token,
		c.Search.Token,
		c.Search.CandidatesToken,
		c.Reference.ReadToken,
		c.Identity.Secret,
		c.Identity.OperatorSecret,
	}
	for _, other := range others {
		if token == other {
			r.fail("SERVER_API_TOKEN", "должен отличаться от остальных служебных токенов")
		}
	}
}
