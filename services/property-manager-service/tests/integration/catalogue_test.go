package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// specVolumeRule is the spec §6 marginal tier table in NGN minor units.
func specVolumeRule(mode string) map[string]any {
	return map[string]any{"model": "VOLUME", "mode": mode, "currency": "NGN", "interval": "MONTHLY", "tiers": []map[string]any{
		{"from": 1, "to": 1, "amount_minor": 2_500_000}, {"from": 2, "to": 5, "amount_minor": 2_200_000}, {"from": 6, "to": 10, "amount_minor": 2_000_000},
		{"from": 11, "to": 20, "amount_minor": 1_750_000}, {"from": 21, "amount_minor": 1_500_000}}}
}

// verifyIdentity opens, submits and (through the double) decides the
// manager's identity verification, then reads it back.
func verifyIdentity(t *testing.T, k *kit, fake *fakeVerification, account ids.ID, key string, status string, expires time.Time) string {
	t.Helper()
	c := k.Actor(account, "POST", "/verification-cases", "vid-"+key, map[string]any{"verification_type": "IDENTITY"})
	if c.Status != 201 {
		t.Fatalf("identity case %d %s", c.Status, c.Raw)
	}
	ref := c.Data()
	k.Actor(account, "POST", "/verification-cases/"+ref["id"].(string)+"/submit", "vsub-"+key, map[string]any{"version": ref["version"]})
	fake.decide(ref["verification_id"].(string), status, &expires)
	k.Actor(account, "GET", "/verification-cases/"+ref["id"].(string), "", nil)
	return ref["verification_id"].(string)
}

func TestCatalogueDraftPublicationGatesAndDirectory(t *testing.T) {
	k, fake := firmKit(t)
	mgr := k.Account("nkem@pm.test")

	// Drafting needs no verification.
	if r := k.Actor(mgr, "PATCH", "/profile", "p-1", map[string]any{"display_name": "Nkem Property Care", "bio": "Lekki lettings", "years_experience": 8,
		"languages": []string{"en", "yo"}, "specialisations": []string{"RESIDENTIAL_LETTINGS"}, "emergency_coverage": true}); r.Status != 200 {
		t.Fatalf("profile draft %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(mgr, "PATCH", "/profile", "p-bad", map[string]any{"specialisations": []string{"MAGIC"}, "version": 1}); r.Status != 400 {
		t.Fatalf("free-form specialisation badge: %d", r.Status)
	}
	pkg := k.Actor(mgr, "POST", "/packages", "k-1", map[string]any{"key": "LONG_LET_STANDARD", "name": "Long-let standard", "service_code": "LONG_LET_MANAGEMENT",
		"property_category": "RESIDENTIAL", "inclusions": []string{"Rent tracking", "Quarterly inspection"}, "exclusions": []string{"Major repairs"}})
	if pkg.Status != 201 {
		t.Fatalf("package %d %s", pkg.Status, pkg.Raw)
	}
	pkgID := pkg.Data()["id"].(string)
	book := k.Actor(mgr, "POST", "/price-books", "b-1", map[string]any{"package_id": pkgID, "region_code": "NG-LA", "rule": specVolumeRule("MARGINAL"),
		"addons": []map[string]any{{"key": "MOVE_IN_INSPECTION", "name": "Move-in inspection", "rule": map[string]any{"model": "ONE_OFF", "currency": "NGN", "interval": "ONE_TIME", "unit_amount_minor": 1_500_000}}},
		"tax":    map[string]any{"code": "VAT", "basis_points": 750, "policy_ref": "ng-vat-2026"}})
	if book.Status != 201 {
		t.Fatalf("price book %d %s", book.Status, book.Raw)
	}
	bookID := book.Data()["id"].(string)
	if r := k.Actor(mgr, "POST", "/packages/"+pkgID+"/publish", "kp-0", nil); r.Status != 409 || errCode(r) != "OWNER_NOT_VERIFIED" {
		t.Fatalf("publication needs verification: %d %s", r.Status, r.Raw)
	}

	// The spec's ALL_UNITS tiers fall from 10 to 11 units: blocked until confirmed.
	pv := k.Actor(mgr, "POST", "/price-books/"+bookID+"/preview", "", map[string]any{"rule": specVolumeRule("ALL_UNITS")})
	if pv.Status != 200 || pv.Data()["valid"] != false || len(pv.Data()["non_monotonic_at"].([]any)) == 0 || pv.Data()["non_monotonic_at"].([]any)[0].(float64) != 10 {
		t.Fatalf("preview %d %s", pv.Status, pv.Raw)
	}
	if r := k.Actor(mgr, "POST", "/price-books/"+bookID+"/versions", "bv-bad", map[string]any{"rule": specVolumeRule("ALL_UNITS")}); r.Status != 400 {
		t.Fatalf("unconfirmed non-monotonic rule: %d", r.Status)
	}
	if r := k.Actor(mgr, "POST", "/price-books/"+bookID+"/versions", "bv-usd", map[string]any{"rule": map[string]any{"model": "FIXED_PER_UNIT", "currency": "USD", "interval": "MONTHLY", "unit_amount_minor": 1}}); r.Status != 400 {
		t.Fatalf("a price book has one currency: %d", r.Status)
	}

	verifyIdentity(t, k, fake, mgr, "nkem", "VERIFIED", time.Now().Add(365*24*time.Hour))
	if r := k.Actor(mgr, "POST", "/price-books/"+bookID+"/publish", "bp-0", nil); r.Status != 409 || errCode(r) != "PACKAGE_NOT_PUBLISHED" {
		t.Fatalf("price book before package: %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(mgr, "POST", "/packages/"+pkgID+"/publish", "kp-1", nil); r.Status != 200 {
		t.Fatalf("publish package %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(mgr, "PATCH", "/packages/"+pkgID, "kp-edit", map[string]any{"name": "Renamed"}); r.Status != 409 {
		t.Fatalf("a published version is immutable: %d", r.Status)
	}
	if r := k.Actor(mgr, "POST", "/price-books/"+bookID+"/publish", "bp-1", nil); r.Status != 409 || errCode(r) != "NO_CAPACITY" {
		t.Fatalf("price book needs capacity: %d %s", r.Status, r.Raw)
	}
	k.Actor(mgr, "POST", "/capacity-rules", "cap-1", map[string]any{"service_code": "LONG_LET_MANAGEMENT", "property_category": "RESIDENTIAL", "region_code": "NG-LA", "max_units": 40})
	if r := k.Actor(mgr, "POST", "/price-books/"+bookID+"/publish", "bp-2", nil); r.Status != 200 || r.Data()["from_price_minor"].(float64) != 2_500_000 {
		t.Fatalf("publish price book %d %s", r.Status, r.Raw)
	}
	prof := k.Actor(mgr, "GET", "/profile", "", nil).Data()
	if r := k.Actor(mgr, "POST", "/profile/publish", "pp-0", map[string]any{"consent": false, "version": prof["version"]}); r.Status != 400 {
		t.Fatalf("consent required: %d", r.Status)
	}
	if r := k.Actor(mgr, "POST", "/profile/publish", "pp-1", map[string]any{"consent": true, "version": prof["version"]}); r.Status != 409 || errCode(r) != "CATALOGUE_INCOMPLETE" {
		t.Fatalf("service area required: %d %s", r.Status, r.Raw)
	}
	k.Actor(mgr, "POST", "/service-areas", "a-1", map[string]any{"region_code": "NG-LA", "city": "Lekki"})
	pub := k.Actor(mgr, "POST", "/profile/publish", "pp-2", map[string]any{"consent": true, "version": prof["version"]})
	if pub.Status != 200 || pub.Data()["state"] != "PUBLISHED" {
		t.Fatalf("publish profile %d %s", pub.Status, pub.Raw)
	}
	profileID := pub.Data()["id"].(string)

	// Public discovery: safe fields, verified badges with provenance, live offers.
	dir := k.Public("GET", "/directory?region_code=NG-LA&service_code=LONG_LET_MANAGEMENT&language=yo&emergency=true&capacity_available=true", nil, nil)
	items := dir.Items()
	if dir.Status != 200 || len(items) != 1 {
		t.Fatalf("directory %d %s", dir.Status, dir.Raw)
	}
	raw := string(dir.Raw)
	for _, secret := range []string{"nkem@pm.test", mgr.String(), "owner_id", "email"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("directory leaks %q", secret)
		}
	}
	e := items[0].(map[string]any)
	badges := e["badges"].([]any)
	if len(badges) != 1 || badges[0].(map[string]any)["kind"] != "IDENTITY_VERIFIED" || badges[0].(map[string]any)["source"] != "verification-service" || badges[0].(map[string]any)["expires_at"] == nil {
		t.Fatalf("badges %v", badges)
	}
	offers := e["offers"].([]any)
	if len(offers) != 1 || offers[0].(map[string]any)["from_price_minor"].(float64) != 2_500_000 || offers[0].(map[string]any)["capacity_available"] != true {
		t.Fatalf("offers %v", offers)
	}
	for q, want := range map[string]int{"region_code=NG-AB": 0, "service_code=INSPECTION": 0, "max_from_price_minor=2000000": 0, "max_from_price_minor=2500000": 1, "language=fr": 0, "currency=USD": 0} {
		if n := len(k.Public("GET", "/directory?"+q, nil, nil).Items()); n != want {
			t.Errorf("directory %s: %d, want %d", q, n, want)
		}
	}
	pk := k.Public("GET", "/directory/"+profileID+"/packages", nil, nil).Items()
	if len(pk) != 1 {
		t.Fatalf("public packages %v", pk)
	}
	pb := pk[0].(map[string]any)["price_books"].([]any)[0].(map[string]any)["version"].(map[string]any)
	if pb["rule"].(map[string]any)["mode"] != "MARGINAL" || len(pb["addons"].([]any)) != 1 || pb["tax"].(map[string]any)["code"] != "VAT" {
		t.Fatalf("public price %v", pb)
	}
	if av := k.Public("GET", "/directory/"+profileID+"/availability", nil, nil).Items(); len(av) != 1 || av[0].(map[string]any)["units_available"].(float64) != 40 {
		t.Fatalf("availability %v", av)
	}

	// Published versions are immutable in the database too.
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE price_book_versions SET from_price_minor=1 WHERE state='PUBLISHED'`); err == nil {
		t.Fatal("published price versions must be immutable")
	}
	// A new price version applies to new quotes; the old one is retired, never edited.
	nv := k.Actor(mgr, "POST", "/price-books/"+bookID+"/versions", "bv-2", map[string]any{"rule": map[string]any{"model": "FIXED_PER_UNIT", "currency": "NGN", "interval": "MONTHLY", "unit_amount_minor": 2_300_000}})
	if nv.Status != 201 {
		t.Fatalf("new price version %d %s", nv.Status, nv.Raw)
	}
	k.Actor(mgr, "POST", "/price-books/"+bookID+"/publish", "bp-3", nil)
	vers := k.Actor(mgr, "GET", "/price-books/"+bookID, "", nil).Data()["versions"].([]any)
	if len(vers) != 2 || vers[0].(map[string]any)["state"] != "RETIRED" || vers[1].(map[string]any)["state"] != "PUBLISHED" {
		t.Fatalf("versions %v", vers)
	}
	if f := k.Public("GET", "/directory/"+profileID, nil, nil).Data()["offers"].([]any)[0].(map[string]any)["from_price_minor"].(float64); f != 2_300_000 {
		t.Fatalf("directory shows the current published price, got %v", f)
	}
	if n := k.scalar(`SELECT count(*) FROM outbox_events WHERE event_type IN ('property_manager.catalogue.published.v1','property_manager.profile.published.v1')`).(int64); n != 3 {
		t.Fatalf("catalogue/profile events %d", n)
	}

	// Lapsed identity: hidden from discovery at once, then restricted by the sweep.
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE verification_refs SET expires_at=now()-interval '1 second' WHERE account_id=$1`, mgr); err != nil {
		t.Fatal(err)
	}
	if n := len(k.Public("GET", "/directory", nil, nil).Items()); n != 0 {
		t.Fatal("an owner with a lapsed identity disappears from discovery immediately")
	}
	if r := k.Public("GET", "/directory/"+profileID, nil, nil); r.Status != 404 {
		t.Fatalf("lapsed owner detail: %d", r.Status)
	}
	if err := catalogue.New(k.RT).Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := k.scalar(`SELECT state||':'||coalesce(restricted_reason,'') FROM manager_profiles WHERE id=$1`, profileID); s != "RESTRICTED:VERIFICATION_LAPSED" {
		t.Fatalf("after sweep %v", s)
	}
	// Re-verification lets the manager republish.
	verifyIdentity(t, k, fake, mgr, "nkem2", "VERIFIED", time.Now().Add(365*24*time.Hour))
	prof = k.Actor(mgr, "GET", "/profile", "", nil).Data()
	if r := k.Actor(mgr, "POST", "/profile/publish", "pp-3", map[string]any{"consent": true, "version": prof["version"]}); r.Status != 200 {
		t.Fatalf("republish %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(mgr, "POST", "/profile/pause", "pz-1", map[string]any{}); r.Status != 200 || len(k.Public("GET", "/directory", nil, nil).Items()) != 0 {
		t.Fatalf("pause %d", r.Status)
	}
	if n := k.scalar(`SELECT count(*) FROM outbox_events WHERE event_type='property_manager.profile.withdrawn.v1'`).(int64); n != 2 {
		t.Fatalf("withdrawn events %d", n)
	}
}

func TestFirmCatalogueNeedsCataloguePublish(t *testing.T) {
	k, fake := firmKit(t)
	admin, firm := activeFirm(t, k, fake, "ola@firm.test", "RC4242")
	outsider := k.Account("out@pm.test")
	k.stepUp(admin, "ola@firm.test")
	invID, token := invite(t, k, admin, firm, "ivo@staff.test", roleID(t, k, admin, firm, "FIELD_INSPECTOR"), "inv-ivo")
	ivo := k.accountAs("ivo@staff.test", identity.TypeStaff, map[string]any{"invitation_token": token})
	k.Actor(ivo, "POST", "/staff-invitations/"+invID+"/accept", "acc-ivo", map[string]any{"token": token})

	if r := k.Actor(admin, "PATCH", "/profile", "fp-1", map[string]any{"firm_id": firm, "display_name": "Lagos Estates"}); r.Status != 200 || r.Data()["owner_type"] != "FIRM" {
		t.Fatalf("firm profile %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(ivo, "GET", "/profile?firm_id="+firm, "", nil); r.Status != 200 {
		t.Fatalf("members can read the firm profile: %d", r.Status)
	}
	if r := k.Actor(ivo, "PATCH", "/profile", "fp-2", map[string]any{"firm_id": firm, "bio": "hijack", "version": 1}); r.Status != 403 {
		t.Fatalf("editing needs catalogue.publish: %d", r.Status)
	}
	if r := k.Actor(outsider, "GET", "/profile?firm_id="+firm, "", nil); r.Status != 404 {
		t.Fatalf("non-members: %d", r.Status)
	}
	pkg := k.Actor(admin, "POST", "/packages", "fk-1", map[string]any{"firm_id": firm, "key": "SHORTLET_OPS", "name": "Short-let operations", "service_code": "SHORT_LET_MANAGEMENT", "property_category": "HOSPITALITY"})
	if pkg.Status != 201 {
		t.Fatalf("firm package %d %s", pkg.Status, pkg.Raw)
	}
	if r := k.Actor(outsider, "GET", "/packages/"+pkg.Data()["id"].(string), "", nil); r.Status != 404 {
		t.Fatalf("outsider reads firm package: %d", r.Status)
	}
	// The firm is ACTIVE (KYB verified), so publication is allowed for the firm.
	if r := k.Actor(admin, "POST", "/packages/"+pkg.Data()["id"].(string)+"/publish", "fk-p", nil); r.Status != 200 {
		t.Fatalf("firm package publish %d %s", r.Status, r.Raw)
	}
}
