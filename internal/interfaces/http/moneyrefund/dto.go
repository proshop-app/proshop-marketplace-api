package moneyrefund

import (
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type moneyRefundRetryJSON struct {
	CommandID       ids.UUID `json:"commandId"`
	ExpectedVersion int64    `json:"expectedVersion"`
}
