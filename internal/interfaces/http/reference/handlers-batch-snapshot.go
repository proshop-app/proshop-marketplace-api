package reference

import (
	"bufio"
	"log/slog"
	"net/http"

	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func (h *Handlers) batchSnapshot(w http.ResponseWriter, r *http.Request) {
	var request appreference.BatchSnapshotRequest
	if err := httpkit.DecodeLimited(w, r, &request, maxBatchSnapshotBody); err != nil {
		httpkit.WriteError(w, r, err)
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
		httpkit.WriteError(w, r, err)
		return
	}
	// После начала передачи оставляем JSON незавершённым: клиент не применит страницу.
	httpkit.LoggerFrom(r.Context()).WarnContext(
		r.Context(),
		"оборвалась передача снимков справочников",
		slog.Any("error", err),
	)
}
