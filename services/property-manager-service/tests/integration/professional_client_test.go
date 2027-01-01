package integration

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity/identitytest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// professionalsDouble keeps for whom and with what each call was made.
type professionalsDouble struct {
	mu    sync.Mutex
	paths []string
	orgs  []ids.ID
	who   []ids.ID
	body  map[string]any
}

func (d *professionalsDouble) Do(ctx context.Context, req httpx.Request, out any) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	v := requestcontext.From(ctx)
	d.paths, d.orgs, d.who, d.body = append(d.paths, req.Method+" "+req.Path), append(d.orgs, v.OrganizationID), append(d.who, v.Actor.ID), map[string]any{}
	if raw, ok := req.Body.(json.RawMessage); ok {
		_ = json.Unmarshal(raw, &d.body)
	}
	return json.Unmarshal([]byte(`{"data":{"state":"OPEN"}}`), out)
}

// TestManagerWorksWithProfessionalsUnderMandate: a live mandate that
// delegates professionals.appoint, its own property, and nothing that binds
// the owner or spends money. The end of the mandate ends the access.
func TestManagerWorksWithProfessionalsUnderMandate(t *testing.T) {
	ps, mail := &professionalsDouble{}, &identitytest.Capture{}
	k := build(t, app.Deps{Professionals: ps, Identity: identity.Deps{Mailer: mail}}, mail, nil)
	mgr, stranger := k.Account("ola@pm.test"), k.Account("stranger@pm.test")
	ends := time.Now().UTC().Add(60 * 24 * time.Hour)
	give := func(state string, version int64, assignment, property ids.ID, capabilities ...string) string {
		t.Helper()
		p := assignmentPayload(assignment, property, mgr, state, version, ends)
		p["capabilities"] = capabilities
		event := "manager.assignment.created.v1"
		if version > 1 {
			event = "manager.assignment.updated.v1"
		}
		if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, event, assignment, p)); err != nil {
			t.Fatal(err)
		}
		return k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, assignment).(string)
	}
	assignment, property := ids.New(), ids.New()
	decision := map[string]any{"allowed": true, "state": "ACTIVE", "assignment_id": assignment, "expires_at": ends, "permission_version": 1}
	k.Owner.Reply = func(c domaintest.Call) (int, any) {
		if c.Method != "GET" || !strings.HasSuffix(c.Path, "/manager-authorizations/"+assignment.String()) || !strings.Contains(c.Query, "property_id="+property.String()) || !strings.Contains(c.Query, "capability=professionals.appoint") {
			return 403, map[string]any{"code": "WRONG_SCOPE", "message": "Unexpected decision scope"}
		}
		return 200, decision
	}
	mandate := give("ACTIVE", 1, assignment, property, "professionals.appoint")
	bare := give("ACTIVE", 1, ids.New(), ids.New(), "maintenance.coordinate")
	at := func(m string) string { return "/professional-services/OWNER/" + m }
	status := func(what string, r domaintest.Response, want int) {
		t.Helper()
		if r.Status != want {
			t.Fatalf("%s: %d %s, want %d", what, r.Status, r.Raw, want)
		}
	}
	ask := map[string]any{"service": "BUILDING_INSPECTION", "party_role": "OWNER", "origin_id": ids.New(), "authority_reference": "I am the owner"}
	status("request", k.Actor(mgr, "POST", at(mandate)+"/requests", "q1", ask), 200)
	if ps.orgs[0].String() != mandate || ps.who[0] != mgr || ps.body["property_ref"] != property.String() || ps.body["party_role"] != "MANAGER" || ps.body["origin_type"] != "MANAGEMENT_MANDATE" || ps.body["origin_id"] != mandate || ps.body["authority_reference"] != "owner-assignment:"+assignment.String() {
		t.Fatalf("request %v %v %v", ps.orgs, ps.who, ps.body)
	}
	status("reports", k.Actor(mgr, "GET", at(mandate)+"/reports", "", nil), 200)
	status("visit", k.Actor(mgr, "POST", at(mandate)+"/bookings/"+ids.New().String()+"/answer", "b1", map[string]any{}), 200)
	for _, entry := range []map[string]any{{"allows_access": true}, {"ALLOWS_ACCESS": true}, {"scope": "whole site"}} {
		status("booking cannot grant entry", k.Actor(mgr, "POST", at(mandate)+"/bookings/"+ids.New().String()+"/answer", ids.New().String(), entry), 403)
	}
	status("offerings", k.Actor(mgr, "GET", at(mandate)+"/offerings?accepting=true", "", nil), 200)
	status("offering readback", k.Actor(mgr, "GET", at(mandate)+"/offerings/"+ids.New().String(), "", nil), 200)
	waive := "/requests/" + ids.New().String() + "/conflict/waive"
	consent := map[string]any{"digest": strings.Repeat("a", 64), "name": "Ola Lee"}
	n := len(ps.paths)
	status("without personal confirmation", k.Actor(mgr, "POST", at(mandate)+waive, "waive-0", consent), 403)
	if len(ps.paths) != n {
		t.Fatal("unconfirmed waiver reached professionals")
	}
	k.stepUp(mgr, "ola@pm.test")
	status("confirmed waiver", k.Actor(mgr, "POST", at(mandate)+waive, "waive-1", consent), 200)
	if len(ps.paths) != n+1 || ps.orgs[n].String() != mandate || ps.who[n] != mgr || ps.body["digest"] != consent["digest"] {
		t.Fatal("waiver binding")
	}
	n = len(ps.paths)
	status("insufficient authority after confirmation", k.Actor(mgr, "POST", at(bare)+waive, "waive-2", consent), 403)
	status("unassigned directory", k.Actor(stranger, "GET", at(mandate)+"/offerings", "", nil), 404)
	status("missing directory permission", k.Actor(mgr, "GET", at(bare)+"/offerings", "", nil), 403)
	status("wrong timeline", k.Actor(mgr, "GET", at(mandate)+"/timeline?property_ref="+ids.New().String(), "", nil), 403)
	status("foreign project", k.Actor(mgr, "POST", at(mandate)+"/requests", "q-project", map[string]any{"project_ref": ids.New()}), 403)
	ask["property_ref"] = ids.New()
	status("another property", k.Actor(mgr, "POST", at(mandate)+"/requests", "q2", ask), 403)
	status("another manager", k.Actor(stranger, "GET", at(mandate)+"/reports", "", nil), 404)
	status("capability not delegated", k.Actor(mgr, "GET", at(bare)+"/reports", "", nil), 403)
	for _, step := range []string{"/quotes/{id}/accept", "/charges/{id}/answer", "/charges/{id}/pay", "/tenders/{id}/award"} {
		status(step, k.Actor(mgr, "POST", at(mandate)+strings.Replace(step, "{id}", ids.New().String(), 1), "m1", map[string]any{}), 404)
	}
	status("duplicate property", k.Actor(mgr, "GET", at(mandate)+"/timeline?property_ref="+property.String()+"&property_ref="+ids.New().String(), "", nil), 403)
	decision["allowed"] = false
	for _, suffix := range []string{"files/" + ids.New().String() + "/complete", "evidence/" + ids.New().String() + "/download", "reports/" + ids.New().String() + "/files/" + ids.New().String() + "/download"} {
		status("revoked at source before event", k.Actor(mgr, "POST", at(mandate)+"/"+suffix, ids.New().String(), map[string]any{}), 403)
	}
	status("directory revoked at source", k.Actor(mgr, "GET", "/professionals?mandate_source=OWNER&mandate_id="+mandate, "", nil), 403)
	decision["allowed"] = true
	for _, x := range []struct {
		field string
		value any
		want  int
	}{
		{"assignment_id", ids.New(), 403}, {"expires_at", time.Now().UTC().Add(-time.Hour), 403}, {"state", "SUSPENDED", 403}, {"permission_version", 2, 409},
	} {
		old := decision[x.field]
		decision[x.field] = x.value
		status("live mismatch "+x.field, k.Actor(mgr, "GET", at(mandate)+"/reports", "", nil), x.want)
		decision[x.field] = old
	}
	if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE owner_mandates SET updated_at=now()-interval '2 days',last_verified_at=NULL WHERE id=$1`, mandate); err != nil {
		t.Fatal(err)
	}
	status("stale directory", k.Actor(mgr, "GET", "/professionals?mandate_source=OWNER&mandate_id="+mandate, "", nil), 409)
	status("stale offerings", k.Actor(mgr, "GET", at(mandate)+"/offerings", "", nil), 409)
	status("stale reports", k.Actor(mgr, "GET", at(mandate)+"/reports", "", nil), 409)
	for _, suffix := range []string{"files/" + ids.New().String() + "/complete", "evidence/" + ids.New().String() + "/download", "reports/" + ids.New().String() + "/files/" + ids.New().String() + "/download"} {
		status("private file on stale mandate", k.Actor(mgr, "POST", at(mandate)+"/"+suffix, ids.New().String(), map[string]any{}), 409)
	}
	give("REVOKED", 2, assignment, property, "professionals.appoint")
	status("confirmed waiver after revocation", k.Actor(mgr, "POST", at(mandate)+waive, "waive-3", consent), 403)
	for _, suffix := range []string{"files/" + ids.New().String() + "/complete", "evidence/" + ids.New().String() + "/download", "reports/" + ids.New().String() + "/files/" + ids.New().String() + "/download"} {
		status("private file after revocation", k.Actor(mgr, "POST", at(mandate)+"/"+suffix, ids.New().String(), map[string]any{}), 403)
	}
	status("after revocation", k.Actor(mgr, "GET", at(mandate)+"/reports", "", nil), 403)
	status("directory after revocation", k.Actor(mgr, "GET", at(mandate)+"/offerings", "", nil), 403)
	if len(ps.paths) != n {
		t.Fatalf("refused calls were sent: %v", ps.paths[n:])
	}
}
