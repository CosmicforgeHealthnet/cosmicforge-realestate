package integration

import (
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A personal account is not a legal subject for either company. A late
// positive signal cannot revive an expired proof for one or both roles.
func TestCommonBusinessProofRevocation(t *testing.T) {
	ctx := t.Context()
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	owner := k.Account("company-portfolio@example.test")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", owner)
	create := func(registration string) (ids.ID, ids.ID) {
		r := k.Actor(owner, "POST", "/workspaces", ids.New().String(), map[string]any{"legal_type": "BUSINESS", "roles": []string{"VENDOR", "ARTISAN"}})
		if r.Status != 201 {
			t.Fatal(string(r.Raw))
		}
		workspace, flow := ids.MustParse(r.Data()["workspace_id"].(string)), r.Data()["id"]
		legal, proof := ids.New(), ids.New()
		exec(`UPDATE provider_workspaces SET legal_name='Depot',registration_country='NG',registration_registry='CAC',registration_number=$2 WHERE id=$1`, workspace, registration)
		exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'BUSINESS_REGISTRATION',$2,$3,$4,ARRAY[$5]::uuid[])`, legal, workspace, owner, proof, ids.New())
		exec("INSERT INTO provider_verified_business_registrations(country,registry,registration_no,workspace_id,verification_id) VALUES('NG','CAC',$1,$2,$3)", registration, workspace, proof)
		for _, role := range []string{"VENDOR", "ARTISAN"} {
			g, category, v := ids.New(), ids.New(), ids.New()
			key := strings.ToLower(role) + "/test"
			exec("UPDATE provider_role_applications SET details=jsonb_build_object('categories',jsonb_build_array($3::text)) WHERE flow_id=$1 AND role=$2", flow, role, key)
			exec("INSERT INTO provider_role_grants(id,workspace_id,role,state) VALUES($1,$2,$3,'ACTIVE')", g, workspace, role)
			exec(`INSERT INTO provider_category_verification_cases(id,workspace_id,application_flow_id,provider_role,category_key,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,$3,$4,$5,$6,$7,ARRAY[$8]::uuid[])`, category, workspace, flow, role, key, owner, v, ids.New())
			exec(`INSERT INTO provider_eligibility_reviews(category_case_id,legal_case_id,admin_case_id,legal_verification_id,category_verification_id,state,admin_version,expires_at)
 VALUES($1,$2,$3,$4,$5,'APPROVED',1,now()+interval '2 hours')`, category, legal, ids.New(), proof, v)
			exec("INSERT INTO provider_category_grants(role_id,workspace_id,role,category_key,state,category_case_id) VALUES($1,$2,$3,$4,'ACTIVE',$5)", g, workspace, role, key, category)
		}
		return workspace, proof
	}
	a, proof := create("TEST-A")
	b, _ := create("TEST-B")
	check := func(w ids.ID, role, cat string) {
		t.Helper()
		r := k.Actor(owner, "GET", "/capabilities?workspace_id="+w.String(), "", nil)
		if r.Status != 200 || len(r.Items()) != 2 {
			t.Fatal("missing dual grants", string(r.Raw))
		}
		for _, row := range r.Items() {
			x := row.(map[string]any)
			if x["role_state"] != role || x["category_state"] != cat {
				t.Fatal(w, x)
			}
		}
	}
	signal := func(subject ids.ID, status string) {
		t.Helper()
		e, err := events.New(ctx, platform.VerificationService, "verification."+strings.ToLower(status)+".v1", "verification", proof, map[string]any{"requested_by_service": platform.ArtisanService, "status": status, "verification_id": proof, "verification_type": "BUSINESS", "subject": map[string]any{"subject_type": "BUSINESS", "subject_domain": platform.DomainArtisan, "subject_id": subject}})
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err = k.RT.ApplyOnce(ctx, usecases.VerificationConsumer, e, usecases.VerificationHandler()); err != nil {
				t.Fatal(err)
			}
		}
	}
	signal(b, "EXPIRED")
	check(a, "ACTIVE", "ACTIVE")
	signal(a, "EXPIRED")
	signal(a, "VERIFIED")
	check(a, "ACTIVE", "EXPIRED")
	for range 2 {
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
	}
	check(a, "EXPIRED", "EXPIRED")
	check(b, "ACTIVE", "ACTIVE")
	var actions int
	if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM provider_role_actions WHERE action='PROOF_EXPIRED'`).Scan(&actions); err != nil || actions != 2 {
		t.Fatal(actions, err)
	}
}
