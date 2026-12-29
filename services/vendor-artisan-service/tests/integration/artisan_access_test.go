package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// An approved company does repairs for owners without the older self-registered
// role. Losing the approval stops new work and keeps the unfinished job open.
func TestApprovedArtisanTakesOwnerWork(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	company := func(email, kind string) (ids.ID, ids.ID) {
		t.Helper()
		owner := k.Account(email)
		exec("UPDATE domain_accounts SET email_verified_at=now(),roles='{}' WHERE id=$1", owner)
		r := k.Actor(owner, "POST", "/onboarding", ids.New().String(), map[string]any{"legal_type": "BUSINESS", "roles": []string{kind}})
		if r.Status != 201 {
			t.Fatal(string(r.Raw))
		}
		workspace, flow := r.Data()["workspace_id"], r.Data()["id"]
		legal, proof, trade, role := ids.New(), ids.New(), ids.New(), ids.New()
		exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'IDENTITY',$3,$3,$4,ARRAY[$5]::uuid[])`, legal, workspace, owner, proof, ids.New())
		exec(`INSERT INTO provider_role_grants(id,workspace_id,role,state) VALUES($1,$2,$3,'ACTIVE')`, role, workspace, kind)
		verified := ids.New()
		exec(`INSERT INTO provider_category_verification_cases(id,workspace_id,application_flow_id,provider_role,category_key,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,$3,$4,lower($4)||'/test',$5,$6,ARRAY[$7]::uuid[])`, trade, workspace, flow, kind, owner, verified, ids.New())
		exec(`INSERT INTO provider_eligibility_reviews(category_case_id,legal_case_id,admin_case_id,legal_verification_id,category_verification_id,state,admin_version,expires_at)
 VALUES($1,$2,$3,$4,$5,'APPROVED',1,now()+interval '1 day')`, trade, legal, ids.New(), proof, verified)
		exec(`INSERT INTO provider_category_grants(role_id,workspace_id,role,category_key,state,category_case_id) VALUES($1,$2,$3,lower($3)||'/test','ACTIVE',$4)`, role, workspace, kind, trade)
		return owner, role
	}
	mason, grant := company("mason@access.test", "ARTISAN")
	seller, _ := company("seller@access.test", "VENDOR")
	property := ids.New()
	send := func(typ string, request ids.ID, status string, version int64, job, provider *ids.ID) {
		t.Helper()
		if err := k.Deliver(usecases.OwnerConsumer, usecases.OwnerHandler(k.RT), ownerMaintenance(t, typ, request, maintenancePayload(request, property, status, version, job, provider))); err != nil {
			t.Fatal(err)
		}
	}
	first, second := ids.New(), ids.New()
	for _, request := range []ids.ID{first, second} {
		send("maintenance.request.created.v1", request, "QUOTING", 3, nil, nil)
	}
	const works = "/owner-work-requests"
	if r := k.Actor(seller, "GET", works, "", nil); r.Status != 403 {
		t.Fatalf("a seller sees repairs: %d", r.Status)
	}
	paths := map[string]string{}
	for _, item := range k.Actor(mason, "GET", works, "", nil).Items() {
		row := item.(map[string]any)
		paths[row["owner_request_id"].(string)] = works + "/" + row["id"].(string)
	}
	if len(paths) != 2 {
		t.Fatal("open repairs", paths)
	}
	quote := map[string]any{"scope": "Seal the crack", "amount_minor": 1500000, "currency": "NGN", "valid_until": time.Now().UTC().Add(72 * time.Hour)}
	if r := k.Actor(mason, "POST", paths[first.String()]+"/quotes", "first", quote); r.Status != 201 {
		t.Fatal(string(r.Raw))
	}
	job := ids.New()
	send("maintenance.request.updated.v1", first, "ASSIGNED", 5, &job, &mason)

	// The company cannot close while the repair is open.
	var open int
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT count(*) FROM provider_open_commitments c JOIN provider_role_grants g USING(workspace_id) WHERE g.id=$1 AND c.kind IN ('OWNER_ASSIGNMENT','OWNER_WORK')`, grant).Scan(&open); err != nil || open != 2 {
		t.Fatal("open commitments", open, err)
	}

	// Suspended: the open request disappears, the assigned job can be finished.
	exec(`UPDATE provider_role_grants SET state='SUSPENDED',version=version+1 WHERE id=$1`, grant)
	items := k.Actor(mason, "GET", works, "", nil).Items()
	if len(items) != 1 || items[0].(map[string]any)["owner_request_id"] != first.String() {
		t.Fatal("repairs after suspension", items)
	}
	if r := k.Actor(mason, "POST", paths[second.String()]+"/quotes", "second", quote); r.Status != 404 {
		t.Fatalf("a suspended artisan quoted an open repair: %d %s", r.Status, r.Raw)
	}
	// Even a repair the owner addressed to this artisan needs the approval.
	send("maintenance.request.updated.v1", second, "QUOTING", 4, nil, &mason)
	if r := k.Actor(mason, "POST", paths[second.String()]+"/quotes", "third", quote); r.Status != 403 || !strings.Contains(string(r.Raw), "ARTISAN_APPROVAL_REQUIRED") {
		t.Fatalf("a suspended artisan quoted: %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(mason, "POST", paths[first.String()]+"/job-events", "attended", map[string]any{"event_type": "ATTENDED"}); r.Status != 201 {
		t.Fatal(string(r.Raw))
	}
	exec(`UPDATE provider_role_grants SET state='ACTIVE',version=version+1 WHERE id=$1`, grant)
	exec(`UPDATE provider_eligibility_reviews SET expires_at=now()-interval '1 minute'`)
	if r := k.Actor(mason, "POST", paths[second.String()]+"/quotes", "fourth", quote); r.Status != 403 {
		t.Fatalf("an expired artisan quoted: %d %s", r.Status, r.Raw)
	}
}
