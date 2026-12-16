package promotion

import (
	"net/http"
	"strings"
)

func internalMoneyContract(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/api/v1/internal/")
}
