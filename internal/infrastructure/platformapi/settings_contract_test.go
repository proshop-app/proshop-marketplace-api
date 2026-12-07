package platformapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
)

func TestSettingsIgnoreRemovedShowcase(t *testing.T) {
	raw, err := os.ReadFile("testdata/settings_marketplace.json")
	if err != nil {
		t.Fatal(err)
	}
	client := New(Config{BaseURL: "http://platform.test", Token: "service-token", Timeout: time.Second, Conns: 4})
	client.http.Transport = reviewTransport(func(_ *http.Request) (*http.Response, error) {
		response := httptest.NewRecorder()
		_, _ = response.Write(raw)
		return response.Result(), nil
	})
	expected, err := client.MarketplaceSettings(context.Background(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	original := bytes.Clone(raw)
	for _, value := range []string{`{"mode":"pinned","productIds":["p1"]}`, `"invalid"`, `null`} {
		raw = bytes.Replace(original, []byte(`"profile": {`), []byte(`"profile": {"showcase":`+value+`,`), 1)
		actual, err := client.MarketplaceSettings(context.Background(), "t1")
		if err != nil || !reflect.DeepEqual(actual, expected) {
			t.Fatal(actual, err)
		}
		encoded, err := json.Marshal(actual.Profile)
		if err != nil || bytes.Contains(encoded, []byte(`"showcase"`)) {
			t.Fatal(string(encoded), err)
		}
	}
}

func TestSettingsRejectInvalidCover(t *testing.T) {
	for _, body := range []string{
		`{"profile":{"name":"Магазин","logo":null},"card":{"ready":true}}`,
		`{"profile":{"name":"Магазин","logo":null,"cover":42},"card":{"ready":true}}`,
	} {
		client := New(Config{BaseURL: "http://platform.test", Token: "service-token", Timeout: time.Second, Conns: 4})
		client.http.Transport = reviewTransport(func(_ *http.Request) (*http.Response, error) {
			response := httptest.NewRecorder()
			_, _ = response.WriteString(body)
			return response.Result(), nil
		})
		_, err := client.MarketplaceSettings(context.Background(), "t1")
		if !errors.Is(err, ports.ErrInvalidSettings) {
			t.Fatalf("снимок %s: %v", body, err)
		}
	}
}
