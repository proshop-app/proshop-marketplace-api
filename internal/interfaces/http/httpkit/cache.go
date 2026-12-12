package httpkit

import (
	"net/http"
	"strings"
)

// PublicCatalogCacheControl задаёт политику кэша публичного каталога.
const PublicCatalogCacheControl = "public, max-age=30"

// PublicCached проверяет слабые и сильные ETag для публичных GET.
func PublicCached(w http.ResponseWriter, r *http.Request, etag string) bool {
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=0, must-revalidate")
	if ETagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	return false
}

// ETagMatches сравнивает текущий ETag с условием HTTP-запроса.
func ETagMatches(header, etag string) bool {
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(candidate), "W/"))
		if candidate == etag || candidate == "*" {
			return true
		}
	}
	return false
}

// Private запрещает кэширование персонального ответа.
func Private(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		next(w, r)
	}
}
