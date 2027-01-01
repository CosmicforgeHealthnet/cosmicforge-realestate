package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// publishManagerProfile verifies the manager's identity at the real
// verification-service and publishes a long-let package, capacity, price book
// and service area in Lagos; it returns the profile id.
func publishManagerProfile(t *testing.T, p *crossEnv, tok, name string) string {
	t.Helper()
	profile, _ := publishManagerOffer(t, p, tok, name, "LONG_LET_MANAGEMENT", "RESIDENTIAL", map[string]any{"model": "FIXED_PER_UNIT", "currency": "NGN", "interval": "MONTHLY", "unit_amount_minor": 5000000})
	return profile
}

// publishManagerOffer verifies the manager's identity and publishes one
// package of serviceCode for category with a Lagos price book (rule),
// capacity and service area; it returns the profile and price book ids.
func publishManagerOffer(t *testing.T, p *crossEnv, tok, name, serviceCode, category string, rule map[string]any) (string, string) {
	t.Helper()
	pm := func(method, path string, body any) response {
		return p.as(tok, method, "/api/v1/property-manager"+path, body)
	}
	data := func(r response, status int) map[string]any {
		t.Helper()
		mustStatus(t, r, status)
		var out map[string]any
		r.data(t, &out)
		return out
	}
	doc := p.platformEnv.upload(t, tok, "VERIFICATION_DOCUMENT", "application/pdf", "NATIONAL_ID", pdf("manager identity "+name))
	vid := data(pm("POST", "/verification-cases", map[string]any{"verification_type": "IDENTITY"}), 201)["id"].(string)
	data(pm("POST", "/verification-cases/"+vid+"/evidence", map[string]any{"media_id": doc, "evidence_type": "ID_DOCUMENT_FRONT"}), 201)
	data(pm("POST", "/verification-cases/"+vid+"/submit", map[string]any{"version": data(pm("GET", "/verification-cases/"+vid, nil), 200)["version"]}), 200)
	eventually(t, 60*time.Second, "manager identity VERIFIED by verification-service", func() bool {
		return data(pm("GET", "/verification-cases/"+vid, nil), 200)["status"] == "VERIFIED"
	})
	data(pm("PATCH", "/profile", map[string]any{"display_name": name, "languages": []string{"en"}}), 200)
	pkg := data(pm("POST", "/packages", map[string]any{"key": serviceCode, "name": name + " package", "service_code": serviceCode, "property_category": category}), 201)["id"].(string)
	data(pm("POST", "/packages/"+pkg+"/publish", nil), 200)
	data(pm("POST", "/capacity-rules", map[string]any{"service_code": serviceCode, "property_category": category, "region_code": "NG-LA", "max_units": 20}), 201)
	book := data(pm("POST", "/price-books", map[string]any{"package_id": pkg, "region_code": "NG-LA", "rule": rule}), 201)["id"].(string)
	data(pm("POST", "/price-books/"+book+"/publish", nil), 200)
	data(pm("POST", "/service-areas", map[string]any{"region_code": "NG-LA"}), 201)
	prof := data(pm("GET", "/profile", nil), 200)
	data(pm("POST", "/profile/publish", map[string]any{"consent": true, "version": prof["version"]}), 200)
	return prof["id"].(string), book
}

// TestPMJ01RegistrationVerificationPublicationAndSearchRealProcess certifies
// J01 with real processes (gateway, PM, verification, media, notification,
// Business, Marketplace, JetStream): an independent manager registers with a
// passwordless emailed code, is verified by the real verification-service,
// publishes a priced profile, and is then found in the Business app's
// manager search and in the Marketplace manager directory (projected from
// PM's published event); pausing the profile withdraws it from both. Owner
// search on the same published profile is certified by
// TestPMJ03J05J06J21AppointmentToHandoverRealProcess (owner platform).
func TestPMJ01RegistrationVerificationPublicationAndSearchRealProcess(t *testing.T) {
	p := startCrossPlatform(t)
	b := onboardBusiness(t, p)
	tok, _ := p.domainUser(platform.DomainPropertyManager, "j01@manager.cross")
	customer, _ := p.domainUser(platform.DomainMarketplace, "browser@customer.cross")
	search := func() (string, string) {
		r := b.must(b.owner, "GET", "/managers/search?region_code=NG-LA", nil, 200)
		m := p.as(customer, "GET", "/api/v1/marketplace/managers?region_code=NG-LA", nil)
		return string(r.body), string(m.body)
	}
	if biz, _ := search(); strings.Contains(biz, "J01 Lettings") {
		t.Fatal("an unpublished manager is not discoverable")
	}
	profile := publishManagerProfile(t, p, tok, "J01 Lettings")
	if biz, _ := search(); !strings.Contains(biz, profile) {
		t.Fatalf("the Business app finds the published manager: %s", biz)
	}
	eventually(t, 60*time.Second, "Marketplace projects the published manager", func() bool {
		_, mkt := search()
		return strings.Contains(mkt, profile)
	})
	page := "/api/v1/marketplace/managers/"
	if r := mustStatus(t, p.as(customer, "GET", page+profile, nil), 200); !strings.Contains(string(r.body), "J01 Lettings") {
		t.Fatalf("the page of the manager: %s", r.body)
	}
	mustStatus(t, p.as(customer, "GET", page+ids.New().String(), nil), 404)
	mustStatus(t, p.as(tok, "POST", "/api/v1/property-manager/profile/pause", map[string]any{}), 200)
	if biz, _ := search(); strings.Contains(biz, profile) {
		t.Fatal("a paused profile is withdrawn from Business search")
	}
	eventually(t, 60*time.Second, "Marketplace withdraws the paused manager", func() bool {
		_, mkt := search()
		return !strings.Contains(mkt, profile)
	})
}
