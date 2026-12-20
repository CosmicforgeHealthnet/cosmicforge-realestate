package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func TestProfessionalPropertyOperations(t *testing.T) {
	mux := http.NewServeMux()
	peer := httptest.NewServer(mux)
	defer peer.Close()
	key := testkit.SigningKey(t, "professional-appointment")
	signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: platform.ProfessionalServicesService, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	registry := serviceauth.NewRegistry()
	if err = registry.Add(platform.ProfessionalServicesService, key.KID, key.PublicKey()); err != nil {
		t.Fatal(err)
	}
	verify, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.PropertyOperationsService, Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	k := domaintest.New(t, platform.ProfessionalServicesService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Cfg.Identity.Signer = signer
		rt.Cfg.OwnerURL, rt.Cfg.BusinessURL = "", ""
		rt.Cfg.Loader = config.FromMap(map[string]string{"PROPERTY_OPERATIONS_SERVICE_URL": peer.URL})
		a, e := usecases.Configure(rt)
		if e != nil {
			t.Fatal(e)
		}
		return a
	})
	actor, other := k.Account("surveyor@practice.test"), k.Account("wrong@practice.test")
	org, appt, property, verification, grant, finding, cert, dev := ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	if _, err := k.RT.Pool.Exec(t.Context(), `INSERT INTO professional_profiles(account_id,id,profession,license_number,state,verification_id,verified_at,expires_at) VALUES($1,$2,'QUANTITY_SURVEYOR','TEST-01','VERIFIED',$3,now(),now()+interval '1 day')`, actor, ids.New(), verification); err != nil {
		t.Fatal(err)
	}
	deliver(t, k, "professional.appointment.updated.v1", domainkit.BusinessEvent{OrganisationID: org, TargetID: appt, PropertyID: &property, Operation: "CREATED", State: "REQUESTED", Version: 1,
		Snapshot: domainkit.BusinessDetail{Domain: "professional_appointment", Kind: "SURVEYOR", Title: "Survey", CounterpartyReference: k.RT.PartnerReference(actor)}})
	deliver(t, k, "development.progress.updated.v1", domainkit.BusinessEvent{OrganisationID: org, TargetID: cert, Operation: "CREATED", State: "SUBMITTED", Version: 1,
		Snapshot: domainkit.BusinessDetail{Domain: "progress_certification", ScopeID: dev, Title: "Certification", CounterpartyReference: k.RT.PartnerReference(actor), Attributes: map[string]any{"milestone_id": ids.New().String()}}})
	local := k.Actor(actor, "GET", "/appointments", "", nil).Items()[0].(map[string]any)["id"].(string)
	cid := k.Actor(actor, "GET", "/certifications", "", nil).Items()[0].(map[string]any)["id"].(string)
	const prefix = "/internal/v1/property-operations/business/"
	var grantMode, posts, certificates atomic.Int32
	ref := "verification-service:" + verification.String()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		p, err := verify.Verify(r.Context(), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if err != nil || p.Service != platform.ProfessionalServicesService || p.Delegation.OrganizationID != org || p.Delegation.HasActor() {
			t.Errorf("caller %v", err)
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		reply := func(data any) { _ = json.NewEncoder(w).Encode(map[string]any{"data": data}) }
		if r.Method == "GET" {
			q := r.URL.Query()
			if r.URL.Path != prefix+"data-room-grants/"+grant.String()+"/authorization" || len(q) != 2 || q.Get("account_id") != actor.String() || q.Get("appointment_id") != appt.String() {
				t.Error("grant scope changed")
				w.WriteHeader(403)
				return
			}
			out := map[string]any{"grant_id": grant, "appointment_id": appt, "purpose": "Survey", "allowed": true, "download_policy": "VIEW_ONLY", "watermark": false, "expires_at": time.Now().UTC().Add(time.Hour)}
			switch grantMode.Load() {
			case 1:
				out["appointment_id"] = ids.New()
			case 2:
				out["grant_id"] = ids.New()
			case 3:
				out["allowed"] = false
			case 4:
				out["expires_at"] = time.Now().UTC().Add(-time.Hour)
			}
			reply(out)
			return
		}
		var body map[string]any
		if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil || body["account_id"] != actor.String() {
			t.Error("invalid partner command")
			w.WriteHeader(400)
			return
		}
		attrs := map[string]any{"reported_by_service": platform.ProfessionalServicesService, "reported_by_account": actor, "professional_verification_reference": ref}
		rec := map[string]any{"id": appt, "scope_id": property, "property_id": property, "version": 2, "counterparty_reference": k.RT.PartnerReference(actor), "attributes": attrs, "external_reference": body["external_reference"], "evidence_refs": body["evidence_refs"], "last_action": body["action"]}
		switch r.URL.Path {
		case prefix + "partner-records/professional_appointment/" + appt.String() + "/transitions":
			rec["state"] = map[string]string{"ACCEPT": "ACCEPTED", "START": "IN_PROGRESS", "SUBMIT_REPORT": "REPORT_SUBMITTED"}[body["action"].(string)]
			reply(map[string]any{"domain": "professional_appointment", "record": rec})
		case prefix + "professional-appointments/" + appt.String() + "/findings":
			if body["professional_verification_reference"] != ref || body["finding_key"] != "pf-observation" || r.Header.Get("Idempotency-Key") != "professional-finding:"+local+":observation" {
				t.Error("wrong issued credential or finding key")
			}
			rec["id"], rec["state"], rec["parent_id"], rec["kind"], rec["title"], rec["external_reference"] = finding, "RECORDED", appt, body["kind"], body["title"], "prof-finding:pf-observation"
			switch posts.Add(1) {
			case 1:
				rec["parent_id"] = ids.New()
			case 2:
				rec["evidence_refs"] = []ids.ID{ids.New()}
			}
			reply(rec)
		case prefix + "partner-records/progress_certification/" + cert.String() + "/transitions":
			rec["id"], rec["scope_id"], rec["state"] = cert, dev, "PROFESSIONAL_REVIEW"
			if body["action"] == "CERTIFY" {
				rec["state"] = "CERTIFIED"
				if certificates.Add(1) == 1 {
					rec["external_reference"] = "UNRELATED"
				}
			}
			reply(map[string]any{"domain": "progress_certification", "record": rec})
		default:
			t.Errorf("wrong endpoint %s", r.URL.Path)
			w.WriteHeader(404)
		}
	})
	path := "/appointments/" + local
	for _, action := range []string{"accept", "start"} {
		if r := k.Actor(actor, "POST", path+"/"+action, action, map[string]any{}); r.Status != 200 {
			t.Fatalf("%s %d %s", action, r.Status, r.Raw)
		}
	}
	auth := path + "/documents/" + grant.String() + "/authorization"
	if r := k.Actor(other, "GET", auth, "", nil); r.Status != 404 {
		t.Fatalf("foreign professional saw grant %d", r.Status)
	}
	for mode, want := range []int{200, 503, 503, 200, 200} {
		grantMode.Store(int32(mode))
		r := k.Actor(actor, "GET", auth, "", nil)
		if r.Status != want || want == 200 && (r.Data()["allowed"] != (mode == 0) || r.Data()["appointment_id"] != local) {
			t.Fatalf("grant %d %d %s", mode, r.Status, r.Raw)
		}
	}
	body := map[string]any{"kind": "DEFECT", "title": "Roof leak", "evidence_refs": []ids.ID{ids.New()}}
	var original any
	for i, want := range []int{503, 503, 201, 201} {
		r := k.Actor(actor, "POST", path+"/findings", "observation", body)
		if r.Status != want {
			t.Fatalf("finding attempt %d got %d %s", i, r.Status, r.Raw)
		}
		if i == 2 {
			original = r.Data()["finding_id"]
		}
		if i == 3 && (original == nil || r.Data()["finding_id"] != original || r.Data()["business_finding_id"] != finding.String()) {
			t.Fatal("finding key replay failed")
		}
	}
	if posts.Load() != 3 {
		t.Error("replay issued a second finding")
	}
	certPath := "/certifications/" + cid
	if r := k.Actor(actor, "POST", certPath+"/review", "review", map[string]any{}); r.Status != 200 {
		t.Fatalf("review %d %s", r.Status, r.Raw)
	}
	certBody := map[string]any{"certificate_reference": "CERT-77", "evidence_refs": []ids.ID{ids.New()}}
	for _, want := range []int{503, 200} {
		if r := k.Actor(actor, "POST", certPath+"/certify", "certify", certBody); r.Status != want {
			t.Fatalf("certification %d %s", r.Status, r.Raw)
		}
	}
	if len(k.Owner.Calls()) != 0 || len(k.Business.Calls()) != 0 {
		t.Fatal("legacy fallback")
	}
}
