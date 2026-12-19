package integration

import (
	"slices"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestTradeCertificationAndEquipmentScope(t *testing.T) {
	ctx := t.Context()
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	actor := k.Account("artisan-evidence@example.test")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", actor)
	call := func(method, path string, input any, status int) map[string]any {
		t.Helper()
		r := k.Actor(actor, method, path, ids.New().String(), input)
		if r.Status != status {
			t.Fatalf("%s expected %d, received %d: %s", path, status, r.Status, r.Raw)
		}
		return r.Data()
	}
	draft := call("POST", "/onboarding", map[string]any{"legal_type": "INDIVIDUAL", "roles": []string{"ARTISAN"}}, 201)
	workspace, flow := draft["workspace_id"].(string), draft["id"].(string)
	root := "/workspaces/" + workspace
	current := call("GET", root, nil, 200)
	call("PATCH", root, map[string]any{"expected_version": current["version"], "legal_name": "Example Artisan"}, 200)
	const trade = "artisan/building-construction-trades/masonry-bricklaying"
	const other = "artisan/manpower-property-support/equipment-operators"
	call("PUT", "/onboarding/"+flow+"/role-details/ARTISAN", map[string]any{"expected_version": 1, "details": map[string]any{"categories": []string{trade}, "regions": []string{"NG-LA"}}}, 200)
	call("POST", "/onboarding/"+flow+"/submit", nil, 202)
	k.Media.Reply = func(c domaintest.Call) (int, any) {
		media := ids.MustParse(strings.TrimPrefix(c.Path, "/internal/v1/media/"))
		return 200, domainkit.MediaRef{ID: media, OwnerDomain: "artisan", OwnerType: "USER", OwnerID: actor, Class: "VERIFICATION_DOCUMENT", Classification: "DOMAIN_RESTRICTED", Status: "READY", ScanStatus: "CLEAN"}
	}
	upload := func(key string) ids.ID {
		id := ids.New()
		exec(`INSERT INTO provider_category_verification_uploads(media_id,workspace_id,application_flow_id,provider_role,category_key,opened_by)
 VALUES($1,$2,$3,'ARTISAN',$4,$5)`, id, workspace, flow, key, actor)
		return id
	}
	labels := []string{"TRADE_QUALIFICATION", "WORK_EXPERIENCE", "TRADE_CERTIFICATION", "TRADE_EQUIPMENT"}
	media := []ids.ID{upload(trade), upload(trade), upload(trade), upload(other)}
	path := root + "/verification-cases"
	body := map[string]any{"role": "ARTISAN", "category_key": other, "requirement_key": "CATEGORY_ELIGIBILITY", "media_ids": media, "evidence_types": labels}
	call("POST", path, body, 422)
	body["category_key"] = trade
	call("POST", path, body, 422)
	media[3] = upload(trade)
	labels[2] = "PRODUCT_CERTIFICATION"
	call("POST", path, body, 400)
	labels[2] = "TRADE_CERTIFICATION"
	body["media_ids"], body["evidence_types"] = media[2:], labels[2:]
	call("POST", path, body, 422)
	body["media_ids"], body["evidence_types"] = media, labels
	call("POST", path, body, 201)
	var got []string
	if err := k.RT.Pool.QueryRow(ctx, `SELECT evidence_types FROM provider_category_verification_cases WHERE workspace_id=$1
 AND category_key=$2 AND provider_role='ARTISAN' AND verification_id IS NULL AND evidence_media_ids=$3::uuid[]`, workspace, trade, media).Scan(&got); err != nil || !slices.Equal(got, labels) {
		t.Fatalf("unverified dossier lost its label ordering: %v, %v", got, err)
	}
}
