package httpkit

import (
	"context"
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/domain/operator"
)

type principalKey struct{}

// Principal возвращает проверенного оператора из запроса.
func Principal(r *http.Request) operator.Principal {
	principal, _ := r.Context().Value(principalKey{}).(operator.Principal)
	return principal
}

// WithPrincipal связывает запрос с проверенным оператором.
func WithPrincipal(r *http.Request, principal operator.Principal) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), principalKey{}, principal))
}
