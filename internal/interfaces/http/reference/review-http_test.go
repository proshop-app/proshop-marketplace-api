package reference_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/proshop-app/proshop-marketplace/internal/application/ports"
	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	transport "github.com/proshop-app/proshop-marketplace/internal/interfaces/http"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	httpoperator "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/operator"
	httpreference "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/reference"
)

type reviewDeadlineUOW struct {
	remaining time.Duration
}

func TestReviewDeadlineIsBoundedBeforeOpeningUnitOfWork(t *testing.T) {
	uow := &reviewDeadlineUOW{}
	handler := transport.NewHandler(transport.Deps{
		Budget: httpkit.Budget{
			RequestTimeout:         time.Minute,
			ReferenceImportTimeout: time.Minute,
		},
		Reference: httpreference.Dependencies{
			Service: appreference.NewService(uow, nil, nil, nil, appreference.Config{}),
		},
		Operator: httpoperator.Dependencies{
			Token: "token",
		},
		Registerer: prometheus.NewRegistry(),
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	request := httptest.NewRequest(
		"POST",
		"/api/v1/operator/reference/b1/entries/review",
		strings.NewReader(`{"status":"confirmed","selection":{"mode":"allCandidates","excludedIds":[]}}`))
	request.Header.Set("Authorization", "Bearer token")
	request.Header.Set("If-Match", `"reference-0"`)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable || uow.remaining < 24*time.Second ||
		uow.remaining > httpreference.ReviewTimeout ||
		!strings.Contains(response.Body.String(), "reference.review_timeout") {
		t.Fatal(response.Code, response.Body.String(), uow.remaining)
	}
}

func (u *reviewDeadlineUOW) Do(ctx context.Context, _ func(context.Context, ports.Tx) error) error {
	deadline, exists := ctx.Deadline()
	if exists {
		u.remaining = time.Until(deadline)
	}
	return context.DeadlineExceeded
}
