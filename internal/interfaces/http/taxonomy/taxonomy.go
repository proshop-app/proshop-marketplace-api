package taxonomy

import (
	"net/http"
	"strconv"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

// MaxTaxonomyBody ограничивает тело загружаемой части таксономии.
const MaxTaxonomyBody = 2 << 20

func taxonomyCached(w http.ResponseWriter, r *http.Request, version int64) bool {
	etag := `"taxonomy-` + strconv.FormatInt(version, 10) + `"`
	w.Header().Set("X-Taxonomy-Version", strconv.FormatInt(version, 10))
	return httpkit.PublicCached(w, r, etag)
}
