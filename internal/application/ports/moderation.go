package ports

import "github.com/proshop-app/proshop-marketplace/internal/domain/moderation"

// ModerationMetrics отделяет наблюдение сценариев от библиотеки Prometheus.
type ModerationMetrics interface {
	Verdict(moderation.VerdictState)
	Decision(moderation.Action)
}
