package http

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/domain/moneyrefund"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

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

func returnPageView(page returns.Page) returnPageJSON {
	items := make([]returnSummaryJSON, 0, len(page.Items))
	for _, record := range page.Items {
		items = append(items, returnSummaryView(record))
	}
	return returnPageJSON{
		Items:      items,
		NextCursor: page.NextCursor,
	}
}

func returnSummaryView(record returns.Record) returnSummaryJSON {
	item := returnSummaryJSON{
		Address:     record.Address,
		PurchaseID:  record.PurchaseID,
		Items:       record.Items,
		Reason:      record.Reason,
		OrderID:     record.OrderID,
		OrderNumber: record.OrderNumber,
		Status:      record.Status,
		Revision:    record.Revision,
		RequestedAt: record.RequestedAt,
		DeadlineAt:  record.DeadlineAt,
		CompletedAt: record.CompletedAt,
		Decision:    record.Decision,
		Dispute:     record.Dispute,
		Comment:     record.Comment,
		PhotoIDs:    record.PhotoIDs,
	}
	if record.MoneyRefund != nil {
		item.MoneyRefund = &record.MoneyRefund.Public
	}
	if record.Shipment != nil {
		item.ShipmentStatus = record.Shipment.Status
	}
	return item
}
