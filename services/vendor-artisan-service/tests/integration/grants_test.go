package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"strings"
	"testing"
)

func TestCategoryExpiryPreservesOtherGrant(t *testing.T) { grantExpiry(t, false) }
func TestEvidenceSignalsPreserveOtherGrant(t *testing.T) { grantExpiry(t, true) }
func grantExpiry(t *testing.T, signals bool) {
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
	var firstCase, firstProof, secondMedia ids.ID
	for i, key := range []string{"vendor/test/a", "vendor/test/b"} {
		c, v, media := ids.New(), ids.New(), ids.New()
		if i == 0 {
			firstCase, firstProof = c, v
		} else {
			secondMedia = media
		}
		exec(`INSERT INTO provider_category_verification_cases(id,workspace_id,application_flow_id,provider_role,category_key,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,$3,'VENDOR',$4,$5,$6,ARRAY[$7]::uuid[])`, c, workspace, flow, key, owner, v, media)
		hours := 2*i - 1
		if signals {
			hours = 2
		}
		exec(`INSERT INTO provider_eligibility_reviews(category_case_id,legal_case_id,admin_case_id,legal_verification_id,category_verification_id,state,admin_version,expires_at)
 VALUES($1,$2,$3,$4,$5,'APPROVED',1,now()+$6*interval '1 hour')`, c, legal, ids.New(), proof, v, hours)
		exec(`INSERT INTO provider_category_grants(role_id,workspace_id,role,category_key,state,category_case_id) VALUES($1,$2,'VENDOR',$3,'ACTIVE',$4)`, role, workspace, key, c)
	}
	apply := func(source platform.Service, kind, status string, id ids.ID, body map[string]any, consumer string, h domainkit.Handler) {
		t.Helper()
		body["status"] = status
		event, err := events.New(ctx, source, kind+"."+strings.ToLower(status)+".v1", kind, id, body)
		if err != nil {
			t.Fatal(err)
		}
		forged := event
		forged.Producer = string(platform.MarketplaceService)
		if err = k.RT.ApplyOnce(ctx, consumer, forged, h); err == nil {
			t.Fatal("forged event applied")
		}
		for range 2 {
			if err = k.RT.ApplyOnce(ctx, consumer, event, h); err != nil {
				t.Fatal(err)
			}
		}
	}
	if signals {
		verify := func(subject ids.ID, status string) {
			apply(platform.VerificationService, "verification", status, firstProof, map[string]any{"requested_by_service": platform.ArtisanService, "verification_id": firstProof, "verification_type": "PROVIDER_CATEGORY", "subject": map[string]any{"subject_type": "PROVIDER_CATEGORY", "subject_domain": platform.DomainArtisan, "subject_id": subject}}, usecases.VerificationConsumer, usecases.VerificationHandler())
		}
		verify(ids.New(), "EXPIRED")
		verify(firstCase, "VERIFIED")
		var state string
		if e := k.RT.Pool.QueryRow(ctx, "SELECT status FROM provider_evidence_signals WHERE source_id=$1", firstProof).Scan(&state); e != nil || state != "VERIFIED" {
			t.Fatalf("subject scope: %s %v", state, e)
		}
		verify(firstCase, "EXPIRED")
		verify(firstCase, "VERIFIED")
		exec("UPDATE provider_eligibility_reviews SET expires_at=now()+interval '1 day' WHERE category_case_id=$1", firstCase)
	}
	for i, want := range []string{"ACTIVE", "EXPIRED", "EXPIRED"} {
		if i == 1 && signals {
			for _, state := range []string{"READY", "DELETED", "READY"} {
				apply(platform.MediaDocumentService, "media", state, secondMedia, map[string]any{"media_id": secondMedia, "owner": map[string]any{"owner_domain": platform.DomainArtisan, "owner_type": "USER", "owner_id": owner}}, usecases.MediaConsumer, usecases.MediaHandler())
			}
			var n int
			if e := k.RT.Pool.QueryRow(ctx, "SELECT count(*) FROM provider_evidence_signals WHERE status IN ('DELETED','EXPIRED')").Scan(&n); e != nil || n != 2 {
				t.Fatalf("evidence projection %d, %v", n, e)
			}
		} else if i == 1 {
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
