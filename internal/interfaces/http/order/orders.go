package order

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	appcheckout "github.com/proshop-app/proshop-marketplace/internal/application/checkout"
	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	checkoutview "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/checkout/view"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func orderCursor(r *http.Request) (ids.UUID, error) {
	raw := r.URL.Query().Get("after")
	if raw == "" {
		return "", nil
	}
	id, err := ids.ParseUUID(raw)
	if err != nil {
		return "", httpkit.ErrInvalidQuery
	}
	return id, nil
}

func operatorOrderCursor(r *http.Request, stuck bool) (checkout.ListCursor, error) {
	raw := r.URL.Query().Get("after")
	if !stuck || raw == "" {
		id, err := orderCursor(r)
		return checkout.ListCursor{ID: id}, err
	}

	date, rawID, found := strings.Cut(raw, "/")
	at, timeErr := time.Parse(time.RFC3339Nano, date)
	id, idErr := ids.ParseUUID(rawID)
	if !found || timeErr != nil || idErr != nil || !checkout.ValidStuckCursor(&at) {
		return checkout.ListCursor{}, httpkit.ErrInvalidQuery
	}
	return checkout.ListCursor{ID: id, StuckAt: &at}, nil
}

// WriteOrderList записывает страницу покупок или ошибку чтения.
func WriteOrderList(w http.ResponseWriter, r *http.Request, page appcheckout.OrderListView, err error) {
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	httpkit.LogSellerReadFailures(r.Context(), page.SellerFailures, &page.ReadDiagnostics)
	items := make([]json.RawMessage, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, item)
	}
	httpkit.WriteJSON(w, http.StatusOK, checkoutListJSON{
		Items:  items,
		Next:   listCursorText(page.Next),
		Issues: page.Issues,
	})
}

// EncodeCheckout кодирует снимок покупки для страницы заказов.
func EncodeCheckout(view appcheckout.View) ([]byte, error) {
	return json.Marshal(checkoutview.Checkout(view))
}

// listCursorText — ключ продолжения: у «зависших» он несёт и время попадания в список.
func listCursorText(cursor checkout.ListCursor) string {
	if cursor.StuckAt == nil {
		return string(cursor.ID)
	}
	return cursor.StuckAt.UTC().Format(time.RFC3339Nano) + "/" + string(cursor.ID)
}
