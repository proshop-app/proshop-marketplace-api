package reference

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

const (
	candidateIntakeLimit  = 200
	candidateIntakeRate   = 30
	candidateIntakeWindow = time.Minute
)

var candidateRequestIDPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// CandidateIntake принимает заявки от сервера магазинов в общий реестр.
type CandidateIntake struct {
	service *Service
	limiter ports.RateLimiter
}

// CandidateRequest — заявка с написанием и ключом нормализатора v1.
type CandidateRequest struct {
	RequestID string `json:"requestId"`
	Key       string `json:"key"`
	Name      string `json:"name"`
}

// CandidateResult — долговечная квитанция по заявке.
type CandidateResult struct {
	RequestID   string   `json:"requestId"`
	CandidateID ids.UUID `json:"candidateId"`
}

type shopImportMetadata struct {
	TenantID ids.TenantID `json:"tenantId"`
}

// NewCandidateIntake подключает общий реестр и лимит частоты по магазину.
func NewCandidateIntake(service *Service, limiter ports.RateLimiter) *CandidateIntake {
	return &CandidateIntake{service: service, limiter: limiter}
}

// SubmitBrands возвращает квитанции после фиксации всей пачки.
func (s *CandidateIntake) SubmitBrands(
	ctx context.Context, tenantID ids.TenantID, items []CandidateRequest,
) ([]CandidateResult, error) {
	requestIDs, err := candidateRequestIDs(items)
	if err != nil {
		return nil, err
	}
	allowed, _, err := s.limiter.Allow(
		ctx,
		"reference:brand-candidates:"+string(tenantID),
		candidateIntakeRate,
		candidateIntakeWindow,
	)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, reference.ErrCandidateRate
	}

	results := make([]CandidateResult, len(items))
	err = s.service.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		// Служебный токен представляет сервер установки. Доступен только действующий магазин её реестра.
		tenant, err := tx.Registry().Get(ctx, tenantID)
		if err != nil {
			return err
		}
		if tenant.Status() != participant.TenantActive {
			return reference.ErrCandidateTenantForbidden
		}
		store := func(ctx context.Context, m *session) error {
			return s.storeRequests(ctx, m, tenantID, items, requestIDs, results)
		}
		_, err = s.service.mutateInTransaction(ctx, tx, reference.BrandDictionary, store)
		return err
	})
	if err != nil {
		return nil, err
	}
	return results, nil
}

func (s *CandidateIntake) storeRequests(
	ctx context.Context,
	m *session,
	tenant ids.TenantID,
	items []CandidateRequest,
	requestIDs []string,
	results []CandidateResult,
) error {
	previous, err := m.repo.CandidateReceipts(ctx, tenant, requestIDs)
	if err != nil {
		return err
	}
	pending := make([]int, 0, len(items))
	keys := make([]string, 0, 2*len(items))
	for i, item := range items {
		results[i].RequestID = item.RequestID
		_, nameKey, err := m.dict.CanonicalSpelling(item.Name)
		if err != nil {
			return err
		}
		if receipt, found := previous[item.RequestID]; found {
			if receipt.Key != item.Key {
				return reference.ErrCandidateRequestConflict
			}
			results[i].CandidateID = receipt.EntryID
			continue
		}
		if item.RequestID != brandRequestID(tenant, item.Key) {
			return reference.ErrInvalid.WithMessage("requestId не соответствует магазину и ключу бренда")
		}
		pending = append(pending, i)
		keys = append(keys, item.Key)
		if nameKey != item.Key {
			keys = append(keys, nameKey)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	owners, err := m.repo.KeyOwners(ctx, m.dict.Code(), keys)
	if err != nil {
		return err
	}
	return s.resolveRequests(ctx, m, tenant, items, pending, owners, results)
}

func (s *CandidateIntake) resolveRequests(
	ctx context.Context,
	m *session,
	tenant ids.TenantID,
	items []CandidateRequest,
	pending []int,
	owners map[string]ids.UUID,
	results []CandidateResult,
) error {
	metadata, err := json.Marshal(shopImportMetadata{TenantID: tenant})
	if err != nil {
		return err
	}
	meta := reference.Meta{Source: reference.SourceShopImport}
	draft := reference.NewDraft(m.dict.Code())
	var primary ids.UUID
	receipts := make([]reference.CandidateReceipt, 0, len(pending))
	for _, i := range pending {
		item := items[i]
		nameKey := reference.Key(item.Name)
		owner := owners[item.Key]
		if item.Key != nameKey && (owner == "" || owner != owners[nameKey]) {
			return reference.ErrInvalid.WithMessage("key не соответствует написанию или его канону")
		}
		if owner == "" {
			entry, err := s.service.newCandidate(m, item.Name, meta.Source, 0, metadata)
			if err != nil {
				return err
			}
			draft.Track(entry)
			owner = entry.ID()
			owners[item.Key] = owner
			if primary == "" {
				primary = owner
			}
		}
		results[i].CandidateID = owner
		receipts = append(receipts, reference.CandidateReceipt{
			RequestID: item.RequestID,
			Key:       item.Key,
			EntryID:   owner,
		})
	}
	if err := m.recordCandidates(ctx, draft, primary, meta); err != nil {
		return err
	}
	return m.repo.SaveCandidateReceipts(ctx, tenant, receipts)
}

func (m *session) recordCandidates(
	ctx context.Context, draft *reference.Draft, primary ids.UUID, meta reference.Meta,
) error {
	_, err := m.recordChange(ctx, draft, reference.ChangeCreated, primary, meta, 0, true)
	return err
}

func candidateRequestIDs(items []CandidateRequest) ([]string, error) {
	if len(items) < 1 || len(items) > candidateIntakeLimit {
		return nil, reference.ErrInvalid.WithMessage("в пачке должно быть от 1 до 200 заявок")
	}
	seen := make(map[string]bool, len(items))
	ids := make([]string, 0, len(items))
	for _, item := range items {
		if seen[item.RequestID] || !candidateRequestIDPattern.MatchString(item.RequestID) {
			return nil, reference.ErrInvalid.WithMessage("requestId должен быть уникальным SHA-256 в строчном hex")
		}
		if item.Name == "" || !norm.NFC.IsNormalString(item.Name) || reference.Collapse(item.Name) != item.Name ||
			item.Key == "" || reference.Key(item.Key) != item.Key {
			return nil, reference.ErrInvalid.WithMessage("key и name должны быть непустыми и нормализованными")
		}
		seen[item.RequestID] = true
		ids = append(ids, item.RequestID)
	}
	return ids, nil
}

func brandRequestID(tenant ids.TenantID, key string) string {
	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	encoder.SetEscapeHTML(false)
	// JSON.stringify на сервере не добавляет перевод строки.
	_ = encoder.Encode([2]string{string(tenant), key})
	digest := sha256.Sum256(bytes.TrimSuffix(body.Bytes(), []byte("\n")))
	return hex.EncodeToString(digest[:])
}
