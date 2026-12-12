package returns

import (
	appreturns "github.com/proshop-app/proshop-marketplace/internal/application/returns"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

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

func submissionJSON(results []appreturns.GroupResult) returnSubmissionJSON {
	groups := make([]returnGroupJSON, 0, len(results))
	for _, result := range results {
		group := returnGroupJSON{
			TenantID: result.TenantID,
			ID:       result.ID,
			Return:   result.Return,
		}
		if result.Err != nil {
			detail := httpkit.PublicError(result.Err)
			group.Error = &detail
		}
		groups = append(groups, group)
	}
	return returnSubmissionJSON{Groups: groups}
}
