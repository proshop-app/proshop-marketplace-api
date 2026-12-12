package httpkit

import (
	"net/http"
)

// Respond записывает результат вызова сценария или публичную ошибку.
func Respond(w http.ResponseWriter, r *http.Request, status int, data any, err error) {
	w.Header().Set("Cache-Control", "private, no-store")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	WriteJSON(w, status, data)
}
