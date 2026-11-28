package config

import "strings"

// Kafka — брокеры установки и параметры групп приёма.
type Kafka struct {
	Brokers     []string
	TopicPrefix string
	GroupID     string
	MaxAttempts int
	// Workers — воркеры основной и массовой групп вместе; полоса статусов заказов — отдельно.
	Workers     int
	BulkWorkers int
	// ReferenceTopic — имя топика catalog.reference.changed без префикса; топик заводит сервер установки.
	ReferenceTopic         string
	OfferStatusTopic       string
	ParticipantStatusTopic string
}

// kafkaCapacity проверяет раскладку воркеров приёма. Ёмкость пула приёма под
// воркеры проверяет сборка процесса (cmd): она знает размер полосы статусов заказов.
func (r *reader) kafkaCapacity(kafka Kafka) {
	if kafka.Workers < 2 {
		r.fail("KAFKA_WORKERS", "не меньше 2 для основной и массовой групп Kafka")
	}
	if kafka.BulkWorkers >= kafka.Workers {
		r.fail("KAFKA_BULK_WORKERS", "меньше KAFKA_WORKERS: основной группе нужен хотя бы один воркер")
	}
}

func (r *reader) kafka() Kafka {
	return Kafka{
		Brokers:                r.list("KAFKA_BROKERS"),
		TopicPrefix:            r.str("KAFKA_TOPIC_PREFIX", ""),
		GroupID:                r.str("KAFKA_GROUP_ID", "marketplace"),
		MaxAttempts:            r.positive("KAFKA_MAX_ATTEMPTS", 5),
		Workers:                r.positive("KAFKA_WORKERS", 8),
		BulkWorkers:            r.positive("KAFKA_BULK_WORKERS", 3),
		ReferenceTopic:         r.str("KAFKA_TOPIC_REFERENCE_CHANGED", "catalog.reference.changed"),
		OfferStatusTopic:       r.topic("KAFKA_TOPIC_OFFER_STATUS", "marketplace.offer.status"),
		ParticipantStatusTopic: r.topic("KAFKA_TOPIC_PARTICIPANT_STATUS", "marketplace.participant.status"),
	}
}

// FullTopic — имя топика установки: <prefix>.<имя>, без префикса — само имя.
func (k Kafka) FullTopic(name string) string {
	if k.TopicPrefix == "" {
		return name
	}
	return k.TopicPrefix + "." + name
}

// topic отличает отсутствие настройки от явно заданного пустого имени.
func (r *reader) topic(name, fallback string) string {
	value, ok := r.env(name)
	if !ok {
		return fallback
	}
	return strings.TrimSpace(value)
}
