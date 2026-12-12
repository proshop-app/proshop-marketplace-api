package reference

import (
	"net/http/httptest"
	"testing"
)

func TestDictionaryRevisionParserUsesStrictSingleDictionaryETagIncludingZero(t *testing.T) {
	for _, header := range [][]string{
		nil,
		{""},
		{`"0"`},
		{`"reference-01"`},
		{`W/"reference-1"`},
		{"reference-1"},
		{`"reference--1"`},
		{`"reference-1"`, `"reference-1"`},
		{`"reference-1", "reference-2"`},
		{`"reference-9223372036854775808"`},
		{` "reference-1"`},
	} {
		request := httptest.NewRequest("POST", "/", nil)
		for _, value := range header {
			request.Header.Add("If-Match", value)
		}
		if _, err := dictionaryRevisionOf(request); err == nil {
			t.Fatal("нестрогий If-Match принят", header)
		}
	}
	request := httptest.NewRequest("POST", "/", nil)
	request.Header.Set("If-Match", `"reference-0"`)
	if revision, err := dictionaryRevisionOf(request); err != nil || revision != 0 {
		t.Fatal(revision, err)
	}
}
