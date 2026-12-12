package operator

import (
	"encoding/json"
	"strconv"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

// eventJSON выдаёт только безопасные поля конверта. Произвольные payload и error
// могут содержать пароли, телефоны и токены: они остаются в служебном хранилище.
func eventJSON(value ports.ParkedEvent) parkedEventJSON {
	payload := map[string]any{}
	var raw map[string]json.RawMessage
	if json.Unmarshal(value.Value, &raw) == nil {
		for _, key := range []string{"version", "revision", "operation", "productId", "tagId"} {
			if field, ok := raw[key]; ok {
				var scalar any
				if json.Unmarshal(field, &scalar) == nil {
					switch scalar.(type) {
					case string, float64, bool:
						payload[key] = scalar
					}
				}
			}
		}
	}
	return parkedEventJSON{
		ID:         strconv.FormatInt(value.Control.ID, 10),
		Type:       value.Topic,
		TenantID:   value.TenantID,
		OccurredAt: value.ParkedAt,
		Attempts:   value.Attempts,
		Error:      value.Reason,
		Payload:    payload,
		Status:     value.Control.Status,
		Resolution: value.Control.Resolution,
		OperatorID: value.Control.OperatorID,
		UpdatedAt:  value.Control.UpdatedAt,
		Version:    value.Control.Version,
	}
}
