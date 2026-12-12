package http_test

import (
	"crypto/sha256"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/proshop-app/proshop-marketplace/internal/application/fake"
	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
	"github.com/proshop-app/proshop-marketplace/internal/domain/participant"
	"github.com/proshop-app/proshop-marketplace/internal/domain/reference"
	transport "github.com/proshop-app/proshop-marketplace/internal/interfaces/http"
	"github.com/proshop-app/proshop-marketplace/internal/interfaces/http/httpkit"
	httpoperator "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/operator"
	httpreference "github.com/proshop-app/proshop-marketplace/internal/interfaces/http/reference"
)

const (
	intakeToken       = "test-marketplace-server-token"
	intakePath        = "/api/v1/internal/tenants/"
	brandEntriesPath  = "/api/v1/operator/reference/brand/entries"
	brandSnapshotPath = "/api/v1/internal/reference/brand/snapshot"
)

func newBrandIntakeEnv(t *testing.T) *referenceEnv {
	t.Helper()
	store := fake.NewStore()
	store.SeedTenant(participant.TenantState{TenantID: "shop-a", Status: participant.TenantActive})
	store.SeedTenant(participant.TenantState{TenantID: "shop-b", Status: participant.TenantActive})
	store.SeedTenant(participant.TenantState{TenantID: "blocked", Status: participant.TenantSuspended})
	store.SeedReferenceDictionary(reference.DictionaryState{
		Code:       reference.BrandDictionary,
		Kind:       reference.KindOpen,
		AliasKinds: reference.AliasKinds,
		Limits:     reference.DefaultLimits(),
	})
	service := appreference.NewService(store, fake.NewClock(t0), &fake.IDs{}, &fake.Publisher{}, appreference.Config{})
	handler := transport.NewHandler(transport.Deps{
		Budget: httpkit.Budget{
			RequestTimeout:         time.Minute,
			ReferenceImportTimeout: time.Minute,
		},
		Reference: httpreference.Dependencies{
			Service: service,
			Intake:  appreference.NewCandidateIntake(service, fake.NewLimiter()),
		},
		Operator: httpoperator.Dependencies{
			Token: token,
		},
		ReferenceReadToken: readToken,
		ServerAPIToken:     intakeToken,
		Registerer:         prometheus.NewRegistry(),
		Logger:             slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &referenceEnv{server: server}
}

func TestBrandCandidateIntakeTenantAccessAndValidation(t *testing.T) {
	e := newBrandIntakeEnv(t)
	item := intakeItem("shop-a", "вектор", "Вектор")
	for _, tc := range []struct {
		name   string
		tenant string
		bearer string
		body   string
		status int
	}{
		{name: "без токена", tenant: "shop-a", body: item, status: http.StatusUnauthorized},
		{name: "чужой токен", tenant: "shop-a", bearer: readToken, body: item, status: http.StatusUnauthorized},
		{name: "оператор", tenant: "shop-a", bearer: token, body: item, status: http.StatusUnauthorized},
		{name: "магазин закрыт", tenant: "blocked", bearer: intakeToken, body: item, status: http.StatusForbidden},
		{name: "магазин неизвестен", tenant: "unknown", bearer: intakeToken, body: item, status: http.StatusNotFound},
		{name: "ID другой пары", tenant: "shop-b", bearer: intakeToken, body: item, status: http.StatusBadRequest},
		{name: "пустая пачка", tenant: "shop-a", bearer: intakeToken, status: http.StatusBadRequest},
		{
			name:   "двойной ID",
			tenant: "shop-a",
			bearer: intakeToken,
			body:   item + "," + item,
			status: http.StatusBadRequest,
		},
		{
			name:   "слишком много",
			tenant: "shop-a",
			bearer: intakeToken,
			body:   strings.Repeat(item+",", 200) + item,
			status: http.StatusBadRequest,
		},
		{
			name:   "большое тело",
			tenant: "shop-a",
			bearer: intakeToken,
			body:   strings.Repeat(" ", 1<<20) + item,
			status: http.StatusBadRequest,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reply := e.do(t, referenceCall{
				method: http.MethodPost,
				path:   intakePath + tc.tenant + "/brand-candidates",
				body:   `{"items":[` + tc.body + `]}`,
				bearer: tc.bearer,
			})
			if reply.status != tc.status {
				t.Fatalf("HTTP %d, нужен %d: %v", reply.status, tc.status, reply.body)
			}
		})
	}
	blockedAdmin := e.do(t, referenceCall{method: http.MethodGet, path: brandEntriesPath, bearer: intakeToken})
	if blockedAdmin.status != http.StatusUnauthorized {
		t.Fatal(blockedAdmin)
	}
}

func TestBrandCandidateIntakeOperatorAndSnapshot(t *testing.T) {
	e := newBrandIntakeEnv(t)
	merged := submitIntake(t, e, "shop-a", intakeItem("shop-a", "вектор", "Вектор"))
	rejected := submitIntake(t, e, "shop-a", intakeItem("shop-a", "парус", "Парус"))
	confirmed := submitIntake(t, e, "shop-a", intakeItem("shop-a", "мираж", "Мираж"))

	list := e.do(t, referenceCall{
		method:     http.MethodGet,
		path:       brandEntriesPath + "?status=candidate",
		authorized: true,
	})
	if list.status != http.StatusOK || list.body["total"] != float64(3) {
		t.Fatal(list)
	}
	for _, raw := range list.body["entries"].([]any) {
		entry := raw.(map[string]any)
		if entry["source"] != "shop_import" || entry["metadata"].(map[string]any)["tenantId"] != "shop-a" {
			t.Fatal(entry)
		}
	}
	full := e.do(t, referenceCall{method: http.MethodGet, path: brandSnapshotPath, bearer: readToken})
	if full.status != http.StatusOK || len(full.body["entries"].([]any)) != 0 {
		t.Fatal(full)
	}
	before := fmt.Sprint(full.body["revision"])
	target := e.do(t, referenceCall{
		method:     http.MethodPost,
		path:       "/internal/reference/brand/entries",
		body:       `{"canonical":"Канон","status":"confirmed"}`,
		authorized: true,
	}).entry(t)["id"].(string)
	reviewIntake(t, e, rejected, "rejected")
	reviewIntake(t, e, confirmed, "confirmed")

	base := "/internal/reference/brand/entries/" + merged
	current := e.do(t, referenceCall{method: http.MethodGet, path: base, bearer: readToken})
	merge := e.do(t, referenceCall{
		method:     http.MethodPost,
		path:       base + "/merge",
		ifMatch:    current.etag,
		body:       fmt.Sprintf(`{"into":%q}`, target),
		authorized: true,
	})
	if merge.status != http.StatusOK {
		t.Fatal(merge)
	}
	delta := e.do(t, referenceCall{
		method: http.MethodGet,
		path:   brandSnapshotPath + "?since=" + before,
		bearer: readToken,
	})
	assertBrandDecisions(t, delta, merged, rejected, confirmed, target)

	if replay := submitIntake(t, e, "shop-a", intakeItem("shop-a", "вектор", "ВЕКТОР")); replay != merged {
		t.Fatalf("после слияния тот же requestId вернул %s вместо %s", replay, merged)
	}
	if alias := submitIntake(t, e, "shop-b", intakeItem("shop-b", "канон", "Вектор")); alias != target {
		t.Fatalf("алиас вернул %s вместо %s", alias, target)
	}
}

func TestBrandCandidateRequestConflictAndBatchRollback(t *testing.T) {
	e := newBrandIntakeEnv(t)
	original := intakeItem("shop-a", "вектор", "Вектор")
	submitIntake(t, e, "shop-a", original)
	changed := strings.Replace(original, `"key":"вектор"`, `"key":"другой"`, 1)
	newItem := intakeItem("shop-a", "новый", "Новый")
	reply := e.do(t, referenceCall{
		method: http.MethodPost,
		path:   intakePath + "shop-a/brand-candidates",
		bearer: intakeToken,
		body:   `{"items":[` + newItem + "," + changed + `]}`,
	})
	if reply.status != http.StatusConflict {
		t.Fatal(reply)
	}
	list := e.do(t, referenceCall{
		method:     http.MethodGet,
		path:       brandEntriesPath + "?status=candidate",
		authorized: true,
	})
	if list.status != http.StatusOK || list.body["total"] != float64(1) {
		t.Fatal(list)
	}
}

func TestBrandCandidateRateIsPerTenant(t *testing.T) {
	e := newBrandIntakeEnv(t)
	item := intakeItem("shop-a", "вектор", "Вектор")
	for range 30 {
		submitIntake(t, e, "shop-a", item)
	}
	reply := e.do(t, referenceCall{
		method: http.MethodPost,
		path:   intakePath + "shop-a/brand-candidates",
		bearer: intakeToken,
		body:   `{"items":[` + item + `]}`,
	})
	if reply.status != http.StatusTooManyRequests {
		t.Fatal(reply)
	}
	submitIntake(t, e, "shop-b", intakeItem("shop-b", "вектор", "Вектор"))
}

func intakeItem(tenant, key, name string) string {
	digest := sha256.Sum256([]byte(fmt.Sprintf(`[%q,%q]`, tenant, key)))
	return fmt.Sprintf(`{"requestId":"%x","key":%q,"name":%q}`, digest, key, name)
}

func submitIntake(t *testing.T, e *referenceEnv, tenant, item string) string {
	t.Helper()
	reply := e.do(t, referenceCall{
		method: http.MethodPost,
		path:   intakePath + tenant + "/brand-candidates",
		bearer: intakeToken,
		body:   `{"items":[` + item + `]}`,
	})
	if reply.status != http.StatusOK {
		t.Fatal(reply)
	}
	return reply.body["items"].([]any)[0].(map[string]any)["candidateId"].(string)
}

func reviewIntake(t *testing.T, e *referenceEnv, id, status string) {
	t.Helper()
	path := brandEntriesPath + "/" + id
	current := e.do(t, referenceCall{method: http.MethodGet, path: path, authorized: true})
	reply := e.do(t, referenceCall{
		method:     http.MethodPatch,
		path:       path,
		ifMatch:    current.etag,
		body:       fmt.Sprintf(`{"status":%q}`, status),
		authorized: true,
	})
	if reply.status != http.StatusOK {
		t.Fatal(reply)
	}
}

func assertBrandDecisions(t *testing.T, reply referenceReply, merged, rejected, confirmed, target string) {
	t.Helper()
	if reply.status != http.StatusOK || reply.body["full"] != false {
		t.Fatal(reply)
	}
	byID := map[string]map[string]any{}
	owners := map[string][]string{}
	// Ключ объединённой записи остаётся в истории, владельца написания показывает aliases.
	for _, raw := range reply.body["entries"].([]any) {
		entry := raw.(map[string]any)
		id := entry["id"].(string)
		byID[id] = entry
		if entry["status"] == "merged" {
			continue
		}
		key := entry["key"].(string)
		owners[key] = append(owners[key], id)
		for _, rawAlias := range entry["aliases"].([]any) {
			key := rawAlias.(map[string]any)["key"].(string)
			if key != entry["key"] {
				owners[key] = append(owners[key], id)
			}
		}
	}
	removed := reply.body["removed"].([]any)
	if len(removed) != 0 || byID[merged]["status"] != "merged" ||
		byID[merged]["key"] != "вектор" || byID[merged]["mergedInto"] != target ||
		byID[rejected]["status"] != "rejected" || byID[confirmed]["status"] != "confirmed" ||
		len(owners["вектор"]) != 1 || owners["вектор"][0] != target {
		t.Fatal(byID, owners, removed)
	}
}
