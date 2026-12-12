package taxonomy

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
)

func (h *Handlers) dictionaryBindings(w http.ResponseWriter, r *http.Request) {
	current, err := h.service.Current(r.Context())
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	if taxonomyCached(w, r, current.Version) {
		return
	}
	rules := current.DictionaryBindings
	if rules == nil {
		rules = []taxonomy.DictionaryBinding{}
	}
	httpkit.WriteJSON(w, http.StatusOK, DictionaryBindingsResponse{Version: current.Version, DictionaryBindings: rules})
}

func (h *Handlers) putDictionaryBinding(w http.ResponseWriter, r *http.Request) {
	expected, category, err := bindingRequestScope(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	var input dictionaryBindingInput
	if err := httpkit.ReadJSON(w, r, &input); err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	if input.Mode == nil || input.Dictionaries == nil {
		httpkit.WriteError(w, r, taxonomy.ErrInvalid.WithMessage("нужны mode и массив dictionaries"))
		return
	}
	version, err := h.service.PutDictionaryBinding(
		r.Context(),
		taxonomy.DictionaryBinding{
			CategoryID:    category,
			AttributeCode: r.PathValue("attributeCode"),
			Mode:          *input.Mode,
			Dictionaries:  *input.Dictionaries,
		}, expected)
	writeBindingVersion(w, r, version, err)
}

func (h *Handlers) deleteDictionaryBinding(w http.ResponseWriter, r *http.Request) {
	expected, category, err := bindingRequestScope(r)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	version, err := h.service.DeleteDictionaryBinding(r.Context(), category, r.PathValue("attributeCode"), expected)
	writeBindingVersion(w, r, version, err)
}
