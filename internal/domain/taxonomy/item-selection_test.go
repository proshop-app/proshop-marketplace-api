package taxonomy_test

import (
	"encoding/json"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/domain/taxonomy"
)

func TestSnapshotItemSelectionRoundTrip(t *testing.T) {
	for _, raw := range []string{`{}`, `{"itemId":null}`, `{"itemId":"9223372036854775807"}`} {
		var card taxonomy.Card
		if err := json.Unmarshal([]byte(raw), &card); err != nil {
			t.Fatal(err)
		}
		body, err := json.Marshal(card)
		var sent, want map[string]json.RawMessage
		if err != nil || json.Unmarshal(body, &sent) != nil || json.Unmarshal([]byte(raw), &want) != nil {
			t.Fatal(err)
		}
		if string(sent["itemId"]) != string(want["itemId"]) {
			t.Fatalf("%s: %s", raw, body)
		}
	}
	for _, raw := range []string{`12`, `"0"`, `"01"`, `"9223372036854775808"`} {
		var id taxonomy.ItemSelection
		if json.Unmarshal([]byte(raw), &id) == nil {
			t.Fatal(raw)
		}
	}
}
