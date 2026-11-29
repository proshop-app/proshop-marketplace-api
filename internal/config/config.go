// Package config читает окружение процесса и проверяет его на старте:
// без обязательной переменной процесс не поднимается, а не падает на первом
// запросе. Все ошибки окружения собираются в одно сообщение.
package config

import (
	"fmt"
	"strings"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
)

const (
	// minOperatorTokenLength — служебный токен оператора не короче 32 символов.
	minOperatorTokenLength = 32
	// maxConnections — потолок одного пула соединений с базой.
	maxConnections = 1000
)

// Config — настройки процесса маркетплейса.
type Config struct {
	Images     catalog.ImageStorageOrigin
	City       City
	Promotion  Promotion
	Moderation Moderation
	Identity   Identity
	HTTP       HTTP
	Database   Database
	Search     Search
	Synonyms   Synonyms
	Kafka      Kafka
	Outbox     Outbox
	Retention  Retention
	Operator   Operator
	Redis      Redis
	SmsRu      SmsRu
	Login      Login
	Platform   Platform
	Cart       Cart
	Checkout   Checkout
	Delivery   Delivery
	Settings   Settings
	Reference  Reference
	LogLevel   string
}

// Load читает полный конфиг сервиса.
func Load(env func(string) (string, bool)) (Config, error) {
	r := reader{env: env}

	cfg := Config{
		Images:     r.imageStorageOrigin(),
		City:       r.city(),
		Promotion:  r.promotion(),
		Identity:   r.identity(),
		HTTP:       r.http(),
		Database:   r.database(),
		Synonyms:   r.synonyms(),
		Search:     r.search(),
		Kafka:      r.kafka(),
		Outbox:     r.outbox(),
		Retention:  r.retention(),
		Operator:   r.operator(),
		Redis:      Redis{URL: r.redisURL()},
		SmsRu:      r.smsRu(),
		Login:      r.login(),
		Platform:   r.platform(),
		Cart:       Cart{TTL: r.duration("CART_TTL", 30*24*time.Hour)},
		Checkout:   r.checkout(),
		Delivery:   r.delivery(),
		Settings:   r.settings(),
		Reference:  r.reference(),
		Moderation: r.moderation(),
		LogLevel:   r.oneOf("LOG_LEVEL", "info", "debug", "info", "warn", "error"),
	}

	r.validateRuntime(cfg)
	return cfg, r.err()
}

func (r *reader) validateRuntime(cfg Config) {
	r.kafkaCapacity(cfg.Kafka)

	if token := cfg.Operator.Token; token != "" && len(token) < minOperatorTokenLength {
		r.fail("OPERATOR_TOKEN", fmt.Sprintf("не короче %d символов", minOperatorTokenLength))
	}
	if len(cfg.Search.Token) < minOperatorTokenLength {
		r.fail("SEARCH_MARKETPLACE_TOKEN", "не короче 32 символов")
	}
	if cfg.Search.Token != "" && (cfg.Search.Token == cfg.Operator.Token || cfg.Search.Token == cfg.Platform.Token) {
		r.fail("SEARCH_MARKETPLACE_TOKEN", "отдельный токен поискового сервиса")
	}

	if strings.TrimSpace(cfg.Kafka.GroupID) == "" {
		r.fail("KAFKA_GROUP_ID", "не может быть пустым")
	}
	if strings.TrimSpace(cfg.Kafka.ReferenceTopic) == "" {
		r.fail("KAFKA_TOPIC_REFERENCE_CHANGED", "не может быть пустым")
	}
	if strings.TrimSpace(cfg.Kafka.OfferStatusTopic) == "" {
		r.fail("KAFKA_TOPIC_OFFER_STATUS", "не может быть пустым")
	}
	if strings.TrimSpace(cfg.Kafka.ParticipantStatusTopic) == "" {
		r.fail("KAFKA_TOPIC_PARTICIPANT_STATUS", "не может быть пустым")
	}
	if cfg.Outbox.PerTenant > cfg.Outbox.Batch {
		r.fail("OUTBOX_PER_TENANT", "не больше OUTBOX_BATCH")
	}
	if cfg.Outbox.Batch > 200 {
		r.fail("OUTBOX_BATCH", "не больше 200: предел служебного API поиска")
	}
	if cfg.SmsRu.Mode == SmsRuLive && cfg.SmsRu.APIID == "" {
		r.fail("SMSRU_API_ID", "обязательна при SMSRU_MODE=live")
	}
	if token := cfg.Platform.Token; token != "" && len(token) < minOperatorTokenLength {
		r.fail("SERVICE_TOKEN_MARKETPLACE", fmt.Sprintf("не короче %d символов", minOperatorTokenLength))
	}

	r.validatePlatform(cfg.Platform)
	r.validatePromotion(cfg)
	r.validateReference(cfg)
	r.validateOperator(cfg.Operator)
	r.validateIdentityOperator(cfg)
}
