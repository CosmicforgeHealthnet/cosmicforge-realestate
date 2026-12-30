package legacyview

import (
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Exercise each generated method and template through the same HTTP matcher
// as the live request. generate.py --check compares this inventory with the
// approved ledger, including the independent legacy paths for every method.
func TestDispatchInventory(t *testing.T) {
	variable := regexp.MustCompile(`\{[^}]+\}`)
	sample := ids.New().String()
	var public, internal, denied int
	for k, entry := range catalog.rules {
		path := variable.ReplaceAllString(k.pattern, sample)
		matched := false
		for _, caller := range append(platform.Services(), platform.PropertyOperationsService, "unknown", "") {
			got, ok := Resolve(k.method, path, caller)
			if ok != entry.allowed[caller] {
				t.Fatalf("%s %s caller %q got %v", k.method, k.pattern, caller, ok)
			}
			if !ok {
				continue
			}
			matched = true
			if got.Template != k.pattern || got.Method != k.method || got.OperationID != entry.operation || got.Origin != entry.origin || got.Domain != entry.domain || got.Service != entry.service || got.Internal != entry.internal {
				t.Fatalf("dispatch mismatch %s %s: %+v", k.method, k.pattern, got)
			}
			if got.Internal == (caller == platform.APIGateway) {
				t.Fatal("crossed caller boundary", k.pattern)
			}
			switch got.Origin {
			case Personal:
				if got.Domain != platform.DomainIndividualOwner || got.Service != platform.IndividualOwnerService {
					t.Fatal(got)
				}
			case Business:
				if got.Domain != platform.DomainBusinessOperations || got.Service != platform.BusinessOperationsService {
					t.Fatal(got)
				}
			default:
				t.Fatal(got)
			}
			if got.LegacyPath != entry.target+strings.TrimPrefix(path, entry.prefix) {
				t.Fatal(got)
			}
			if strings.Contains(k.pattern, "/properties/{") ||
				k.method == "GET" && (k.pattern == "/api/v1/property-operations/business/inventory-nodes/{id}/hierarchy" ||
					k.pattern == "/api/v1/property-operations/business/inventory-nodes/{id}/summary") {
				if got.PropertyID.String() != sample {
					t.Fatal("missing property", k.pattern)
				}
			} else if !got.PropertyID.IsZero() {
				t.Fatal("unrelated ID became property", k.pattern)
			}
		}
		switch {
		case !matched:
			denied++
		case entry.internal:
			internal++
		default:
			public++
		}
	}
	if public != 1445+18+14+8+8+2 || internal != 153+2+4+2+3 || denied != 67 {
		t.Fatalf("review route inventory: %d public, %d internal, %d excluded", public, internal, denied)
	}
}

func TestDispatchCallerBoundaries(t *testing.T) {
	id := ids.New().String()
	charge := ids.New().String()
	tests := []struct {
		method, path, target string
		callers              []platform.Service
	}{
		{"GET", "/api/v1/property-operations/personal/properties/" + id, "/api/v1/owner/properties/" + id, []platform.Service{platform.APIGateway}},
		{"GET", "/api/v1/property-operations/business/properties/" + id + "/units", "/api/v1/business/properties/" + id + "/units", []platform.Service{platform.APIGateway}},
		{"GET", "/internal/v1/property-operations/personal/resident-visits/" + id + "/authority", "/internal/v1/owner/resident-visits/" + id + "/authority", []platform.Service{platform.ArtisanService}},
		{"GET", "/internal/v1/property-operations/personal/manager-authorizations/" + id, "/internal/v1/owner/manager-authorizations/" + id, []platform.Service{platform.PropertyManagerService}},
		{"GET", "/internal/v1/property-operations/business/manager-authorizations/" + id, "/internal/v1/business-supply/manager-authorizations/" + id, []platform.Service{platform.PropertyManagerService}},
		{"GET", "/internal/v1/property-operations/business/data-room-grants/" + id + "/authorization", "/internal/v1/business-supply/data-room-grants/" + id + "/authorization", []platform.Service{platform.MediaDocumentService, platform.ProfessionalServicesService}},
		{"POST", "/internal/v1/property-operations/business/cashier-attestations", "/internal/v1/business-supply/cashier-attestations", []platform.Service{platform.PaymentService}},
		{"POST", "/internal/v1/property-operations/business/channel-financial-inputs", "/internal/v1/business-supply/channel-financial-inputs", []platform.Service{platform.PaymentService, platform.AdminService}},
		{"POST", "/internal/v1/property-operations/business/partner-records/dispute/" + id + "/transitions", "/internal/v1/business-supply/partner-records/dispute/" + id + "/transitions", []platform.Service{platform.ArtisanService, platform.AdminService, platform.ProfessionalServicesService}},
		{"POST", "/internal/v1/property-operations/personal/sale-offers", "/internal/v1/owner/sale-offers", []platform.Service{platform.MarketplaceService}},
		{"POST", "/api/v1/property-operations/business/project-authorizations/" + id + "/payments/authorize", "/api/v1/business/project-authorizations/" + id + "/payments/authorize", []platform.Service{platform.APIGateway}},
		{"GET", "/internal/v1/property-operations/personal/project-authorizations/" + id + "/charges/" + charge, "/internal/v1/owner/project-authorizations/" + id + "/charges/" + charge, []platform.Service{platform.ArtisanService, platform.PaymentService}},
		{"GET", "/internal/v1/property-operations/business/project-authorizations/" + id + "/charges/" + charge, "/internal/v1/business-supply/project-authorizations/" + id + "/charges/" + charge, []platform.Service{platform.ArtisanService, platform.PaymentService}},
	}
	for _, tc := range tests {
		for _, caller := range platform.Services() {
			expected := false
			for _, allowed := range tc.callers {
				expected = expected || caller == allowed
			}
			got, ok := Resolve(tc.method, tc.path, caller)
			if ok != expected || ok && got.LegacyPath != tc.target {
				t.Fatalf("%s %s caller %q: %+v, allowed %v", tc.method, tc.path, caller, got, ok)
			}
			if !ok {
				continue
			}
			const query = "after=one%2Ftwo&filter=a&filter=b"
			u := url.URL{Path: tc.path, RawPath: "/invalid%2Fpath", RawQuery: query}
			got.RewriteURL(&u)
			if u.RawPath != "" || u.Path != tc.target || u.RequestURI() != tc.target+"?"+query {
				t.Fatal("stale or modified request URL", u.RequestURI())
			}
		}
	}
}

func TestDispatchRejectsAmbiguousAndCredentialRoutes(t *testing.T) {
	const pub = "/api/v1/property-operations/"
	id := ids.New().String()
	for _, path := range []string{
		pub + "personal/auth/login", pub + "business/auth/mfa", pub + "personal/me", pub + "business/auth/organisation", pub + "personal/me/email/verification",
		pub + "personal/sessions/" + id, pub + "business/devices", pub + "business/account", pub + "business/staff/invitations/accept",
		pub + "auth/exchange", pub + "business/partner", pub + "business/webhooks", "/api/v1/owner/properties/" + id, "/api/v1/business/properties",
		"/.well-known/jwks.json", "/webhooks/v1/business-channels/provider/" + id, pub + "personal/properties/invalid",
		pub + "business/properties/00000000-0000-0000-0000-000000000000",
	} {
		for _, method := range []string{"GET", "POST", "PATCH", "PUT", "DELETE"} {
			if result, ok := Resolve(method, path, platform.APIGateway); ok {
				t.Fatalf("accepted credential or unsupported path %s %s: %+v", method, path, result)
			}
		}
	}
	for _, token := range []string{"", ".", "..", "a/../b", "a//b", "%2f", "a%252fb", "a\\b", "a%3Fb", "a?b", "a#b", "a;b", "a\n", "a\000", "a\tb", "all/"} {
		if _, ok := Resolve("GET", pub+"business/staff/"+token, platform.APIGateway); ok {
			t.Fatalf("accepted ambiguous segment %q", token)
		}
	}
	for _, method := range []string{"get", "HEAD", "OPTIONS", "TRACE", "GET ", "POST"} {
		if _, ok := Resolve(method, pub+"business/properties/"+id, platform.APIGateway); ok {
			t.Fatalf("accepted non-contract method %q", method)
		}
	}
}

func TestScopedInventoryRewritesOnlyPropertySegment(t *testing.T) {
	canonical, origin := ids.New(), ids.New()
	for _, pair := range [][2]string{{"personal", "owner"}, {"business", "business"}} {
		u, err := url.Parse("/api/v1/property-operations/" + pair[0] + "/properties/" + canonical.String() + "/units?limit=10")
		if err != nil {
			t.Fatal(err)
		}
		route, ok := Resolve("GET", u.EscapedPath(), platform.APIGateway)
		if !ok || route.PropertyID != canonical || !route.RewritePropertyURL(u, origin) {
			t.Fatalf("property graph route not resolved in %s", pair[0])
		}
		if u.Path != "/api/v1/"+pair[1]+"/properties/"+origin.String()+"/units" || u.RawQuery != "limit=10" {
			t.Fatalf("property graph changed non-property routing data: %s", u)
		}
	}
}
