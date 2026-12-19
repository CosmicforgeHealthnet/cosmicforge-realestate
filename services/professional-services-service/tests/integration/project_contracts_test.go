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

func TestIndependentProjectApproval(t *testing.T)  { exerciseIndependentProject(t, false, false) }
func TestIndependentProjectVariation(t *testing.T) { exerciseIndependentProject(t, true, false) }
func TestPrincipalContractorCompany(t *testing.T)  { exerciseIndependentProject(t, false, true) }
func exerciseIndependentProject(t *testing.T, variation, company bool) {
	t.Helper()
	business := newCompanyVerification()
	var profiles sync.Map
	var revoked, approved atomic.Bool
	expires := time.Now().UTC().Truncate(time.Microsecond).Add(24 * time.Hour)
	verify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if company && business.handle(t, w, r) {
			return
		}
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
	if company {
		companyID := business.enrol(t, k, contractor, inspector)
		grant.Company = &companyID
	}
	grant.Digest = grant.ComputeDigest()
	var current atomic.Value
	current.Store(grant)
	var schedule, requestedDigest, defectScope atomic.Value
	k.Owner.Reply = func(c domaintest.Call) (int, any) {
		base := "/internal/v1/owner/project-authorizations/" + current.Load().(domainkit.ProjectGrant).ID.String()
		if c.Method != "GET" || c.Caller != platform.ProfessionalServicesService {
			t.Error("wrong source caller")
		}
		if c.Path == base {
			return 200, current.Load()
		}
		if c.Path == base+"/defect-authority" && approved.Load() {
			return 200, defectScope.Load()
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
	unrelated := grant
	unrelated.Project = ids.New()
	current.Store(unrelated)
	expect(post(contractor, "", accept), 403)
	current.Store(grant)
	if company {
		business.tender(t, k, contractor, inspector, grant, &current)
	} else {
		expect(post(contractor, "", accept), 201)
	}
	expect(post(contractor, "", accept), 409)
	root := "/" + grant.Contract.String()
	lines := []domainkit.ProjectLine{{ID: ids.New(), Kind: "MATERIAL", Type: ids.MustParse("0b274e69-abc0-55ce-bb9f-bb9fee0863bf"), Specification: "Cement in sealed bags", Quantity: "1000", Unit: "BAG", Ceiling: 400000}, {ID: ids.New(), Kind: "TRADE", Type: ids.MustParse("4dd8c099-e728-50cd-b421-e90043e61ae7"), Specification: "Repair boundary wall", Quantity: "5", Unit: "DAY", Ceiling: 100001}}
	proposal := map[string]any{"lines": lines, "version": 1}
	expect(post(contractor, root+"/boq", proposal), 400)
	lines[1].Ceiling = 100000
	if company {
		lines[1].Ceiling = 90000
		equipment := domainkit.ProjectEquipment{Listing: ids.New(), Revision: 1, Start: expires.Add(-8 * time.Hour), Deadline: expires.Add(-9 * time.Hour), Deposit: 2000, Tax: 300}
		lines = append(lines, domainkit.ProjectLine{ID: ids.New(), Kind: "EQUIPMENT", Specification: "Pump hire for drainage", Unit: "HOUR", Quantity: "2", Type: ids.New(), Ceiling: 10000, Equipment: &equipment})
		proposal["lines"] = lines
		business.status.Store("REVOKED")
		expect(post(contractor, root+"/boq", proposal), 403)
		business.status.Store("VERIFIED")
	}
	expect(post(contractor, root+"/boq", proposal), 200)
	p := domainkit.ProjectSchedule{Grant: grant, Version: 1, Lines: lines}
	p.Digest = p.ComputeDigest()
	queue := func(actor ids.ID, want int) []any {
		t.Helper()
		r := k.Actor(actor, "GET", "/inspection-requests", "", nil)
		if strings.Contains(string(r.Raw), "ceiling_minor") {
			t.Fatal("price in inspection notice")
		}
		body := expect(r, want)
		if want != 200 {
			return nil
		}
		items, _ := body["items"].([]any)
		return items
	}
	queue(contractor, 403)
	if pending := queue(inspector, 200); len(pending) != 1 || pending[0].(map[string]any)["digest"] != p.Digest {
		t.Fatal("incorrect inspection version")
	}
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
	if len(queue(inspector, 200)) != 0 {
		t.Fatal("reviewed request remained pending")
	}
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
	if variation {
		var attempts atomic.Int32
		k.Provider.Reply = func(c domaintest.Call) (int, any) {
			if c.Caller != platform.ProfessionalServicesService || c.Actor != contractor || c.Path != "/internal/v1/vendor-artisan/project-supply/seal" || c.Key != "boq-seal-"+p.Digest || c.Body["digest"] != p.Digest {
				t.Error("unexpected schedule seal request")
			}
			seal := domainkit.ProjectSeal{Contract: grant.Contract, Digest: p.Digest, Revision: p.Version}
			switch attempts.Add(1) {
			case 1:
				return 503, nil
			case 2:
				seal.Revision++
			}
			return 200, seal
		}
		replacement := append([]domainkit.ProjectLine(nil), p.Lines...)
		replacement[0].Specification = "Substitute sealed grade 42.5"
		v := domainkit.ProjectVariation{Previous: p.Digest, Reason: "Original grade discontinued"}
		next := map[string]any{"version": 5, "lines": replacement}
		expect(post(contractor, root+"/boq", next), 409)
		next["variation"] = v
		replacement[0].Quantity = "999"
		expect(post(contractor, root+"/boq", next), 409)
		replacement[0].Quantity = p.Lines[0].Quantity
		expect(post(inspector, root+"/boq", next), 403)
		if attempts.Load() != 0 {
			t.Fatal("unapproved scope reached seal")
		}
		if r := post(contractor, root+"/boq", next); r.Status < 500 {
			t.Fatalf("expected seal outage, got %d", r.Status)
		}
		expect(post(contractor, root+"/boq", next), 409)
		expect(post(contractor, root+"/boq", next), 200)
		alt := domainkit.ProjectSchedule{Grant: grant, Version: p.Version + 1, Lines: replacement, Variation: &v}
		alt.Digest = alt.ComputeDigest()
		expect(read(platform.ArtisanService), 403)
		review["version"] = 6
		expect(post(inspector, root+"/review", review), 409)
		review["digest"] = alt.Digest
		expect(post(contractor, root+"/review", review), 403)
		review["decision"] = "RETURNED"
		expect(post(inspector, root+"/review", review), 200)
		next["version"] = 7
		delete(next, "variation")
		expect(post(contractor, root+"/boq", next), 409)
		next["variation"] = v
		expect(post(contractor, root+"/boq", next), 200)
		alt.Version++
		alt.Digest = alt.ComputeDigest()
		review["version"], review["digest"], review["decision"] = 8, alt.Digest, "APPROVED"
		expect(post(inspector, root+"/review", review), 200)
		requestedDigest.Store(alt.Digest)
		expect(read(platform.ArtisanService), 403)
		schedule.Store(alt)
		if got := expect(read(platform.ArtisanService), 200); got["digest"] != alt.Digest || attempts.Load() != 3 {
			t.Fatal("reinspection or seal replay failed")
		}
		exerciseProjectProgress(t, k, alt, &current)
		return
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
	checkProfessionalConflict(t, k, requestID, inspector)
	booking := ids.New()
	report := domainkit.ProjectOutcome{Grant: grant.ID, Contract: grant.Contract, Schedule: p.Digest, Total: 490000, Currency: "NGN", Lines: []domainkit.ProjectLineOutcome{
		{Line: lines[0].ID, Request: requestID, Amount: 400000, Evidence: strings.Repeat("a", 64), Orders: 2, Consumed: "995", Waste: "5", Loss: "0", Returned: "0"},
		{Line: lines[1].ID, Request: ids.New(), Amount: 90000, Evidence: strings.Repeat("b", 64), Booking: &booking},
	}}
	if company {
		start := time.Now().UTC().Truncate(time.Microsecond)
		report.Lines[1].Workmanship = &domainkit.ProjectWorkmanship{ID: ids.New(), Booking: booking, Terms: "Wall repair for 30 days", Start: start, End: start.Add(30 * 24 * time.Hour)}
		report.Total += 8000
		report.Lines = append(report.Lines, domainkit.ProjectLineOutcome{Line: lines[2].ID, Request: ids.New(), Amount: 8000, Evidence: strings.Repeat("c", 64), Hire: &domainkit.ProjectHireReceipt{Agreement: strings.Repeat("d", 64), Invoice: strings.Repeat("e", 64), Refund: 2000, Usage: 110}})
	}
	photo := domainkit.ProjectPhoto{Request: report.Lines[1].Request, Booking: booking, Digest: report.Lines[1].Evidence, Phase: "AFTER"}
	var substitute atomic.Bool
	k.Provider.Reply = func(c domaintest.Call) (int, any) {
		if c.Caller != platform.ProfessionalServicesService || c.Actor != inspector || c.Path != "/internal/v1/vendor-artisan/project-supply/evidence" || c.Body["grant_id"] != nil || c.Body["photo"].(map[string]any)["booking_id"] != booking.String() {
			t.Error("incorrect inspector delegation")
		}
		selected := photo
		if substitute.Load() {
			selected.Request = ids.New()
		}
		return 200, map[string]any{"photo": selected, "link": domainkit.VisitLink{URL: "https://media.example.test/evidence", Expires: time.Now().UTC().Add(time.Minute)}}
	}
	readPhoto := func() domaintest.Response { return k.Actor(inspector, "POST", "/project-supply/evidence", "", photo) }
	expect(readPhoto(), 200)
	substitute.Store(true)
	expect(readPhoto(), 503)
	report.Digest = report.ComputeDigest()
	var incomplete atomic.Bool
	k.Provider.Reply = func(c domaintest.Call) (int, any) {
		if c.Method != "GET" || c.Path != "/internal/v1/vendor-artisan/project-supply/contracts"+root+"/completion" || !strings.Contains(c.Query, p.Digest) || c.Caller != platform.ProfessionalServicesService {
			t.Errorf("unexpected completion read %+v", c)
		}
		out := report
		if incomplete.Load() {
			out.Lines = out.Lines[:1]
			out.Total = 400000
			out.Digest = out.ComputeDigest()
		}
		return 200, out
	}
	path := root + "/handover"
	final := func(svc platform.Service) domaintest.Response {
		return k.Service(svc, ids.Nil, "GET", "/professionals/project-contracts"+path, "", nil)
	}
	show := func() domaintest.Response { return k.Actor(inspector, "GET", "/project-contracts"+path, "", nil) }
	incomplete.Store(true)
	expect(show(), 409)
	incomplete.Store(false)
	expect(show(), 200)
	hand := map[string]any{"version": 5, "digest": report.Digest, "reason": "Site quantities and report ready"}
	expect(post(inspector, path, hand), 403)
	proposed := expect(post(contractor, path, hand), 200)
	assess := map[string]any{"version": 6, "decision": "RETURNED", "reason": "Clarify disposal of recorded waste", "digest": proposed["digest"]}
	expect(post(contractor, path+"/review", assess), 403)
	expect(post(inspector, path+"/review", assess), 200)
	expect(final(platform.IndividualOwnerService), 403)
	hand["version"], hand["reason"] = 7, "Disposal confirmed against site records"
	second := expect(post(contractor, path, hand), 200)
	assess["version"], assess["decision"], assess["reason"] = 8, "APPROVED", "Checked trade report and material reconciliation"
	expect(post(inspector, path+"/review", assess), 409)
	assess["digest"] = second["digest"]
	verified := expect(post(inspector, path+"/review", assess), 200)
	expect(final(platform.BusinessOperationsService), 403)
	expect(final(platform.ArtisanService), 403)
	if r := expect(final(platform.IndividualOwnerService), 200); r["digest"] != verified["digest"] {
		t.Fatal(r)
	}
	exerciseProjectDefects(t, k, p, verified["digest"].(string), &defectScope, &revoked)
	revoked.Store(true)
	expect(final(platform.IndividualOwnerService), 403)
	revoked.Store(false)
	stale := p
	stale.Grant.Version++
	stale.Grant.Digest = stale.Grant.ComputeDigest()
	stale.Digest = stale.ComputeDigest()
	schedule.Store(stale)
	expect(final(platform.IndividualOwnerService), 403)
	// Even a signed source response cannot substitute a different approval.
	expect(read(platform.ArtisanService), 403)
	approved.Store(false)
	if r := read(platform.ArtisanService); r.Status < 400 {
		t.Fatal("revoked source")
	}
	// Independent designs are scoped to a verified professional, property and
	// source appointment. An unrelated report cannot be substituted by a client.
	designer := create("ARCHITECT")
	for _, source := range []platform.Domain{platform.DomainIndividualOwner, platform.DomainBusinessOperations} {
		appointment, reportID, wrongReport := ids.New(), ids.New(), ids.New()
		g := grant
		g.ID, g.Source, g.Contract, g.Property, g.Project = ids.New(), source, ids.New(), ids.New(), ids.New()
		var projected atomic.Value
		serve := func(c domaintest.Call) (int, any) {
			if c.Method != "GET" || !strings.HasSuffix(c.Path, "/project-authorizations/"+g.ID.String()) {
				t.Error("wrong design source path")
			}
			return 200, projected.Load()
		}
		designGrant := func(media ids.ID) domaintest.Response {
			candidate := g
			if !candidate.BindDesign(&appointment, &media) {
				t.Fatal("invalid fixture design")
			}
			candidate.Digest = candidate.ComputeDigest()
			projected.Store(candidate)
			terms := map[string]any{"source_domain": source, "grant_id": candidate.ID, "digest": candidate.Digest}
			if candidate.Company != nil {
				opened := k.Actor(contractor, "POST", "/construction-tenders", ids.New().String(), terms)
				if opened.Status != 201 {
					return opened
				}
				return k.Actor(contractor, "POST", "/construction-tenders/"+candidate.Contract.String()+"/accept", ids.New().String(), terms)
			}
			return post(contractor, "", terms)
		}
		if source == platform.DomainIndividualOwner {
			k.Owner.Reply = serve
			engagement := ids.New()
			if _, e := k.RT.Pool.Exec(t.Context(), `INSERT INTO owner_engagements(id,owner_appointment_id,professional_account_id,professional_ref,property_id,purpose,status,owner_version)
 VALUES($1,$2,$3,$3,$4,'OTHER','ACCEPTED',4)`, engagement, appointment, designer, g.Property); e != nil {
				t.Fatal(e)
			}
			if _, e := k.RT.Pool.Exec(t.Context(), `INSERT INTO owner_engagement_updates(id,engagement_id,update_type,body,created_by)
 VALUES($1,$2,'REPORT',jsonb_build_object('report_media_id',$3::uuid,'report_signed',true),$4)`, ids.New(), engagement, reportID, designer); e != nil {
				t.Fatal(e)
			}
		} else {
			k.Business.Reply = serve
			if _, e := k.RT.Pool.Exec(t.Context(), `INSERT INTO appointments(id,business_appointment_id,organisation_id,property_id,professional_account_id,kind,title,state,business_state,report_reference)
 VALUES($1,$2,$3,$4,$5,'ARCHITECT','Site plans','COMPLETED','COMPLETED',$6)`, ids.New(), appointment, ids.New(), g.Property, designer, reportID); e != nil {
				t.Fatal(e)
			}
		}
		expect(designGrant(wrongReport), 403)
		expect(designGrant(reportID), 201)
	}
}
