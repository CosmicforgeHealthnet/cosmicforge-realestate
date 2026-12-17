package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/migrations"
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
	read(404, false)
	cmd.Checker = cmd.Maker
	send(403)
	cmd.Checker = ids.New()
	p.Role = "ARTISAN"
	send(422)
	p.Role = "VENDOR"
	send(200)
	send(200)
	read(200, false)
	cmd.ID = ids.New()
	send(409)
	p.Version++
	p.Retired = true
	send(400)
	p.Modes, p.Conditions, p.RequiredProofs = nil, nil, nil
	send(200)
	read(200, true)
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
}
