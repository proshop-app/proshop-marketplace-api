package reference

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

// writeEntry отдаёт запись с её ревизией в ETag: её клиент возвращает в If-Match.
func writeEntry(w http.ResponseWriter, status int, body entryResponse) {
	w.Header().Set("ETag", `"`+strconv.FormatInt(body.Entry.Revision, 10)+`"`)
	w.Header().Set("Cache-Control", "no-store")
	httpkit.WriteJSON(w, status, body)
}

// revisionOf — ревизия записи из If-Match: "12", W/"12" или 12.
func revisionOf(r *http.Request) (int64, error) {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	if raw == "" {
		return 0, ErrIfMatchRequired
	}
	raw = strings.Trim(strings.TrimPrefix(raw, "W/"), `"`)
	revision, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || revision < 1 {
		return 0, ErrIfMatchRequired.WithMessage("If-Match — ревизия записи из ETag")
	}
	return revision, nil
}
