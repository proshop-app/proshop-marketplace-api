package returns

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/delivery"
	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type resolveReturnJSON struct {
	Outcome string `json:"outcome"`
	Comment string `json:"comment"`
}

type returnCarriersJSON struct {
	ReturnCarriers []delivery.Carrier `json:"returnCarriers"`
}

type returnSummaryJSON struct {
	MoneyRefund *moneyrefund.Public `json:"moneyRefund,omitempty"`
	returns.Address
	PurchaseID     ids.UUID               `json:"purchaseId"`
	Items          []returns.SnapshotItem `json:"items"`
	Reason         string                 `json:"reason"`
	OrderID        string                 `json:"orderId"`
	OrderNumber    string                 `json:"orderNumber,omitempty"`
	Status         string                 `json:"status"`
	Revision       int64                  `json:"revision"`
	RequestedAt    time.Time              `json:"requestedAt"`
	DeadlineAt     time.Time              `json:"deadlineAt"`
	CompletedAt    *time.Time             `json:"completedAt,omitempty"`
	Decision       *returns.Decision      `json:"decision,omitempty"`
	Dispute        *returns.Dispute       `json:"dispute,omitempty"`
	Comment        string                 `json:"comment,omitempty"`
	PhotoIDs       []ids.UUID             `json:"photoIds,omitempty"`
	ShipmentStatus string                 `json:"shipmentStatus,omitempty"`
}

type returnPageJSON struct {
	Items      []returnSummaryJSON `json:"items"`
	NextCursor string              `json:"nextCursor,omitempty"`
}

type returnGroupJSON struct {
	TenantID ids.TenantID         `json:"tenantId"`
	ID       ids.UUID             `json:"id"`
	Return   *returns.Record      `json:"return,omitempty"`
	Error    *httpkit.ErrorDetail `json:"error,omitempty"`
}

type returnSubmissionJSON struct {
	Groups []returnGroupJSON `json:"groups"`
}
