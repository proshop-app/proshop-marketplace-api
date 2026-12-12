package httpkit

import (
	"context"
	"log/slog"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type diagnosticBudget interface {
	TakeLogSlot() bool
}

// LogSellerReadFailures пишет ошибки чтения продавцов в пределах общего лимита журнала.
func LogSellerReadFailures(
	ctx context.Context,
	failures map[ids.TenantID]error,
	diagnostics diagnosticBudget,
) {
	for tenant, err := range failures {
		if !diagnostics.TakeLogSlot() {
			return
		}
		LoggerFrom(ctx).ErrorContext(
			ctx,
			"не удалось прочитать продавца",
			slog.String("tenantId", string(tenant)),
			slog.Any("error", err),
		)
	}
}
