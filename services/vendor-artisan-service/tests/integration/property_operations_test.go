package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Project the two legacy producer identities with a deliberately identical
// source job ID, then exercise the canonical receiver and worker readback.
func TestPropertyOperationsProviderAuthority(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	actor, other := k.Account("assigned@provider.test"), k.Account("unknown@provider.test")
	job, request, personal, company, workOrder, org := ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	event := ownerMaintenance(t, "maintenance.request.updated.v1", request, maintenancePayload(request, personal, "ASSIGNED", 2, &job, &actor))
	if err := k.Deliver(usecases.OwnerConsumer, usecases.OwnerHandler(k.RT), event); err != nil {
		t.Fatal(err)
	}
	businessEvent(t, k, "maintenance.assignment.updated.v1", domainkit.BusinessEvent{OrganisationID: org, TargetID: job, PropertyID: &company, Operation: "CREATED", State: "REQUESTED", Version: 1,
		Snapshot: domainkit.BusinessDetail{Domain: "provider_assignment", ParentID: &workOrder, Title: "Boiler repair", CounterpartyReference: k.RT.PartnerReference(actor)}})
	ownID := k.Actor(actor, "GET", "/owner-work-requests", "", nil).Items()[0].(map[string]any)["id"].(string)
	workID := k.Actor(actor, "GET", "/work-requests", "", nil).Items()[0].(map[string]any)["id"].(string)
	if ownID == workID || k.RT.PartnerReference(actor) != "artisan-service:account:"+actor.String() {
		t.Fatal("origin identities merged")
	}
	key := testkit.SigningKey(t, "provider-source")
	signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: platform.ArtisanService, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	registry := serviceauth.NewRegistry()
	if err = registry.Add(platform.ArtisanService, key.KID, key.PublicKey()); err != nil {
		t.Fatal(err)
	}
	verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.PropertyOperationsService, Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	answer := businessReportAnswer(k, job, workOrder, company, actor)
	var posts, reads, personalPayments, businessPayments atomic.Int32
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := verifier.Verify(r.Context(), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if err != nil || p.Service != platform.ArtisanService {
			t.Errorf("wrong sender: %v", err)
			w.WriteHeader(401)
			return
		}
		d := p.Delegation
		w.Header().Set("Content-Type", "application/json")
		const prefix = "/internal/v1/property-operations/"
		record := prefix + "business/partner-records/provider_assignment/" + job.String()
		var response any
		switch {
		case r.Method == "GET" && r.URL.Path == prefix+"personal/maintenance-jobs/"+job.String()+"/provider-payment":
			if d.ActorID != actor || d.ActorDomain != platform.DomainArtisan || !d.OrganizationID.IsZero() || r.URL.RawQuery != "" {
				t.Error("incorrect provider scope")
			}
			personalPayments.Add(1)
			response = domainkit.OwnerMaintenancePayment{JobID: job, RequestID: request, CollectionState: "SETTLED", ConfirmedRefundMinor: 300}
		case strings.HasPrefix(r.URL.Path, prefix+"business/"):
			if d.OrganizationID != org || !d.ActorID.IsZero() || d.ActorDomain != "" {
				t.Error("incorrect organization scope")
			}
			if r.Method == "GET" && r.URL.RawQuery != "account_id="+actor.String() {
				t.Error("wrong provider account")
			}
			switch {
			case r.Method == "GET" && r.URL.Path == prefix+"business/provider-assignments/"+job.String()+"/payment":
				businessPayments.Add(1)
				response = map[string]any{"assignment_id": job, "work_order_id": workOrder, "collection_state": "SETTLED", "confirmed_refund_minor": 400}
			case r.Method == "POST" && r.URL.Path == record+"/transitions":
				var b map[string]any
				if err := json.NewDecoder(r.Body).Decode(&b); err != nil || r.Header.Get("Idempotency-Key") != "artisan:"+workID+":RECORD_ACCEPTANCE" ||
					b["action"] != "RECORD_ACCEPTANCE" || b["account_id"] != actor.String() || b["external_reference"] != "artisan-work-request:"+workID {
					t.Errorf("altered report: %v", b)
				}
				posts.Add(1)
				w.WriteHeader(503)
				_, _ = w.Write([]byte(`{"error":{"code":"UNAVAILABLE","message":"lost response"}}`))
				return
			case r.Method == "GET" && r.URL.Path == record:
				_, response = answer(domaintest.Call{Body: map[string]any{"action": "RECORD_ACCEPTANCE", "external_reference": "artisan-work-request:" + workID}})
				if reads.Add(1) == 1 {
					response.(map[string]any)["record"].(map[string]any)["property_id"] = personal
				}
			default:
				t.Errorf("wrong business operation: %s", r.URL.Path)
				w.WriteHeader(404)
				return
			}
		default:
			t.Errorf("legacy fallback or unknown origin: %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": response})
	}))
	defer peer.Close()
	k.RT.Cfg.Identity.Signer = signer
	k.RT.Cfg.Loader = config.FromMap(map[string]string{"PROPERTY_OPERATIONS_SERVICE_URL": peer.URL})
	k.RT.Cfg.OwnerURL, k.RT.Cfg.BusinessURL = "", ""
	if err := usecases.BindPropertyOperations(k.RT); err != nil {
		t.Fatal(err)
	}
	for _, read := range []struct {
		path   string
		refund float64
	}{{"/owner-work-requests/" + ownID + "/payment", 300}, {"/work-requests/" + workID + "/payment", 400}} {
		if r := k.Actor(other, "GET", read.path, "", nil); r.Status != 404 {
			t.Fatalf("unassigned read %d", r.Status)
		}
		if r := k.Actor(actor, "GET", read.path, "", nil); r.Status != 200 || r.Data()["confirmed_refund_minor"] != read.refund {
			t.Fatalf("wrong payment %d %s", r.Status, r.Raw)
		}
	}
	path := "/work-requests/" + workID
	if r := k.Actor(actor, "POST", path+"/accept", "accept-report", map[string]any{}); r.Status != 503 {
		t.Fatalf("expected unknown outcome, got %d %s", r.Status, r.Raw)
	}
	state := func(want string) {
		t.Helper()
		if got := k.Actor(actor, "GET", path, "", nil).Data()["work_request"].(map[string]any)["state"]; got != want {
			t.Fatalf("got state %v, want %s", got, want)
		}
	}
	state("OFFERED")
	for _, want := range []string{"OFFERED", "ACCEPTED"} {
		if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE artisan_partner_work_reports SET check_at=now() WHERE work_request_id=$1`, workID); err != nil {
			t.Fatal(err)
		}
		err := usecases.Sweep(k.RT)(t.Context())
		if (err == nil) != (want == "ACCEPTED") {
			t.Fatalf("unverified reconciliation for %s: %v", want, err)
		}
		state(want)
	}
	if e := usecases.Sweep(k.RT)(t.Context()); e != nil {
		t.Fatal(e)
	}
	if posts.Load() != 3 || reads.Load() != 2 || personalPayments.Load() != 1 || businessPayments.Load() != 1 || len(k.Owner.Calls()) != 0 || len(k.Business.Calls()) != 0 {
		t.Fatal("unexpected attempts, repeated effect or legacy fallback")
	}
}
