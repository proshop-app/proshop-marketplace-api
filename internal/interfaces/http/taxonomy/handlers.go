package taxonomy

import (
	"net/http"
	"strconv"
	"strings"

	apptaxonomy "github.com/proshop-app/proshop-marketplace/internal/application/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/taxonomyfile"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func (h *Handlers) categories(w http.ResponseWriter, r *http.Request) {
	h.readPart(w, r, "categories", false)
}

// Schema возвращает публичную схему категории.
func (h *Handlers) Schema(w http.ResponseWriter, r *http.Request) {
	d, err := h.service.Current(r.Context())
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	category, _, ok := d.Category(r.PathValue("id"))
	if !ok {
		httpkit.WriteError(w, r, taxonomy.ErrCategory)
		return
	}
	if taxonomyCached(w, r, d.Version) {
		return
	}
	filters := d.Schemas[category.Schema].Filters
	if filters == nil {
		filters = []taxonomy.Filter{}
	}
	filterable := make(map[string]bool, len(filters))
	for _, filter := range filters {
		filterable[filter.Code] = true
	}
	for i := range category.Attributes {
		field := &category.Attributes[i]
		field.Facet = filterable[field.Code]
	}
	httpkit.WriteJSON(w, http.StatusOK, CategorySchema{CategorySchema: category, Filters: filters})
}

func (h *Handlers) version(w http.ResponseWriter, r *http.Request) {
	d, err := h.service.Current(r.Context())
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	if taxonomyCached(w, r, d.Version) {
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]int64{"version": d.Version})
}

func (h *Handlers) load(w http.ResponseWriter, r *http.Request) {
	replace := r.URL.Query().Get("replaceCategories")
	if values, exists := r.URL.Query()["replaceCategories"]; exists &&
		(len(values) != 1 || replace != "true" && replace != "false" || r.PathValue("part") != "categories") {
		err := taxonomy.ErrInvalid.WithMessage("replaceCategories: нужен boolean только для categories")
		httpkit.WriteError(w, r, err)
		return
	}
	match := r.Header.Get("If-Match")
	expected, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(match, `"taxonomy-`), `"`), 10, 64)
	if err != nil || expected < 0 || match != `"taxonomy-`+strconv.FormatInt(expected, 10)+`"` {
		httpkit.WriteError(w, r, taxonomy.ErrInvalid.WithMessage("нужен If-Match текущей версии"))
		return
	}
	d, err := taxonomyfile.DecodePart(http.MaxBytesReader(w, r.Body, MaxTaxonomyBody), r.PathValue("part"))
	var version int64
	if err == nil {
		version, err = h.service.LoadPartWithOptions(
			r.Context(),
			r.PathValue("part"),
			d,
			expected,
			apptaxonomy.LoadOptions{ReplaceCategories: replace == "true"},
		)
	}
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	w.Header().Set("ETag", `"taxonomy-`+strconv.FormatInt(version, 10)+`"`)
	w.Header().Set("X-Taxonomy-Version", strconv.FormatInt(version, 10))
	httpkit.WriteJSON(w, http.StatusOK, map[string]int64{"version": version})
}

func (h *Handlers) current(w http.ResponseWriter, r *http.Request) {
	d, err := h.service.Current(r.Context())
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	if taxonomyCached(w, r, d.Version) {
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, d.CatalogSnapshot())
}

func (h *Handlers) attributes(w http.ResponseWriter, r *http.Request) {
	h.readPart(w, r, "attributes", false)
}

func (h *Handlers) schemas(w http.ResponseWriter, r *http.Request) {
	h.readPart(w, r, "schemas", false)
}

func (h *Handlers) download(w http.ResponseWriter, r *http.Request) {
	h.readPart(w, r, r.PathValue("part"), true)
}

func (h *Handlers) readPart(w http.ResponseWriter, r *http.Request, part string, asYAML bool) {
	if part != "attributes" && part != "schemas" && part != "categories" && part != "dictionary-bindings" {
		httpkit.WriteError(w, r, taxonomy.ErrInvalid.WithMessage("неизвестная часть таксономии"))
		return
	}
	d, err := h.service.Current(r.Context())
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	if taxonomyCached(w, r, d.Version) {
		return
	}
	if asYAML {
		body, err := taxonomyfile.EncodePart(d, part)
		if err != nil {
			httpkit.WriteError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/yaml")
		w.Header().Set("Content-Disposition", `attachment; filename="`+part+`.yaml"`)
		_, _ = w.Write(body)
		return
	}
	var value any
	switch part {
	case "attributes":
		value = d.CatalogAttributes()
	case "schemas":
		value = d.Schemas
	case "categories":
		value = d.Categories
	case "dictionary-bindings":
		value = d.DictionaryBindings
	}
	response := map[string]any{"version": d.Version, part: value}
	if part == "attributes" && len(d.SelectionValues) > 0 {
		response["selectionValues"] = d.SelectionValues
	}
	httpkit.WriteJSON(w, http.StatusOK, response)
}

func (h *Handlers) publication(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseOfferID(r.PathValue("offerId"))
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	publication, err := h.catalog.Publication(r.Context(), id)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpkit.WriteJSON(w, http.StatusOK, publication)
}
