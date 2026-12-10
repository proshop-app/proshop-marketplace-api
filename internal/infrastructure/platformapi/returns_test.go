package platformapi_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/internal/infrastructure/platformapi"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
	"github.com/proshop-app/proshop-marketplace/pkg/safego"
)

const (
	returnPath = "/api/v1/internal/marketplace-returns/tenants/t1/checkouts/" +
		"00000000-0000-4000-8000-000000000002:t1/groups/t1/returns"
	returnBuyer ids.UUID = "00000000-0000-4000-8000-000000000003"
	photoPrefix          = "image-prefix"
	photoTail            = "-rest"
)

var returnAddress = returns.Address{
	ID:                 "00000000-0000-4000-8000-000000000001",
	TenantID:           "t1",
	GroupID:            "t1",
	ExternalCheckoutID: "00000000-0000-4000-8000-000000000002:t1",
}

func TestCreateMarketplaceReturnContract(t *testing.T) {
	routes := map[string][2]string{
		"POST " + returnPath: {"return-create.json", "return-created.json"},
	}
	client := server(t, routes, http.StatusCreated)
	input := ports.CreateReturn{
		ID:      returnAddress.ID,
		BuyerID: returnBuyer,
		Items:   []returns.Item{{ItemID: "p1", Quantity: 1}},
		Reason:  "defect",
		Details: returns.Details{PickupPoint: &returns.PickupPoint{ID: "pv1", Address: "Адрес"}},
	}
	record, err := client.CreateReturn(context.Background(), returnAddress, input)
	if err != nil || record.ID != returnAddress.ID || record.Revision != 1 || record.PickupPoint.Address != "Адрес" {
		t.Fatalf("карточка созданной заявки: %+v %v", record, err)
	}
}

func TestUploadMarketplaceReturnPhotoStreamsWithLength(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	seen := make(chan struct{})
	response := fixture(t, "return-uploaded.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assertPhotoStream(t, r, seen)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(response)
	}))
	defer srv.Close()
	client := platformapi.New(platformapi.Config{BaseURL: srv.URL, Token: "service-token", Timeout: 5 * time.Second})
	reader, writer := io.Pipe()
	defer func() { _ = reader.Close() }()
	safego.Go("return-photo-fixture", func() {
		defer func() { _ = writer.Close() }()
		if _, err := io.WriteString(writer, photoPrefix); err != nil {
			return
		}
		select {
		case <-seen:
			_, _ = io.WriteString(writer, photoTail)
		case <-ctx.Done():
		}
	})
	photo, err := client.UploadReturnPhoto(ctx, returnAddress, returnBuyer, ports.ReturnUpload{
		Body:        reader,
		Size:        int64(len(photoPrefix) + len(photoTail)),
		ContentType: "image/webp",
	})
	if err != nil || photo.ID == "" {
		t.Fatalf("потоковое фото: %+v %v", photo, err)
	}
}

func assertPhotoStream(t *testing.T, r *http.Request, seen chan struct{}) {
	t.Helper()
	path := returnPath + "/" + string(returnAddress.ID) + "/uploads"
	if r.URL.Path != path || r.URL.Query().Get("buyerId") != string(returnBuyer) ||
		r.ContentLength != int64(len(photoPrefix)+len(photoTail)) ||
		r.Header.Get(platformapi.HeaderToken) != "service-token" || r.Header.Get("Content-Type") != "image/webp" {
		t.Error("магазин не получил параметры потоковой загрузки")
	}
	prefix := make([]byte, len(photoPrefix))
	if _, err := io.ReadFull(r.Body, prefix); err != nil || string(prefix) != photoPrefix {
		t.Errorf("начало потока: %q %v", prefix, err)
	}
	close(seen)
	var tail strings.Builder
	if _, err := io.Copy(&tail, r.Body); err != nil || tail.String() != photoTail {
		t.Errorf("конец потока: %q %v", tail.String(), err)
	}
}
