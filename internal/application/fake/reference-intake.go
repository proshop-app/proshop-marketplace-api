package fake

import (
	"context"

	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

type receiptKey struct {
	tenant    ids.TenantID
	requestID string
}

func (r references) CandidateReceipts(
	_ context.Context, tenant ids.TenantID, requestIDs []string,
) (map[string]reference.CandidateReceipt, error) {
	found := make(map[string]reference.CandidateReceipt, len(requestIDs))
	for _, id := range requestIDs {
		if receipt, ok := r.d.reference.receipts[receiptKey{tenant: tenant, requestID: id}]; ok {
			found[id] = receipt
		}
	}
	return found, nil
}

func (r references) SaveCandidateReceipts(
	_ context.Context, tenant ids.TenantID, receipts []reference.CandidateReceipt,
) error {
	for _, receipt := range receipts {
		key := receiptKey{tenant: tenant, requestID: receipt.RequestID}
		if _, exists := r.d.reference.receipts[key]; exists {
			return reference.ErrCandidateRequestConflict
		}
		r.d.reference.receipts[key] = receipt
	}
	return nil
}

func (r references) InsertCandidates(ctx context.Context, entries []*reference.Entry) error {
	return r.Save(ctx, entries, nil)
}

func (r references) ConfirmedKeys(ctx context.Context, dictionary string, keys []string) (map[string]bool, error) {
	owners, err := r.KeyOwners(ctx, dictionary, keys)
	if err != nil {
		return nil, err
	}
	result := make(map[string]bool, len(owners))
	for key, id := range owners {
		result[key] = r.d.reference.entries[id].Status == reference.StatusConfirmed
	}
	return result, nil
}
