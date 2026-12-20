package e2e

import (
	"net/http"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func (p *platformEnv) verifyListingModeration(t *testing.T, ownerToken string, property, listing ids.ID) {
	t.Helper()
	previous := p.t
	p.t = t
	defer func() { p.t = previous }()
	admin := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	market := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	path := func(id ids.ID) string { return "/listings/" + id.String() }
	moderate := func(caller platform.Service, actor serviceauth.Delegation, id ids.ID, action string) response {
		return p.actor(caller, actor, http.MethodPost, path(id)+"/moderation", map[string]string{
			"action": action, "reason_code": "TEST_LISTING_REVIEW",
		})
	}
	read := func(wantStatus, wantSource string) {
		t.Helper()
		var view struct {
			ID          ids.ID `json:"listing_id"`
			Property    ids.ID `json:"property_id"`
			Status      string
			PauseSource string `json:"pause_source"`
		}
		r := mustStatus(t, p.asService(platform.AdminService, platform.IndividualOwnerService, http.MethodGet,
			"/internal/v1/owner"+path(listing), nil, ""), 200)
		r.data(t, &view)
		if view.ID != listing || view.Property != property || view.Status != wantStatus || view.PauseSource != wantSource {
			t.Fatalf("listing readback status=%s source=%s", view.Status, view.PauseSource)
		}
	}
	publish := func() response {
		return p.asUser(ownerToken, http.MethodPost, "/api/v1/owner"+path(listing)+"/publish", nil, ids.New().String())
	}

	mustStatus(t, moderate(platform.MarketplaceService, market, listing, "PAUSE"), 403)
	mustStatus(t, moderate(platform.AdminService, admin, ids.New(), "PAUSE"), 404)
	read("PUBLISHED", "")
	mustStatus(t, moderate(platform.AdminService, admin, listing, "PAUSE"), 200)
	read("PAUSED", "ADMIN")
	if r := publish(); r.status != 409 || !strings.Contains(string(r.body), "LISTING_ADMIN_PAUSED") {
		t.Fatalf("owner publish during Admin pause returned %d", r.status)
	}
	view := p.checked(p.asUser(ownerToken, http.MethodGet, "/api/v1/owner/properties/"+property.String(), nil, ""), 200)
	if view["status"] != "ACTIVE" {
		t.Fatal("listing moderation changed the property")
	}
	mustStatus(t, moderate(platform.AdminService, admin, listing, "RELEASE"), 200)
	read("PAUSED", "OWNER")
	mustStatus(t, publish(), 200)
	read("PUBLISHED", "")
}
