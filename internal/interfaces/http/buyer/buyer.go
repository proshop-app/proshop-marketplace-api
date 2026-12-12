package buyer

import (
	"context"
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// smsruAck — ответ, которого sms.ru ждёт от обработчика оповещений; иначе шлёт повторно.
const smsruAck = "100"

// Required пропускает запрос с действующей сессией покупателя: кука
// __Host-mp_session или заголовок Authorization: Bearer (серверный рендер
// витрины пересылает сессию заголовком).
// Required проверяет обязательный доступ или заголовок для запроса.
func (h *Handlers) Required(next http.HandlerFunc) http.HandlerFunc {
	current := func(ctx context.Context, token string) (ids.UUID, error) {
		session, err := h.auth.Authenticate(ctx, token)
		return session.BuyerID, err
	}
	return httpkit.BuyerGuard(current, next)
}
