package http

import (
	"testing"
)

func TestOpenAPIOfferAssets(t *testing.T) {
	doc, _ := loadSpec(t)
	offer := doc.Components["schemas"]["Offer"].(map[string]any)
	properties := offer["properties"].(map[string]any)
	assets := properties["assets"].(map[string]any)
	items := assets["items"].(map[string]any)
	if assets["type"] != "array" || assets["maxItems"] != 20 || assets["uniqueItems"] != true {
		t.Fatal(assets)
	}
	if items["type"] != "string" || items["maxLength"] != 512 {
		t.Fatal(items)
	}
}

func TestOpenAPIOfferIDs(t *testing.T) {
	doc, _ := loadSpec(t)
	operation := doc.Paths["/api/v1/catalog/offers"]["get"].(map[string]any)
	for _, raw := range operation["parameters"].([]any) {
		parameter := raw.(map[string]any)
		if parameter["name"] != "ids" {
			continue
		}
		schema := parameter["schema"].(map[string]any)
		if parameter["in"] != "query" || parameter["style"] != "form" || parameter["explode"] != true ||
			schema["type"] != "array" || schema["minItems"] != 1 || schema["maxItems"] != 20 {
			t.Fatal(parameter)
		}
		if operation["responses"].(map[string]any)["503"] == nil {
			t.Fatal("нет ответа 503")
		}
		return
	}
	t.Fatal("нет параметра ids")
}
