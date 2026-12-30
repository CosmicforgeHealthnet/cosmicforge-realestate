package integration

import (
	"context"
	"encoding/json"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestBusinessRegisteredRoutesMatchOpenAPIAndOfficialPostman(t *testing.T) {
	h := newBusinessHTTP(t, nil)
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../../../../../.."))
	read := func(path string, v any) {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(raw, v); err != nil {
			t.Fatal(err)
		}
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	read("contracts/public/openapi/business-operations.yaml", &spec)
	documented := []string{}
	for path, methods := range spec.Paths {
		for method := range methods {
			documented = append(documented, strings.ToUpper(method)+" "+path)
		}
	}
	registered := []string{}
	err := chi.Walk(h.domain.Auth.Router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		registered = append(registered, method+" /api/v1/business"+route)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Private supply contracts and signed provider callbacks are walked as
	// separate routers, so documenting them cannot silently expose them through
	// the browser router or weaken its account authentication.
	for _, surface := range []struct {
		prefix string
		router http.Handler
	}{{"/internal/v1/business-supply", h.domain.InternalDistributionRouter(nil)}, {"/webhooks/v1/business-channels", h.domain.DistributionWebhookRouter(nil)}} {
		routes, ok := surface.router.(chi.Routes)
		if !ok {
			t.Fatal("private contract router is not inspectable")
		}
		if err := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			registered = append(registered, method+" "+surface.prefix+route)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	type item struct {
		Name    string `json:"name"`
		Request *struct {
			Method string `json:"method"`
			URL    struct {
				Raw string `json:"raw"`
			} `json:"url"`
		} `json:"request"`
		Item []json.RawMessage `json:"item"`
	}
	var collection struct {
		Item []item `json:"item"`
	}
	read("postman/CosmicForge_RealEstate.postman_collection.json", &collection)
	postman := []string{}
	found := false
	var walk func([]json.RawMessage)
	walk = func(raw []json.RawMessage) {
		for _, entry := range raw {
			var i item
			if err := json.Unmarshal(entry, &i); err != nil {
				t.Fatal(err)
			}
			if i.Request != nil {
				postman = append(postman, i.Name)
				requestPath, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(i.Request.URL.Raw, "{{business_internal_url}}"), "{{base_url}}"), "?")
				if i.Name != i.Request.Method+" "+regexp.MustCompile(`\{\{business_([^}]+)\}\}`).ReplaceAllString(requestPath, "{$1}") {
					t.Fatalf("Postman request name/path drift: %s", i.Name)
				}
			}
			walk(i.Item)
		}
	}
	for _, folder := range collection.Item {
		if folder.Name == "03 Business Operations" {
			found = true
			walk(folder.Item)
		}
	}
	if !found {
		t.Fatal("official handoff folder missing")
	}
	// Each extension has its own pinned, checked contract. The complete
	// legacy inventory must still match both original handoff files.
	candidate := map[string]int{}
	for _, pair := range []struct{ file, operation, cited string }{
		{"company-review", "lifecycle/reviews", "lifecycle"},
		{"representative-verification", "representative-verification", "representative"},
	} {
		var spec struct {
			Operation string `json:"x-operation"`
			Cited     string `json:"x-cited-operation"`
		}
		read("contracts/schemas/property-operations-"+pair.file+".schema.json", &spec)
		const prefix = "POST /api/v1/business/organisation/"
		if spec.Operation != prefix+pair.operation || spec.Cited != prefix+pair.cited {
			t.Fatal("candidate operation drift", pair.file)
		}
		candidate[spec.Operation] = 0
	}
	var payments struct {
		Operations []string `json:"x-business-operations"`
	}
	read("contracts/schemas/property-operations-project-payment.schema.json", &payments)
	if !reflect.DeepEqual(payments.Operations, []string{
		"GET /api/v1/business/project-authorizations/{id}/payments/payables",
		"POST /api/v1/business/project-authorizations/{id}/payments/preview",
		"POST /api/v1/business/project-authorizations/{id}/payments/authorize",
		"GET /api/v1/business/project-authorizations/{id}/payments/{charge}",
		"POST /api/v1/business/project-authorizations/{id}/payments/{charge}/checkout",
		"POST /api/v1/business/project-authorizations/{id}/payments/{charge}/allocate",
		"POST /api/v1/business/project-authorizations/{id}/payments/{charge}/external",
		"POST /api/v1/business/project-authorizations/{id}/payments/{charge}/release",
		"GET /api/v1/business/project-authorizations/{id}/payments/{charge}/refunds/{refund}",
		"GET /internal/v1/business-supply/project-authorizations/{id}/charges/{charge}",
	}) {
		t.Fatal("Business project payment contract drift")
	}
	for _, op := range payments.Operations {
		candidate[op] = 0
	}
	read("contracts/schemas/property-operations-passport.schema.json", &payments)
	if !reflect.DeepEqual(payments.Operations, []string{
		"GET /api/v1/business/properties/{property_id}/passport",
		"GET /api/v1/business/properties/{property_id}/passport/offers",
		"POST /api/v1/business/properties/{property_id}/passport/components/{component_id}/decide",
		"GET /api/v1/business/properties/{property_id}/passport/components/{component_id}/report",
		"GET /api/v1/business/properties/{property_id}/passport/grants",
		"POST /api/v1/business/properties/{property_id}/passport/grants",
		"POST /api/v1/business/properties/{property_id}/passport/grants/{grant_id}/revoke",
		"GET /api/v1/business/properties/{property_id}/passport/legal-reviews",
		"POST /api/v1/business/properties/{property_id}/passport/legal-reviews",
		"GET /api/v1/business/properties/{property_id}/passport/cases",
		"POST /api/v1/business/properties/{property_id}/passport/cases/{case_id}/answer",
	}) {
		t.Fatal("Business property passport contract drift")
	}
	for _, op := range payments.Operations {
		candidate[op] = 0
	}
	read("contracts/schemas/property-operations-market.schema.json", &payments)
	if !reflect.DeepEqual(payments.Operations, []string{
		"GET /api/v1/business/market-offers",
		"POST /api/v1/business/market-offers",
		"GET /api/v1/business/market-offers/{id}",
		"POST /api/v1/business/market-offers/{id}/transitions",
		"GET /api/v1/business/development-offers",
		"POST /api/v1/business/development-offers",
		"GET /api/v1/business/development-offers/{id}",
		"POST /api/v1/business/development-offers/{id}/transitions",
		"GET /internal/v1/business-supply/market-offers/{id}",
		"POST /internal/v1/business-supply/customer-records",
		"GET /internal/v1/business-supply/customer-records/{domain}/{id}",
		"POST /internal/v1/business-supply/customer-records/{domain}/{id}/actions",
		"GET /api/v1/business/stay-desk/requests",
		"POST /api/v1/business/stay-desk/requests/{id}/answer",
		"GET /internal/v1/business-supply/reservations/{id}/guest-view",
		"POST /internal/v1/business-supply/reservations/{id}/guest-requests",
		"POST /internal/v1/business-supply/reservations/{id}/guest-requests/{request_id}/withdraw",
	}) {
		t.Fatal("Company offer contract drift")
	}
	for _, op := range payments.Operations {
		candidate[op] = 0
	}
	read("contracts/schemas/property-operations-platform-decision.schema.json", &payments)
	if !reflect.DeepEqual(payments.Operations, []string{
		"POST /internal/v1/business-supply/platform/organisations/{org}/decisions",
		"POST /internal/v1/business-supply/platform/organisations/{org}/listings/{id}/decisions",
	}) {
		t.Fatal("Platform decision contract drift")
	}
	for _, op := range payments.Operations {
		candidate[op] = 0
	}
	legacy := []string{}
	for _, name := range registered {
		if _, ok := candidate[name]; ok {
			candidate[name]++
		} else {
			legacy = append(legacy, name)
		}
	}
	for path, count := range candidate {
		if count != 1 {
			t.Fatalf("registered %d routes for %s", count, path)
		}
	}
	registered = legacy
	sort.Strings(registered)
	sort.Strings(documented)
	sort.Strings(postman)
	if !reflect.DeepEqual(registered, documented) {
		t.Fatalf("handler/OpenAPI routes differ\nhandlers: %v\nOpenAPI: %v", registered, documented)
	}
	if !reflect.DeepEqual(documented, postman) {
		t.Fatalf("OpenAPI/Postman routes differ\nOpenAPI: %v\nPostman: %v", documented, postman)
	}
	t.Logf("certified %d canonical method/path pairs across handlers, OpenAPI and Postman", len(registered))
}

func validateStoredBusinessEvents(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	rows, err := pool.Query(ctx, `SELECT event_type,jsonb_strip_nulls(jsonb_build_object('event_id',event_id,'event_type',event_type,'producer',producer,'aggregate_type',aggregate_type,'aggregate_id',aggregate_id,'occurred_at',occurred_at,'trace_id',trace_id,'actor',CASE WHEN actor_id IS NOT NULL THEN jsonb_build_object('domain',actor_domain,'id',actor_id) END,'metadata',metadata,'payload',payload)) FROM outbox_events WHERE producer='business-operations-service' ORDER BY occurred_at,event_id`)
	if err != nil {
		t.Fatal(err)
	}
	type stored struct {
		typ string
		raw []byte
	}
	events := []stored{}
	for rows.Next() {
		var e stored
		if err := rows.Scan(&e.typ, &e.raw); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		events = append(events, e)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		t.Fatal(err)
	}
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../../../../../.."))
	for _, e := range events {
		testkit.ValidateJSONSchema(t, filepath.Join(root, "contracts/events/business", e.typ+".schema.json"), e.raw)
	}
}
