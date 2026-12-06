package reference

import (
	"context"
	"encoding/base64"
	"encoding/json"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
)

const (
	// BatchSnapshotSchemaVersion — версия пакетного снимка.
	BatchSnapshotSchemaVersion = 1
	maxBatchDictionaries       = 128
	batchSnapshotPageSize      = 8192
	maxBatchCursor             = 24 << 10
)

// BatchDictionaryRequest — известная клиенту ревизия или запрос полного списка.
type BatchDictionaryRequest struct {
	Code     string `json:"code"`
	Revision *int64 `json:"revision,omitempty"`
}

// BatchSnapshotRequest содержит выбор словарей или курсор продолжения.
type BatchSnapshotRequest struct {
	Dictionaries []BatchDictionaryRequest `json:"dictionaries,omitempty"`
	Cursor       string                   `json:"cursor,omitempty"`
}

// BatchDictionary — заголовок словаря на закреплённой ревизии.
type BatchDictionary struct {
	Code      string         `json:"code"`
	Kind      reference.Kind `json:"kind"`
	Revision  int64          `json:"revision"`
	Unchanged bool           `json:"unchanged"`
}

type batchSnapshotCursor struct {
	Dictionaries []BatchDictionary `json:"d"`
	After        int64             `json:"p"`
}

// BatchSnapshotSink принимает заголовки и по одной записи. false из Entry
// оставляет запись на следующую страницу, например при превышении лимита байтов.
type BatchSnapshotSink interface {
	Begin([]BatchDictionary) error
	Entry(string, SnapshotEntryView) (bool, error)
}

// BatchSnapshot передаёт одну общую страницу подтверждённых записей.
func (s *Service) BatchSnapshot(ctx context.Context, req BatchSnapshotRequest, sink BatchSnapshotSink) (string, error) {
	cursor, codes, err := parseBatchSnapshotRequest(req)
	if err != nil {
		return "", err
	}
	var next string
	err = s.uow.Do(ctx, func(ctx context.Context, tx ports.Tx) error {
		repo := tx.Reference()
		heads, err := repo.SnapshotHeads(ctx, codes)
		if err != nil {
			return err
		}
		page, err := pinBatchSnapshot(req, cursor, heads, codes)
		if err != nil {
			return err
		}
		next, err = streamBatchSnapshot(ctx, repo, page, sink)
		return err
	})
	return next, err
}

func parseBatchSnapshotRequest(req BatchSnapshotRequest) (batchSnapshotCursor, []string, error) {
	var cursor batchSnapshotCursor
	var codes []string
	if req.Cursor == "" {
		for _, dict := range req.Dictionaries {
			if dict.Revision != nil && *dict.Revision < 0 {
				return cursor, nil, reference.ErrInvalid
			}
			codes = append(codes, dict.Code)
		}
	} else {
		if req.Dictionaries != nil || len(req.Cursor) > maxBatchCursor {
			return cursor, nil, reference.ErrInvalid
		}
		raw, err := base64.RawURLEncoding.DecodeString(req.Cursor)
		if err != nil || json.Unmarshal(raw, &cursor) != nil || cursor.After < 1 {
			return cursor, nil, reference.ErrInvalid
		}
		for _, dict := range cursor.Dictionaries {
			if dict.Revision < 0 {
				return cursor, nil, reference.ErrInvalid
			}
			codes = append(codes, dict.Code)
		}
	}
	return cursor, codes, validateBatchCodes(codes)
}

func validateBatchCodes(codes []string) error {
	if len(codes) == 0 || len(codes) > maxBatchDictionaries {
		return reference.ErrInvalid
	}
	seen := make(map[string]bool, len(codes))
	for _, code := range codes {
		if !reference.ValidCode(code) || seen[code] {
			return reference.ErrInvalid
		}
		seen[code] = true
	}
	return nil
}

func pinBatchSnapshot(
	req BatchSnapshotRequest,
	page batchSnapshotCursor,
	heads map[string]reference.SnapshotHead,
	codes []string,
) (batchSnapshotCursor, error) {
	if len(heads) != len(codes) {
		return page, reference.ErrDictionaryNotFound
	}
	if req.Cursor != "" {
		for _, dict := range page.Dictionaries {
			head := heads[dict.Code]
			if dict.Revision > head.Revision || dict.Kind != head.Kind {
				return page, reference.ErrInvalid
			}
		}
		return page, nil
	}
	for _, dict := range req.Dictionaries {
		head := heads[dict.Code]
		page.Dictionaries = append(page.Dictionaries, BatchDictionary{
			Code:      dict.Code,
			Kind:      head.Kind,
			Revision:  head.Revision,
			Unchanged: dict.Revision != nil && *dict.Revision == head.Revision,
		})
	}
	return page, nil
}

func streamBatchSnapshot(
	ctx context.Context,
	repo reference.Repository,
	page batchSnapshotCursor,
	sink BatchSnapshotSink,
) (string, error) {
	if err := sink.Begin(page.Dictionaries); err != nil {
		return "", err
	}
	revisions := make(map[string]int64)
	for _, dict := range page.Dictionaries {
		if !dict.Unchanged && dict.Revision > 0 {
			revisions[dict.Code] = dict.Revision
		}
	}
	if len(revisions) == 0 {
		return "", nil
	}
	var count int
	var more bool
	visit := func(code string, row reference.SnapshotRow) (bool, error) {
		if count == batchSnapshotPageSize {
			more = true
			return false, nil
		}
		written, err := sink.Entry(code, snapshotEntryView(*row.State))
		if !written || err != nil {
			more = !written
			return false, err
		}
		count++
		page.After = row.Position
		return true, nil
	}
	err := repo.BatchSnapshotEntries(ctx, revisions, page.After, batchSnapshotPageSize+1, visit)
	if err != nil || !more {
		return "", err
	}
	raw, err := json.Marshal(page)
	return base64.RawURLEncoding.EncodeToString(raw), err
}
