package synonyms

import (
	"net/http"
	"strconv"
	"strings"

	appsynonyms "github.com/proshop-app/proshop-marketplace/internal/application/synonyms"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func synonymRevision(etag string) int64 {
	value := strings.TrimPrefix(strings.TrimSpace(etag), "W/")
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		rev, err := strconv.ParseInt(value[1:len(value)-1], 10, 64)
		if err == nil && synonymETag(rev) == value {
			return rev
		}
	}
	return -1
}

func synonymETag(revision int64) string {
	return `"` + strconv.FormatInt(revision, 10) + `"`
}

func (c synonymChange) command(r *http.Request) appsynonyms.OperatorChange {
	return appsynonyms.OperatorChange{
		ExpectedRevision: *c.ExpectedRevision,
		Actor:            httpkit.Principal(r).ID,
		Reason:           c.Reason,
	}
}

func writeSynonymResult(w http.ResponseWriter, r *http.Request, result any, err error) {
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpkit.WriteJSON(w, http.StatusOK, result)
}
