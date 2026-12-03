package e2e

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// TestPMGatewayForgedTokensAndMassAssignmentRealProcess consolidates the
// spec §26 OWASP cases for the Property Manager surface at the real gateway
// (S26-01): a tampered, re-signed-as-none or signature-stripped manager token
// is refused; tokens of other actor domains are refused by PM, and a PM token
// by the other domains; PM's internal and admin-only routes are not reachable
// through the public gateway; and server-owned fields (state, owner,
// account, decision) cannot be mass-assigned through the public API.
func TestPMGatewayForgedTokensAndMassAssignmentRealProcess(t *testing.T) {
	p := startCrossPlatform(t)
	manager, managerID := p.domainUser(platform.DomainPropertyManager, "owasp@manager.cross")
	other, _ := p.domainUser(platform.DomainPropertyManager, "victim@manager.cross")
	customer, _ := p.domainUser(platform.DomainMarketplace, "owasp@customer.cross")
	artisan, _ := p.domainUser(platform.DomainArtisan, "owasp@artisan.cross")
	pm := func(tok, method, path string, body any) response {
		return p.as(tok, method, "/api/v1/property-manager"+path, body)
	}
	refused := func(what string, r response, codes ...int) {
		t.Helper()
		for _, c := range codes {
			if r.status == c {
				return
			}
		}
		t.Fatalf("%s: got %d %s", what, r.status, r.body)
	}
	mustStatus(t, pm(manager, "GET", "/me", nil), 200)

	// Forged tokens.
	parts := strings.Split(manager, ".")
	if len(parts) != 3 {
		t.Fatalf("access token is not a JWS: %d parts", len(parts))
	}
	claims := map[string]any{}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || json.Unmarshal(raw, &claims) != nil {
		t.Fatalf("claims: %v", err)
	}
	enc := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	tampered := map[string]any{}
	for k, v := range claims {
		tampered[k] = v
	}
	tampered["sub"] = ids.New().String()
	tampered["roles"] = []string{"admin"}
	for name, tok := range map[string]string{
		"tampered claims, original signature": parts[0] + "." + enc(tampered) + "." + parts[2],
		"alg none":                            enc(map[string]any{"alg": "none", "typ": "JWT"}) + "." + parts[1] + ".",
		"signature stripped":                  parts[0] + "." + parts[1] + ".",
		"random signature":                    parts[0] + "." + parts[1] + "." + base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("x", 64))),
		"garbage":                             "not-a-token",
	} {
		refused(name, pm(tok, "GET", "/me", nil), 401)
	}
	refused("no token", send(t, "GET", p.gateway+"/api/v1/property-manager/me", "", "", nil, ""), 401)

	// Actor-domain isolation in both directions.
	refused("marketplace token on PM", pm(customer, "GET", "/me", nil), 401, 403)
	refused("artisan token on PM", pm(artisan, "GET", "/mandates", nil), 401, 403)
	refused("PM token on Marketplace", p.as(manager, "GET", "/api/v1/marketplace/me", nil), 401, 403)
	refused("PM token on Business", p.as(manager, "GET", "/api/v1/business/properties", nil), 401, 403)
	refused("PM token on artisan", p.as(manager, "GET", "/api/v1/artisan/work-requests", nil), 401, 403)
	refused("PM token on admin", p.as(manager, "GET", "/api/v1/admin/cases", nil), 401, 403)

	// Internal and admin-only routes are not on the public surface.
	request := ids.New().String()
	refused("admin decision through the public API", pm(manager, "POST", "/admin/privacy-requests/"+request+"/decision", map[string]any{"decision": "APPROVED"}), 404, 405)
	refused("legal hold through the public API", pm(manager, "POST", "/legal-holds", map[string]any{"account_id": managerID, "reason": "Self-placed hold"}), 404, 405)
	refused("internal prefix through the gateway", send(t, "POST", p.gateway+"/internal/v1/property-manager/legal-holds", manager, "", map[string]any{"account_id": managerID, "reason": "Through the gateway"}, ids.New().String()), 401, 403, 404)

	// Mass assignment of server-owned fields.
	mustStatus(t, pm(manager, "PATCH", "/profile", map[string]any{"display_name": "Owasp Lettings", "languages": []string{"en"}}), 200)
	prof := mustStatus(t, pm(manager, "GET", "/profile", nil), 200)
	var before map[string]any
	prof.data(t, &before)
	refused("profile state", pm(manager, "PATCH", "/profile", map[string]any{"display_name": "Owasp Lettings", "state": "PUBLISHED"}), 400, 422)
	refused("profile owner", pm(manager, "PATCH", "/profile", map[string]any{"display_name": "Owasp Lettings", "owner_id": ids.New()}), 400, 422)
	var after map[string]any
	mustStatus(t, pm(manager, "GET", "/profile", nil), 200).data(t, &after)
	if after["state"] != before["state"] {
		t.Fatalf("profile state changed by mass assignment: %v -> %v", before["state"], after["state"])
	}
	refused("privacy request for another account", pm(manager, "POST", "/privacy-requests", map[string]any{"kind": "ERASURE", "account_id": ids.New()}), 400, 422)
	refused("privacy request state", pm(manager, "POST", "/privacy-requests", map[string]any{"kind": "EXPORT", "state": "FULFILLED"}), 400, 422)
	refused("firm state", pm(manager, "POST", "/firms", map[string]any{"legal_name": "Owasp Estates Ltd", "registration_number": "RC1111111", "country_code": "NG", "state": "ACTIVE"}), 400, 422)
	refused("consent source", pm(manager, "POST", "/consents", map[string]any{"purpose": "MARKETING_COMMUNICATIONS", "granted": true, "source": "PROFILE_PUBLISH"}), 400, 422)

	// Another manager's records stay invisible.
	var list struct {
		Items []map[string]any `json:"items"`
	}
	mustStatus(t, pm(other, "POST", "/privacy-requests", map[string]any{"kind": "EXPORT"}), 201)
	mustStatus(t, pm(manager, "GET", "/privacy-requests", nil), 200).data(t, &list)
	if len(list.Items) != 0 {
		t.Fatalf("another manager's privacy requests are listed: %v", list.Items)
	}
}
