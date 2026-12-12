package http

import (
	"bufio"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"

	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
)

const (
	maxBatchSnapshotBody = 32 << 10
	maxBatchEntryBytes   = 8 << 20
	batchWriteBuffer     = 32 << 10
)

type batchSnapshotHeader struct {
	SchemaVersion int                            `json:"schemaVersion"`
	Dictionaries  []appreference.BatchDictionary `json:"dictionaries"`
}

type batchSnapshotEntry struct {
	Code  string            `json:"code"`
	Entry snapshotEntryJSON `json:"entry"`
}

type batchSnapshotEnd struct {
	NextCursor string `json:"nextCursor"`
}

type batchSnapshotWriter struct {
	response http.ResponseWriter
	request  *http.Request
	buffer   *bufio.Writer
	bytes    int
	started  bool
}

func (h *referenceHandlers) batchSnapshot(w http.ResponseWriter, r *http.Request) {
	var request appreference.BatchSnapshotRequest
	if err := httpkit.DecodeLimited(w, r, &request, maxBatchSnapshotBody); err != nil {
		writeError(w, r, err)
		return
	}
	stream := batchSnapshotWriter{response: w, request: r}
	stream.buffer = bufio.NewWriterSize(&stream, batchWriteBuffer)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")

	cursor, err := h.service.BatchSnapshot(r.Context(), request, &stream)
	if err == nil {
		err = stream.finish(cursor)
	}
	if err == nil {
		return
	}
	if !stream.started {
		writeError(w, r, err)
		return
	}
	// После начала передачи оставляем JSON незавершённым: клиент не применит страницу.
	httpkit.LoggerFrom(r.Context()).WarnContext(r.Context(), "оборвалась передача снимков справочников", slog.Any("error", err))
}

func (s *batchSnapshotWriter) Write(p []byte) (int, error) {
	s.started = true
	return s.response.Write(p)
}

func (s *batchSnapshotWriter) Begin(dictionaries []appreference.BatchDictionary) error {
	if _, err := s.buffer.WriteString("[\n"); err != nil {
		return err
	}
	return json.NewEncoder(s.buffer).Encode(batchSnapshotHeader{
		SchemaVersion: appreference.BatchSnapshotSchemaVersion,
		Dictionaries:  dictionaries,
	})
}

func (s *batchSnapshotWriter) Entry(code string, entry appreference.SnapshotEntryView) (bool, error) {
	raw, err := json.Marshal(batchSnapshotEntry{Code: code, Entry: snapshotEntry(s.request.Context(), entry)})
	if err != nil {
		return false, err
	}
	size := len(raw) + 2 // запятая и перевод строки
	if s.bytes > 0 && s.bytes+size > maxBatchEntryBytes {
		return false, nil
	}
	s.bytes += size
	if err := s.buffer.WriteByte(','); err != nil {
		return false, err
	}
	if _, err := s.buffer.Write(raw); err != nil {
		return false, err
	}
	return true, s.buffer.WriteByte('\n')
}

func (s *batchSnapshotWriter) finish(cursor string) error {
	if err := s.buffer.WriteByte(','); err != nil {
		return err
	}
	if err := json.NewEncoder(s.buffer).Encode(batchSnapshotEnd{NextCursor: cursor}); err != nil {
		return err
	}
	if _, err := s.buffer.WriteString("]\n"); err != nil {
		return err
	}
	return s.buffer.Flush()
}
