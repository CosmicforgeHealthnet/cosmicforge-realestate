package integration

import (
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func exerciseProjectDefects(t *testing.T, k *domaintest.Kit, p domainkit.ProjectSchedule, handover string, authority *atomic.Value, revoked *atomic.Bool) {
	t.Helper()
	g := p.Grant
	a := domainkit.DefectAuthority{Contract: g.Contract, Grant: g.ID, Schedule: p.Digest, Approval: g.Digest, Handover: handover, Acceptance: ids.New()}
	path := "/project-contracts/" + g.Contract.String() + "/defects"
	author := ids.New()
	report := domainkit.ProjectDefectInput{Reference: ids.New(), Acceptance: a.Acceptance, Handover: a.Handover, Issue: "Water enters through flashing after inspection"}
	expect := func(r domaintest.Response, want int) domainkit.ProjectDefect {
		t.Helper()
		if r.Status != want {
			t.Fatalf("defect %d want %d %s", r.Status, want, r.Raw)
		}
		if want != 200 {
			return domainkit.ProjectDefect{}
		}
		var v struct{ Data domainkit.ProjectDefects }
		if err := json.Unmarshal(r.Raw, &v); err != nil || v.Data.Scope != a || len(v.Data.Items) != 1 || !v.Data.Items[0].Valid(a) {
			t.Fatalf("unbound defect %s", r.Raw)
		}
		return v.Data.Items[0]
	}
	source := func(key string) domaintest.Response {
		d := serviceauth.Delegation{ActorDomain: g.Source, ActorID: author}
		if key == "" {
			return k.ServiceAs(platform.IndividualOwnerService, d, "GET", "/professionals"+path, "", nil)
		}
		return k.ServiceAs(platform.IndividualOwnerService, d, "POST", "/professionals"+path, key, report)
	}
	key := ids.New().String()
	expect(k.Service(platform.ArtisanService, ids.Nil, "GET", "/professionals"+path, "", nil), 403)
	expect(k.Service(platform.BusinessOperationsService, ids.Nil, "GET", "/professionals"+path, "", nil), 403)
	expect(k.Service(platform.IndividualOwnerService, ids.Nil, "GET", "/professionals"+path, "", nil), 403)
	swapped := a
	swapped.Schedule = strings.Repeat("a", 64)
	authority.Store(swapped)
	expect(source(key), 403)
	authority.Store(a)
	report.Acceptance = ids.New()
	expect(source(ids.New().String()), 409)
	report.Acceptance = a.Acceptance
	first := expect(source(key), 200)
	if first != expect(source(key), 200) || first.Report != report || first.State != "REPORTED" {
		t.Fatal("unsafe defect replay")
	}
	expect(source(ids.New().String()), 409)
	read := func(actor ids.ID) domaintest.Response { return k.Actor(actor, "GET", path, "", nil) }
	expect(read(k.Account("other-contractor@example.test")), 403)
	if expect(read(g.Contractor), 200) != first || expect(read(g.Inspector), 200) != first {
		t.Fatal("misrouted general construction defect")
	}
	send := func(actor ids.ID, op string, old domainkit.ProjectDefect, detail, decision string, want int) domainkit.ProjectDefect {
		t.Helper()
		body := map[string]any{"reference": report.Reference, "version": old.Version, "digest": old.Digest, "detail": detail}
		if decision != "" {
			body["decision"] = decision
		}
		return expect(k.Actor(actor, "POST", path+"/"+op, ids.New().String(), body), want)
	}
	reject := "Flashing still leaks during water test"
	send(g.Inspector, "repair", first, "I repaired it", "", 403)
	repaired := send(g.Contractor, "repair", first, "Renewed metal flashing", "", 200)
	send(g.Contractor, "review", repaired, "Looks good", "RESOLVED", 403)
	send(g.Inspector, "review", first, reject, "RETURNED", 409)
	refused := send(g.Inspector, "review", repaired, reject, "RETURNED", 200)
	again := send(g.Contractor, "repair", refused, "Resealed and fixed joints", "", 200)
	revoked.Store(true)
	expect(source(key), 403)
	send(g.Inspector, "review", again, "Site retest passed", "RESOLVED", 403)
	revoked.Store(false)
	final := send(g.Inspector, "review", again, "Site retest passed", "RESOLVED", 200)
	if final.Version != 5 || final.State != "RESOLVED" || expect(source(""), 200) != final {
		t.Fatal("independent findings did not reach source")
	}
	send(g.Contractor, "repair", final, "Overwrite inspection", "", 409)
	var n int
	if err := k.RT.Pool.QueryRow(t.Context(), "SELECT count(*) FROM professional_project_defects WHERE contract_id=$1", g.Contract).Scan(&n); err != nil || n != 5 {
		t.Fatal(n, err)
	}
}
