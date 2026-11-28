package buyer

import (
	"time"

	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

// Session — результат проверки access-токена покупателя.
type Session struct {
	BuyerID   ids.UUID
	ExpiresAt time.Time
}
