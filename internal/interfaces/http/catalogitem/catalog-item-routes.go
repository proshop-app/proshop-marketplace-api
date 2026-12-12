package catalogitem

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/proshop-app/proshop-marketplace/internal/application/catalogitem"
	"github.com/proshop-app/proshop-marketplace/internal/domain/catalog"
	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
)

type itemText struct{ catalogitem.OptionalText }

// UnmarshalJSON считывает числовые рубли в целые копейки.
func (t *itemText) UnmarshalJSON(data []byte) error {
	t.Present = true
	return json.Unmarshal(data, &t.Value)
}

func parseItemMutation(w http.ResponseWriter, r *http.Request, key string, body any) (int64, int64, error) {
	id, err := taxonomy.ParseItemID(r.PathValue(key))
	tag := r.Header.Values("If-Match")
	if err != nil || r.URL.RawQuery != "" || len(tag) != 1 {
		return 0, 0, catalog.ErrItemInvalid
	}
	text, err := strconv.Unquote(tag[0])
	version, versionErr := taxonomy.ParseItemID(text)
	if err != nil || versionErr != nil || strconv.Quote(text) != tag[0] {
		return 0, 0, catalog.ErrItemInvalid
	}
	if body == nil {
		if r.ContentLength != 0 {
			return 0, 0, catalog.ErrItemInvalid
		}
	} else {
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		d.DisallowUnknownFields()
		if err := d.Decode(body); err != nil {
			return 0, 0, catalog.ErrItemInvalid
		}
		if _, err := d.Token(); err != io.EOF {
			return 0, 0, catalog.ErrItemInvalid
		}
	}
	return id, version, nil
}
