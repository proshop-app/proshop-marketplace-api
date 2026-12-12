package participant

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

// writeShopJSON разрешает публичный кэш с проверкой актуальности готовой сводки.
func writeShopJSON(w http.ResponseWriter, r *http.Request, result any) {
	raw, err := json.Marshal(result)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	etag := fmt.Sprintf(`"%x"`, sha256.Sum256(raw))
	if httpkit.PublicCached(w, r, etag) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(raw, '\n'))
}
