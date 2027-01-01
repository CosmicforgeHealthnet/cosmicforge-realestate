package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/commands"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Exercise gateway-signed requests, manager sessions, source-specific mandate
// projections and durable readback. Only the canonical source is a test peer.
func TestPropertyOperationsMandates(t *testing.T) {
	k := newKit(t)
	manager := k.Account("mandates@manager.test")
	stranger := k.Account("other@manager.test")
	org, assignment, personalProperty, companyProperty := ids.New(), ids.New(), ids.New(), ids.New()
	ends := time.Now().UTC().Add(48 * time.Hour)
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment, assignmentPayload(assignment, personalProperty, manager, "ACTIVE", 1, ends))); err != nil {
		t.Fatal(err)
	}
	deliver(t, k.Kit, domainkit.BusinessEvent{OrganisationID: org, TargetID: assignment, PropertyID: &companyProperty, Operation: "TRANSITIONED", State: "ACTIVE", Version: 2,
		Snapshot: domainkit.BusinessDetail{Domain: "manager_assignment", Kind: "PROPERTY_MANAGER", Title: "Managed letting", CounterpartyReference: k.RT.PartnerReference(manager), EndsAt: &ends, Attributes: map[string]any{"capabilities": []any{"maintenance:write"}}}})
	personal := k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, assignment).(string)
	business := k.scalar(`SELECT id::text FROM mandates WHERE business_assignment_id=$1`, assignment).(string)
	if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE mandates SET state='ACTIVE',version=version+1 WHERE id=$1`, business); err != nil {
		t.Fatal(err)
	}
	key := testkit.SigningKey(t, "pm-test-peer")
	signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: platform.PropertyManagerService, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	registry := serviceauth.NewRegistry()
	if err = registry.Add(platform.PropertyManagerService, key.KID, key.PublicKey()); err != nil {
		t.Fatal(err)
	}
	verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.PropertyOperationsService, Registry: registry})
	if err != nil {
		t.Fatal(err)
	}

	type receipt struct {
		id           string
		posts, reads int
	}
	var mu sync.Mutex
	records := map[string]*receipt{"personal": {}, "business": {}}
	payload := map[string]any{"title": "Repair leaking tap"}
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := verifier.Verify(r.Context(), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if err != nil || p.Service != platform.PropertyManagerService {
			t.Errorf("caller %v", err)
			w.WriteHeader(401)
			return
		}
		view, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/internal/v1/property-operations/"), "/")
		property, capability := personalProperty, "maintenance.request"
		d := p.Delegation
		switch view {
		case "personal":
			if d.ActorID != manager || d.ActorDomain != platform.DomainPropertyManager || !d.OrganizationID.IsZero() {
				t.Error("wrong personal delegation")
			}
		case "business":
			property, capability = companyProperty, "maintenance:write"
			if d.OrganizationID != org || !d.ActorID.IsZero() || d.ActorDomain != "" {
				t.Error("wrong Business delegation")
			}
		default:
			t.Errorf("legacy fallback or unknown origin %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		rec := records[view]
		switch {
		case r.Method == "GET" && path == "manager-authorizations/"+assignment.String():
			q := r.URL.Query()
			if len(q) != 2 || q.Get("property_id") != property.String() || len(q["property_id"]) != 1 || len(q["capability"]) != 1 {
				t.Errorf("authorization query %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"state": "ACTIVE", "assignment_id": assignment, "allowed": q.Get("capability") == capability}})
		case r.Method == "POST" && path == "delegated-commands":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			id, _ := body["command_id"].(string)
			if id == "" || (rec.posts > 0 && rec.id != id) || r.Header.Get("Idempotency-Key") != "pm-command:"+id ||
				body["assignment_id"] != assignment.String() || body["account_id"] != manager.String() || body["performed_by"] != manager.String() ||
				body["property_id"] != property.String() || body["capability"] != capability || body["digest"] != commands.Digest("MAINTENANCE_CREATE", assignment, payload) {
				t.Errorf("wrong %s command metadata: %+v", view, body)
			}
			rec.id = id
			rec.posts++
			if view == "personal" {
				w.WriteHeader(503)
				_, _ = w.Write([]byte(`{"error":{"code":"UNAVAILABLE","message":"lost response"}}`))
				return
			}
			// A valid but unrelated receipt must leave the command pending.
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"command_id": ids.New(), "state": "COMMITTED"}})
		case r.Method == "GET" && path == "delegated-commands/"+rec.id:
			if view == "business" && r.URL.Query().Get("account_id") != manager.String() || view == "personal" && r.URL.RawQuery != "" {
				t.Error("cross-origin receipt query")
			}
			rec.reads++
			if rec.reads == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"command_id": ids.New(), "state": "DENIED"}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"command_id": rec.id, "state": "COMMITTED", "result": map[string]any{"source": view}}})
		default:
			t.Errorf("unexpected source call %s %s", r.Method, path)
			w.WriteHeader(404)
		}
	}))
	defer peer.Close()
	k.RT.Cfg.Identity.Signer = signer
	k.RT.Cfg.OwnerURL, k.RT.Cfg.BusinessURL = "", ""
	k.RT.Cfg.Loader = config.FromMap(map[string]string{"PROPERTY_OPERATIONS_SERVICE_URL": peer.URL})
	if err := app.BindPropertyOperations(k.RT); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ source, view, mandate, auth, capability string }{
		{"OWNER", "personal", personal, "/owner-mandates/", "maintenance.request"},
		{"BUSINESS", "business", business, "/mandates/", "maintenance:write"},
	} {
		auth := c.auth + c.mandate + "/authorization?capability=" + c.capability
		if got := k.Actor(manager, "GET", auth, "", nil); got.Status != 200 || got.Data()["allowed"] != true {
			t.Fatalf("%s read: %d %s", c.view, got.Status, got.Raw)
		}
		if got := k.Actor(manager, "GET", auth+"%26property_id%3Dforged", "", nil); got.Status != 200 || got.Data()["allowed"] != false {
			t.Fatalf("unbound query %d %s", got.Status, got.Raw)
		}
		body := map[string]any{"mandate_source": c.source, "mandate_id": c.mandate, "action": "MAINTENANCE_CREATE", "payload": payload}
		if got := k.Actor(stranger, "POST", "/delegated-commands", "foreign-"+c.view, body); got.Status != 404 {
			t.Fatalf("foreign mandate: %d %s", got.Status, got.Raw)
		}
		commandKey := "pm-write-" + c.view
		write := k.Actor(manager, "POST", "/delegated-commands", commandKey, body)
		if write.Status != 201 || write.Data()["state"] != "UNKNOWN_PENDING_READBACK" {
			t.Fatalf("unknown result %d %s", write.Status, write.Raw)
		}
		id := write.Data()["id"].(string)
		route := "/delegated-commands/" + id
		if got := k.Actor(manager, "GET", route, "", nil); got.Status != 200 || got.Data()["state"] != "UNKNOWN_PENDING_READBACK" || got.Data()["reason_code"] != "SOURCE_RECEIPT_MISMATCH" {
			t.Fatalf("mismatched receipt settled: %d %s", got.Status, got.Raw)
		}
		if got := k.Actor(manager, "GET", route, "", nil); got.Status != 200 || got.Data()["state"] != "COMMITTED" || got.Data()["result"].(map[string]any)["source"] != c.view {
			t.Fatalf("receipt did not settle: %d %s", got.Status, got.Raw)
		}
		if got := k.Actor(manager, "POST", "/delegated-commands", commandKey, body); got.Status != 200 || got.Data()["id"] != id {
			t.Fatalf("replayed write: %d %s", got.Status, got.Raw)
		}
		mu.Lock()
		rec := *records[c.view]
		mu.Unlock()
		expected := 1
		if c.view == "personal" {
			expected = 3
		}
		if rec.id != id || rec.reads != 2 || rec.posts != expected {
			t.Errorf("unexpected retries %s %+v", c.view, rec)
		}
	}
	if len(k.Owner.Calls()) != 0 || len(k.Business.Calls()) != 0 {
		t.Fatal("request fell back to legacy peer")
	}
}
