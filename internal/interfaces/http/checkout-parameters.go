package http

import (
	"net/http"

	"github.com/proshop-app/proshop-marketplace/internal/domain/checkout"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func checkoutPathID(r *http.Request) (ids.UUID, error) {
	id, err := ids.ParseUUID(r.PathValue("checkoutId"))
	if err != nil {
		return "", checkout.ErrNotFound.Wrap(err)
	}
	return id, nil
}
