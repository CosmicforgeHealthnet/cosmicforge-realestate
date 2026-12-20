package e2e

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func (p *platformEnv) verifyOwnerRestriction(t *testing.T, ownerToken string, account ids.ID, property personalAlias) {
	t.Helper()
	canonical := "/api/v1/property-operations/personal/properties/" + property.property.String()
	unrelated, _ := p.activeOwner(t)
	admin := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	market := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	subject := "/accounts/" + account.String()
	reference := "disposable-owner-review:" + ids.New().String()
	change := func(caller platform.Service, actor serviceauth.Delegation, action string) response {
		t.Helper()
		return p.actor(caller, actor, "POST", subject+"/"+action, map[string]string{
			"reason_code": "SCOPED_ACCOUNT_REVIEW", "resolution_reference": reference,
		})
	}
	type view struct {
		Account ids.ID `json:"account_id"`
		Status  string `json:"status"`
		History []struct {
			Status    string  `json:"to_status"`
			Actor     *ids.ID `json:"actor_id"`
			Reference *string `json:"resolution_reference"`
		} `json:"status_history"`
	}
	read := func(want string) view {
		t.Helper()
		v := dataOf[view](t, mustStatus(t, p.actor(platform.AdminService, admin, "GET", subject, nil), 200))
		if v.Account != account || v.Status != want {
			t.Fatalf("unexpected Owner restriction readback %s", v.Status)
		}
		return v
	}
	read("ACTIVE")
	mustStatus(t, change(platform.MarketplaceService, market, "suspend"), 403)
	mustStatus(t, p.asUser(property.access, "GET", canonical, nil, ""), 200)
	mustStatus(t, change(platform.AdminService, admin, "suspend"), 200)
	read("SUSPENDED")
	denied := func(bearer, path string) {
		t.Helper()
		r := p.asUser(bearer, "GET", path, nil, "")
		if r.status != 401 && r.status != 403 {
			t.Fatalf("revoked source session retained access (HTTP %d)", r.status)
		}
	}
	denied(ownerToken, "/api/v1/owner/me")
	denied(property.access, canonical)
	mustStatus(t, p.asUser(unrelated, "GET", "/api/v1/owner/me", nil, ""), 200)
	mustStatus(t, change(platform.AdminService, admin, "reinstate"), 200)
	v := read("ACTIVE")
	var suspended, reinstated bool
	for _, h := range v.History {
		if h.Actor != nil && *h.Actor == admin.ActorID && h.Reference != nil && *h.Reference == reference {
			suspended = suspended || h.Status == "SUSPENDED"
			reinstated = reinstated || h.Status == "ACTIVE"
		}
	}
	if !suspended || !reinstated {
		t.Fatal("account lifecycle history did not retain the exact approved reference")
	}
	denied(ownerToken, "/api/v1/owner/me")
	denied(property.access, canonical)
	mustStatus(t, p.asUser(unrelated, "GET", "/api/v1/owner/me", nil, ""), 200)
}
