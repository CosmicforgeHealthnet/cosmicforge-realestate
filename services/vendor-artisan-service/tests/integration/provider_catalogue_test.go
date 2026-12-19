package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func TestPublicationRequiresDistinctApprovalAndForwardRevision(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	seed, err := catalogue.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = seed.Apply(t.Context(), k.RT.Pool); err != nil {
		t.Fatal(err)
	}
	const base = "/vendor-artisan/taxonomy/"
	p := domainkit.ProviderPolicy{TypeID: ids.MustParse("0b274e69-abc0-55ce-bb9f-bb9fee0863bf"), Role: "VENDOR", SchemaVersion: 1, Version: 1, EffectiveAt: time.Now().UTC().Add(-time.Minute), Modes: []string{"READY_STOCK"}, Conditions: []string{"NEW"}, RequiredProofs: []string{"LEGAL", "CATEGORY"}}
	cmd := domainkit.ProviderPolicyCommand{ID: ids.New(), Maker: ids.New(), Checker: ids.New()}
	read := func(status int, retired bool) {
		t.Helper()
		r := k.Service(platform.MarketplaceService, ids.Nil, "GET", base+p.TypeID.String()+"/effective-policy", "", nil)
		if r.Status != status || status == 200 && r.Data()["retired"] != retired {
			t.Fatalf("effective %d %s", r.Status, r.Raw)
		}
	}
	send := func(status int) {
		t.Helper()
		cmd.Policy = p
		cmd.Digest, err = p.Digest()
		if err != nil {
			t.Fatal(err)
		}
		r := k.Service(platform.AdminService, ids.Nil, "POST", base+"commands", ids.New().String(), cmd)
		if r.Status != status {
			t.Fatalf("publication %d %s", r.Status, r.Raw)
		}
	}
	browse := func(path string, want int) []any {
		t.Helper()
		r := k.Service(platform.MarketplaceService, ids.Nil, "GET", "/vendor-artisan/categories"+path, "", nil)
		if r.Status != 200 || len(r.Items()) != want || strings.Contains(string(r.Raw), "publication_policy") || strings.Contains(string(r.Raw), "attributes") {
			t.Fatalf("marketplace category %s: %d", path, r.Status)
		}
		return r.Items()
	}
	browse("", 17)
	vendor := browse("?role=VENDOR", 9)
	browse("?role=ARTISAN", 8)
	if r := k.Service(platform.MarketplaceService, ids.Nil, "GET", "/vendor-artisan/categories?role=ARTISAN&parent_id="+vendor[0].(map[string]any)["id"].(string), "", nil); r.Status != 404 {
		t.Fatal("cross-role tree", r.Status)
	}
	if r := k.Service(platform.AdminService, ids.Nil, "GET", "/vendor-artisan/categories", "", nil); r.Status != 403 {
		t.Fatal("unapproved directory reader", r.Status)
	}
	read(404, false)
	owner, other := k.Account("suggest@example.test"), k.Account("private@example.test")
	var parent ids.ID
	if e := k.RT.Pool.QueryRow(t.Context(), "SELECT parent_id FROM provider_taxonomy_nodes WHERE id=$1", p.TypeID).Scan(&parent); e != nil {
		t.Fatal(e)
	}
	if _, e := k.RT.Pool.Exec(t.Context(), "UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", owner); e != nil {
		t.Fatal(e)
	}
	suggest := func() domaintest.Response {
		return k.Actor(owner, "POST", "/category-requests", ids.New().String(), map[string]any{"parent_id": parent, "label": "Strong cement", "reason": "Recognise regional naming"})
	}
	proposal := suggest()
	if proposal.Status != 201 || suggest().Status != 409 {
		t.Fatal(string(proposal.Raw))
	}
	requestID := ids.MustParse(proposal.Data()["id"].(string))
	mine := func(actor ids.ID, path string) []any {
		t.Helper()
		resp := k.Actor(actor, "GET", path, "", nil)
		if resp.Status != 200 {
			t.Fatal(string(resp.Raw))
		}
		return resp.Items()
	}
	if len(mine(other, "/category-requests")) != 0 {
		t.Fatal("cross-account access")
	}
	adminQueue := func() []any {
		return k.Service(platform.AdminService, ids.Nil, "GET", "/vendor-artisan/taxonomy/requests", "", nil).Items()
	}
	if len(adminQueue()) != 1 {
		t.Fatal("missing suggestion")
	}
	if r := k.Service(platform.MarketplaceService, ids.Nil, "GET", "/vendor-artisan/taxonomy/requests", "", nil); r.Status != 403 {
		t.Fatal("reviewer queue exposed")
	}

	cmd.Checker = cmd.Maker
	send(403)
	cmd.Checker = ids.New()
	p.Role = "ARTISAN"
	send(422)
	p.Role = "VENDOR"
	p.Request = &requestID
	send(409)
	p.Aliases = []string{"Strong cement"}
	p.Brands = []string{"Example", "EXAMPLE"}
	send(400)
	p.Brands = []string{"Example"}
	p.Collections = []string{"Foundations"}
	p.Units = []string{"DAY"}
	send(400)
	p.Units = []string{"BAG"}
	p.Regions = []string{"NG-la"}
	send(400)
	p.Regions = []string{"NG-LA"}
	p.Grades = []string{"42.5", "42.5"}
	send(400)
	p.Grades = []string{"42.5"}
	p.RiskTier = "RESTRICTED"
	send(400)
	p.RequiredProofs = append(p.RequiredProofs, "SAFETY", "CERTIFICATION")
	p.Display = &domainkit.ProviderCategoryDisplay{Icon: "https://example.test/untrusted", Order: 12, Labels: map[string]string{"fr": "Ciment haute resistance"}}
	send(400)
	p.Display.Icon = "cement-bag"
	send(200)
	formPath := "/categories/" + p.TypeID.String()
	form := k.Actor(owner, "GET", formPath+"/schema", "", nil)
	if form.Status != 200 || strings.Contains(string(form.Raw), requestID.String()) || form.Data()["effective_policy"].(map[string]any)["risk_tier"] != "RESTRICTED" {
		t.Fatalf("invalid policy projection %s", form.Raw)
	}
	units := k.Actor(owner, "GET", "/units", "", nil)
	if units.Status != 200 || len(units.Data()["definitions"].([]any)) != 20 || len(units.Items()) != 20 {
		t.Fatal("missing unit definitions")
	}
	attrs := map[string]any{"brand": "Example", "condition": "NEW", "unit_of_sale": "BAG", "bag_weight_kg": 50, "grade": "42.5"}
	validate := func(revision int, want int) {
		t.Helper()
		r := k.Actor(owner, "POST", formPath+"/validate", ids.New().String(), map[string]any{"role": "VENDOR", "schema_version": 1, "policy_version": revision, "attributes": attrs})
		if r.Status != want || want == 200 && r.Data()["policy_checked"] != true {
			t.Fatalf("validation %d %s", r.Status, r.Raw)
		}
	}
	validate(1, 200)
	validate(2, 409)
	attrs["grade"] = "32.5"
	validate(1, 422)
	attrs["grade"] = "42.5"
	attrs["unit_of_sale"] = "L"
	validate(1, 422)
	attrs["unit_of_sale"] = "BAG"
	localized := browse("?q=Ciment+haute&locale=fr", 1)[0].(map[string]any)
	if localized["name"] != "Ciment haute resistance" || localized["locale"] != "fr" || localized["icon"] != "cement-bag" || localized["display_order"] != float64(12) || localized["id"] != p.TypeID.String() {
		t.Fatal("lost canonical identity or localized label", localized)
	}
	browse("?q=Ciment+haute&locale=en", 0)
	if len(mine(owner, "/brands?role=VENDOR")) != 1 || len(mine(owner, "/collections?role=ARTISAN")) != 0 || len(mine(owner, "/collections?role=VENDOR")) != 1 {
		t.Fatal("display scope")
	}
	if len(mine(owner, "/categories?role=VENDOR&q=strong+cement")) != 1 || len(adminQueue()) != 0 || mine(owner, "/category-requests")[0].(map[string]any)["state"] != "MAPPED" {
		t.Fatal("mapping not effective")
	}

	send(200)
	read(200, false)
	browse("?q=Strong+cement", 1)
	cmd.ID = ids.New()
	p.Request = nil
	p.Aliases, p.Brands, p.Collections = nil, nil, nil
	send(409)
	p.Version++
	p.Retired = true
	send(400)
	p.Modes, p.Conditions, p.RequiredProofs = nil, nil, nil
	send(400)
	p.RiskTier, p.Grades, p.Units, p.Regions = "", nil, nil, nil
	p.Display = nil
	send(200)
	read(200, true)
	validate(1, 409)
	validate(2, 409)
	browse("?q=Strong+cement", 0)
	browse("?q=Ciment+haute&locale=fr", 0)
	if len(mine(owner, "/brands")) != 0 || len(mine(owner, "/collections")) != 0 || len(mine(owner, "/categories?role=VENDOR&q=strong+cement")) != 0 {
		t.Fatal("retired display policy")
	}
	for range 2 {
		if e := k.App.Sweep(t.Context()); e != nil {
			t.Fatal(e)
		}
	}
	var count int
	for _, topic := range []string{"artisan.taxonomy.applied.v1", "artisan.taxonomy.effective.v1"} {
		if e := k.RT.Pool.QueryRow(t.Context(), "SELECT count(*) FROM outbox_events WHERE event_type=$1", topic).Scan(&count); e != nil || count != 2 {
			t.Fatalf("%s count %d %v", topic, count, e)
		}
	}
	if e := k.RT.Pool.QueryRow(t.Context(), "SELECT count(*) FROM provider_policy_activations WHERE delivered_at IS NOT NULL").Scan(&count); e != nil || count != 2 {
		t.Fatalf("activation count %d %v", count, e)
	}
}

func TestProviderCatalogueImportsPinnedDraftIdempotently(t *testing.T) {
	db := testkit.NewDatabase(t, migrations.FS)
	ctx := t.Context()
	seed, err := catalogue.Open()
	if err != nil {
		t.Fatal(err)
	}
	before, err := seed.Inspect(ctx, db.Pool)
	if err != nil || before.Nodes != 1455 || before.NewNodes != 1455 || before.Conflicts != 0 || before.Applied {
		t.Fatalf("dry run: %+v %v", before, err)
	}
	first, err := seed.Apply(ctx, db.Pool)
	if err != nil || first.NewNodes != 1455 || !first.Applied {
		t.Fatalf("apply: %+v %v", first, err)
	}
	second, err := seed.Apply(ctx, db.Pool)
	if err != nil || second.NewNodes != 0 || !second.Applied || second.SHA256 != first.SHA256 {
		t.Fatalf("second apply: %+v %v", second, err)
	}
	var vendors, artisans, links, drafts, units int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE level='PRODUCT_TYPE'),count(*) FILTER(WHERE level='SERVICE_TYPE'),
		count(*) FILTER(WHERE level='CROSS_LINK'),(SELECT count(*) FROM provider_taxonomy_schema_drafts),
		(SELECT count(*) FROM provider_taxonomy_seed_units) FROM provider_taxonomy_nodes`).Scan(&vendors, &artisans, &links, &drafts, &units); err != nil {
		t.Fatal(err)
	}
	if vendors != 802 || artisans != 287 || links != 23 || drafts != vendors+artisans || units != 20 {
		t.Fatalf("imported nodes do not match approved input counts: %d %d %d %d %d", vendors, artisans, links, drafts, units)
	}
	if _, err = seed.RollbackDraft(ctx, db.Pool, "wrong"); err == nil {
		t.Fatal("unconfirmed rollback")
	}
	if _, err = db.Pool.Exec(ctx, "UPDATE provider_taxonomy_nodes SET label='Changed' WHERE id=$1", seed.Nodes[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err = seed.Apply(ctx, db.Pool); err == nil {
		t.Fatal("undetected draft drift")
	}
	if _, err = seed.RollbackDraft(ctx, db.Pool, seed.SHA256); err == nil {
		t.Fatal("rollback erased changed label")
	}
	if _, err = db.Pool.Exec(ctx, "UPDATE provider_taxonomy_nodes SET label=$2 WHERE id=$1", seed.Nodes[0].ID, seed.Nodes[0].Name); err != nil {
		t.Fatal(err)
	}
	rolled, err := seed.RollbackDraft(ctx, db.Pool, seed.SHA256)
	if err != nil || rolled.Applied || rolled.NewNodes != 1455 {
		t.Fatalf("draft rollback: %+v %v", rolled, err)
	}
	if _, err = seed.Apply(ctx, db.Pool); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Pool.Exec(ctx, `INSERT INTO provider_publication_policies(id,type_id,schema_version,revision,effective_at,policy,digest,maker_id,checker_id)
 SELECT $1,node_id,version,1,now(),'{}',repeat('0',64),$2,$3 FROM provider_taxonomy_schema_drafts LIMIT 1`, ids.New(), ids.New(), ids.New()); err != nil {
		t.Fatal(err)
	}
	if _, err = seed.RollbackDraft(ctx, db.Pool, seed.SHA256); err == nil {
		t.Fatal("rollback allowed after policy")
	}
	if kept, err := seed.Inspect(ctx, db.Pool); err != nil || !kept.Applied {
		t.Fatalf("policy rollback lost data %v", err)
	}
}
