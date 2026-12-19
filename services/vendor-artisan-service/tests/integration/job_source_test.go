package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func jobSourceView(t *testing.T, k *domaintest.Kit, actor ids.ID, id string, want int) map[string]any {
	t.Helper()
	r := k.Actor(actor, "GET", "/artisan/jobs/"+id+"/source", "", nil)
	if r.Status != want {
		t.Fatalf("source wanted %d got %d %s", want, r.Status, r.Raw)
	}
	if want != 200 {
		return nil
	}
	for _, s := range []string{"actor_id", "approval_id", "digest", "contractor_id", "property_id", "budget_minor", "command_id", "access_requirements", "description", "deadline_approval", "assignment_id", "organisation_id"} {
		if strings.Contains(string(r.Raw), s) {
			t.Fatal("source data leak", s)
		}
	}
	return r.Data()
}

func exerciseManagedJobOrigin(t *testing.T, k *domaintest.Kit, seller ids.ID, job string, g *domainkit.ManagedGrant) {
	t.Helper()
	saved := *g
	defer func() { *g = saved }()
	jobSourceView(t, k, k.Account("wrong-company-for-job@example.test"), job, 404)
	check := jobSourceView(t, k, seller, job, 200)
	if check["via_property_manager"] != true || check["source"] != "BUSINESS" || check["approval_by"] != "BUSINESS" || check["version"] != 1.0 {
		t.Fatal(check)
	}
	fail := func() {
		t.Helper()
		jobSourceView(t, k, seller, job, 409)
		res := k.Actor(seller, "POST", "/artisan/job-requests/"+job+"/assess", ids.New().String(), map[string]any{"version": 1, "detail": "No current scope"})
		if res.Status != 409 {
			t.Fatalf("assessed with stale grant %d %s", res.Status, res.Raw)
		}
		*g = saved
	}
	g.Assignment = ids.New()
	fail()
	g.Approval = ids.New()
	fail()
	g.Actor = ids.New()
	fail()
	g.Terms.Scope = "Unapproved work"
	fail()
	g.Terms.Deadline = time.Now().UTC().Add(-time.Hour)
	fail()
	g.Digest = strings.Repeat("c", 64)
	fail()
	g.Decision = &domainkit.SupplyDecision{Action: "CANCEL", ID: ids.New()}
	fail()
}

func exerciseDirectOwnerJobOrigin(t *testing.T, k *domaintest.Kit, seller ids.ID, terms domainkit.ManagedTerms) {
	t.Helper()
	cmd, owner := ids.New(), ids.New()
	g := domainkit.ManagedGrant{Command: cmd, Assignment: cmd, Property: ids.New(), Actor: owner, Manager: owner, Approval: ids.New(), Action: domainkit.ManagedService, Digest: strings.Repeat("a", 64), Terms: terms}
	prev := k.Owner.Reply
	defer func() { k.Owner.Reply = prev }()
	k.Owner.Reply = func(c domaintest.Call) (int, any) {
		if c.Caller != platform.ArtisanService || c.Method != "GET" || c.Path != domainkit.OwnerPrefix+"/managed-supply/"+cmd.String() || !c.Actor.IsZero() {
			t.Error("invalid direct Owner grant", c)
		}
		return 200, g
	}
	v := k.Service(platform.IndividualOwnerService, ids.Nil, "POST", "/vendor-artisan/managed-supply", ids.New().String(), domainkit.ManagedDispatch{Source: "OWNER", Command: cmd})
	if v.Status != 201 {
		t.Fatalf("owner intake %d %s", v.Status, v.Raw)
	}
	job := v.Data()["id"].(string)
	a := jobSourceView(t, k, seller, job, 200)
	if a["via_property_manager"] != false || a["source"] != "OWNER" || a["approval_by"] != "OWNER" {
		t.Fatal(a)
	}
	g.Approval = ids.New()
	jobSourceView(t, k, seller, job, 409)
	denied := k.Actor(seller, "POST", "/artisan/job-requests/"+job+"/assess", ids.New().String(), map[string]any{"version": 1, "detail": "No longer approved"})
	if denied.Status != 409 {
		t.Fatal("approved changed Owner grant", denied.Status)
	}
	// A refusal is still safe after authority has lapsed.
	decline := k.Actor(seller, "POST", "/artisan/job-requests/"+job+"/decline", ids.New().String(), map[string]any{"version": 1, "detail": "Outside current authorization"})
	if decline.Status != 200 {
		t.Fatal("refusal blocked", decline.Status)
	}
}
