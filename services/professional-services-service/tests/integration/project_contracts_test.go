package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestIndependentProjectApproval(t *testing.T) {
	var profiles sync.Map
	var revoked, approved atomic.Bool
	expires := time.Now().UTC().Truncate(time.Microsecond).Add(24 * time.Hour)
	verify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ref := strings.TrimPrefix(r.URL.Path, "/internal/v1/verifications/")
		account, ok := profiles.Load(ref)
		if !ok || r.Header.Get("Authorization") == "" {
			http.NotFound(w, r)
			return
		}
		status := "VERIFIED"
		if revoked.Load() {
			status = "REVOKED"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"verification_id": ref, "status": status, "verification_type": "PROFESSIONAL_CREDENTIAL", "caller_reference": "professional:" + account.(ids.ID).String(), "expires_at": expires, "subject": map[string]any{"subject_type": "PROFESSIONAL", "subject_domain": "professional-services", "subject_id": account}}})
	}))
	defer verify.Close()
	k := domaintest.New(t, platform.ProfessionalServicesService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: verify.URL, Audience: string(platform.VerificationService), Tokens: rt.Cfg.Identity.Signer})
		if e != nil {
			t.Fatal(e)
		}
		return usecases.NewWithVerification(rt, c)
	})
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, received %d %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	create := func(profession string) ids.ID {
		id := k.Account(strings.ToLower(profession) + "@example.test")
		proof := ids.New()
		profiles.Store(proof.String(), id)
		expect(k.Actor(id, "PUT", "/profile", ids.New().String(), map[string]string{"profession": profession, "license_number": "verified-test-licence"}), 200)
		if _, e := k.RT.Pool.Exec(t.Context(), "UPDATE professional_profiles SET state='PENDING',verification_id=$2,version=version+1 WHERE account_id=$1", id, proof); e != nil {
			t.Fatal(e)
		}
		expect(k.Actor(id, "POST", "/profile/verification/refresh", ids.New().String(), nil), 200)
		return id
	}
	contractor, inspector := create("PRINCIPAL_CONTRACTOR"), create("INSPECTOR")
	grant := domainkit.ProjectGrant{ID: ids.New(), Source: platform.DomainIndividualOwner, Property: ids.New(), Project: ids.New(), Approval: ids.New(), Contract: ids.New(), Contractor: contractor, Inspector: inspector, Version: 1, Scope: "Site materials and masonry", Currency: "NGN", Budget: 500000, State: "APPROVED", Expires: expires}
	grant.Digest = grant.ComputeDigest()
	var current atomic.Value
	current.Store(grant)
	var schedule, requestedDigest atomic.Value
	k.Owner.Reply = func(c domaintest.Call) (int, any) {
		base := "/internal/v1/owner/project-authorizations/" + grant.ID.String()
		if c.Method != "GET" || c.Caller != platform.ProfessionalServicesService {
			t.Error("wrong source caller")
		}
		if c.Path == base {
			return 200, current.Load()
		}
		if c.Path == base+"/schedule" && approved.Load() {
			p := schedule.Load().(domainkit.ProjectSchedule)
			if c.Query != "digest="+requestedDigest.Load().(string) {
				t.Errorf("missing digest: %s", c.Query)
			}
			return 200, p
		}
		return 403, nil
	}
	post := func(actor ids.ID, tail string, body any) domaintest.Response {
		return k.Actor(actor, "POST", "/project-contracts"+tail, ids.New().String(), body)
	}
	accept := map[string]any{"source_domain": grant.Source, "grant_id": grant.ID, "digest": grant.Digest}
	expect(post(inspector, "", accept), 403)
	expect(post(contractor, "", accept), 201)
	expect(post(contractor, "", accept), 409)
	root := "/" + grant.Contract.String()
	lines := []domainkit.ProjectLine{{ID: ids.New(), Kind: "MATERIAL", Type: ids.MustParse("0b274e69-abc0-55ce-bb9f-bb9fee0863bf"), Specification: "Cement in sealed bags", Quantity: "1000", Unit: "BAG", Ceiling: 400000}, {ID: ids.New(), Kind: "TRADE", Type: ids.MustParse("4dd8c099-e728-50cd-b421-e90043e61ae7"), Specification: "Repair boundary wall", Quantity: "5", Unit: "DAY", Ceiling: 100001}}
	proposal := map[string]any{"lines": lines, "version": 1}
	expect(post(contractor, root+"/boq", proposal), 400)
	lines[1].Ceiling = 100000
	expect(post(contractor, root+"/boq", proposal), 200)
	p := domainkit.ProjectSchedule{Grant: grant, Version: 1, Lines: lines}
	p.Digest = p.ComputeDigest()
	review := map[string]any{"version": 2, "decision": "APPROVED", "reason": "Quantities and scope checked", "digest": p.Digest}
	expect(post(contractor, root+"/review", review), 403)
	revoked.Store(true)
	expect(post(inspector, root+"/review", review), 403)
	revoked.Store(false)
	review["digest"] = "wrong"
	expect(post(inspector, root+"/review", review), 409)
	review["digest"] = p.Digest
	review["decision"] = "RETURNED"
	expect(post(inspector, root+"/review", review), 200)
	proposal["version"] = 3
	expect(post(contractor, root+"/boq", proposal), 200)
	review["version"] = 4
	review["decision"] = "APPROVED"
	expect(post(inspector, root+"/review", review), 409)
	p.Version = 2
	p.Digest = p.ComputeDigest()
	review["digest"] = p.Digest
	expect(post(inspector, root+"/review", review), 200)
	read := func(caller platform.Service) domaintest.Response {
		return k.Service(caller, ids.Nil, "GET", "/professionals/project-contracts"+root+"/schedule", "", nil)
	}
	expect(read(platform.BusinessOperationsService), 403)
	expect(read(platform.IndividualOwnerService), 200)
	if r := read(platform.ArtisanService); r.Status < 400 {
		t.Fatal("missing source approval")
	}
	schedule.Store(p)
	requestedDigest.Store(p.Digest)
	approved.Store(true)
	if result := expect(read(platform.ArtisanService), 200); result["digest"] != p.Digest {
		t.Fatal(result)
	}
	requestID, key := ids.New(), ids.New().String()
	var attempts atomic.Int32
	var firstKey atomic.Value
	k.Provider.Reply = func(c domaintest.Call) (int, any) {
		if c.Caller != platform.ProfessionalServicesService || c.Actor != contractor || c.Path != "/internal/v1/vendor-artisan/project-supply/requests" || c.Key == "" || c.Key == key || c.Body["digest"] != p.Digest {
			t.Errorf("delegation or request mismatch: %+v", c)
		}
		if attempts.Add(1) == 1 {
			firstKey.Store(c.Key)
			return 503, nil
		}
		if firstKey.Load() != c.Key {
			t.Error("remote key changed")
		}
		return 201, map[string]any{"id": requestID}
	}
	listing := ids.New()
	supply := func(actor ids.ID) domaintest.Response {
		return k.Actor(actor, "POST", "/project-supply/requests", key, domainkit.ProjectRequest{Line: lines[0].ID, Contract: grant.Contract, Digest: p.Digest, Listings: []ids.ID{listing}, Deadline: expires.Add(-time.Hour)})
	}
	expect(supply(inspector), 403)
	if r := supply(contractor); r.Status < 500 {
		t.Fatalf("expected provider outage %s", r.Raw)
	}
	for range 2 {
		if expect(supply(contractor), 201)["id"] != requestID.String() {
			t.Fatal("request replay changed")
		}
	}
	if attempts.Load() != 2 {
		t.Fatalf("request count %d", attempts.Load())
	}
	stale := p
	stale.Grant.Version++
	stale.Grant.Digest = stale.Grant.ComputeDigest()
	stale.Digest = stale.ComputeDigest()
	schedule.Store(stale)
	// Even a signed source response cannot substitute a different approval.
	expect(read(platform.ArtisanService), 403)
	approved.Store(false)
	if r := read(platform.ArtisanService); r.Status < 400 {
		t.Fatal("revoked source")
	}
}
