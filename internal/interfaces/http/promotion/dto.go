package promotion

import (
	"encoding/json"

	"github.com/proshop-app/proshop-marketplace/internal/domain/promotion"
)

type promotionDecisionInput struct {
	Refund          promotionRefundJSON  `json:"refund"`
	Action          promotion.Action     `json:"action"`
	ExpectedVersion int64                `json:"expectedVersion"`
	Note            string               `json:"note"`
	ERID            string               `json:"erid"`
	Payment         promotionPaymentJSON `json:"payment"`
}

type promotionPatch struct {
	ExpectedVersion int64           `json:"expectedVersion"`
	Changes         json.RawMessage `json:"changes"`
}
