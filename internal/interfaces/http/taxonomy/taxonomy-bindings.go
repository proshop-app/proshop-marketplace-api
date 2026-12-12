package taxonomy

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func bindingRequestScope(r *http.Request) (int64, string, error) {
	raw := r.Header.Get("If-Match")
	if len(raw) < len(`"taxonomy-0"`) {
		return 0, "", taxonomy.ErrInvalid.WithMessage("нужен If-Match текущей версии")
	}
	version, err := strconv.ParseInt(raw[len(`"taxonomy-`):len(raw)-1], 10, 64)
	if err != nil || version < 0 || raw != `"taxonomy-`+strconv.FormatInt(version, 10)+`"` {
		return 0, "", taxonomy.ErrInvalid.WithMessage("нужен If-Match текущей версии")
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return 0, "", taxonomy.ErrInvalid.WithMessage("неверный query области подсказок")
	}
	category := ""
	for key, values := range query {
		if key != "categoryId" || len(values) != 1 || values[0] == "" {
			return 0, "", taxonomy.ErrInvalid.WithMessage("допустим только один непустой categoryId")
		}
		category = values[0]
	}
	return version, category, nil
}

func writeBindingVersion(w http.ResponseWriter, r *http.Request, version int64, err error) {
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	w.Header().Set("ETag", `"taxonomy-`+strconv.FormatInt(version, 10)+`"`)
	w.Header().Set("X-Taxonomy-Version", strconv.FormatInt(version, 10))
	httpkit.WriteJSON(w, http.StatusOK, map[string]int64{"version": version})
}
