package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"testing"
)

func TestCategoryExpiryPreservesOtherGrant(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	ctx := t.Context()
	owner := k.Account("grant-expiry@example.test")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", owner)
	r := k.Actor(owner, "POST", "/onboarding", ids.New().String(), map[string]any{"legal_type": "INDIVIDUAL", "roles": []string{"VENDOR"}})
	if r.Status != 201 {
		t.Fatal(string(r.Raw))
	}
	workspace, flow := r.Data()["workspace_id"], r.Data()["id"]
	legal, proof, role := ids.New(), ids.New(), ids.New()
	exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'IDENTITY',$3,$3,$4,ARRAY[$5]::uuid[])`, legal, workspace, owner, proof, ids.New())
	exec(`INSERT INTO provider_role_grants(id,workspace_id,role,state) VALUES($1,$2,'VENDOR','ACTIVE')`, role, workspace)
	for i, key := range []string{"vendor/test/a", "vendor/test/b"} {
		c, v := ids.New(), ids.New()
		exec(`INSERT INTO provider_category_verification_cases(id,workspace_id,application_flow_id,provider_role,category_key,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,$3,'VENDOR',$4,$5,$6,ARRAY[$7]::uuid[])`, c, workspace, flow, key, owner, v, ids.New())
		exec(`INSERT INTO provider_eligibility_reviews(category_case_id,legal_case_id,admin_case_id,legal_verification_id,category_verification_id,state,admin_version,expires_at)
 VALUES($1,$2,$3,$4,$5,'APPROVED',1,now()+$6*interval '1 hour')`, c, legal, ids.New(), proof, v, 2*i-1)
		exec(`INSERT INTO provider_category_grants(role_id,workspace_id,role,category_key,state,category_case_id) VALUES($1,$2,'VENDOR',$3,'ACTIVE',$4)`, role, workspace, key, c)
	}
	for i, want := range []string{"ACTIVE", "EXPIRED", "EXPIRED"} {
		if i == 1 {
			exec(`UPDATE provider_eligibility_reviews SET expires_at=now()-interval '1 hour'`)
		}
		if err := k.App.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		var state string
		var actions, expired int
		err := k.RT.Pool.QueryRow(ctx, `SELECT state,(SELECT count(*) FROM provider_role_actions WHERE role_id=$1),(SELECT count(*) FROM provider_category_grants WHERE role_id=$1 AND state='EXPIRED') FROM provider_role_grants WHERE id=$1`, role).Scan(&state, &actions, &expired)
		if err != nil || state != want || actions != min(i, 1) || expired != min(i+1, 2) {
			t.Fatalf("sweep %d state %s actions %d expired %d %v", i, state, actions, expired, err)
		}
	}
}
