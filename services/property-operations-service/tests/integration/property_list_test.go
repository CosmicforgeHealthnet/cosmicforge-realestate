package integration

import (
	"net/http"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestPropertyListRequiresCurrentWorkspaceGrant(t *testing.T) {
	f := newFixture(t)
	d := f.seedWorkspaces()
	actor := serviceauth.Delegation{ActorDomain: platform.DomainPropertyOperations, ActorID: d.person, ActorSessionID: d.session}
	page := func(id ids.ID, query string, want int) map[string]any {
		t.Helper()
		return f.request(http.MethodGet, app.Prefix+"/workspaces/"+id.String()+"/properties"+query, f.gateway, actor, want)
	}
	page(d.personal, "", http.StatusForbidden)
	actor.OrganizationID = d.personal
	page(d.business, "", http.StatusForbidden)
	page(d.personal, "?after=invalid", http.StatusBadRequest)
	view := page(d.personal, "", http.StatusOK)
	items := view["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != d.property.String() || len(items[0].(map[string]any)) != 3 {
		t.Fatalf("unexpected personal inventory %v", view)
	}
	actor.OrganizationID = d.other
	page(d.other, "", http.StatusNotFound)
	actor.OrganizationID = d.business
	f.exec("UPDATE property_operations.property_workspace_grants SET expires_at=now() WHERE workspace_id=$1", d.business)
	if got := page(d.business, "", http.StatusOK)["items"].([]any); len(got) != 0 {
		t.Fatal("expired grant visible")
	}
	f.exec("UPDATE property_operations.property_workspace_grants SET expires_at=NULL,state='REVOKED' WHERE workspace_id=$1", d.business)
	if got := page(d.business, "", http.StatusOK)["items"].([]any); len(got) != 0 {
		t.Fatal("revoked grant visible")
	}

	allowed := map[string]bool{}
	for i := range 53 {
		id := ids.New()
		state := "DRAFT"
		if i == 0 {
			state = "ARCHIVED"
		} else if i == 1 {
			state = "RESTRICTED"
		} else {
			allowed[id.String()] = true
		}
		f.exec("INSERT INTO property_operations.properties(id,state) VALUES($1,$2)", id, state)
		f.exec("INSERT INTO property_operations.property_workspace_grants(property_id,workspace_id,authority_ref,state) VALUES($1,$2,$3,'ACTIVE')", id, d.business, ids.New())
	}
	first := page(d.business, "", http.StatusOK)
	items = first["items"].([]any)
	if len(items) != 50 || first["next_cursor"] != items[49].(map[string]any)["id"] {
		t.Fatal("unbounded page or wrong cursor")
	}
	query := "?after=" + first["next_cursor"].(string)
	next := page(d.business, query, http.StatusOK)
	rest := next["items"].([]any)
	if len(rest) != 1 || next["next_cursor"] != nil {
		t.Fatal("incorrect last page")
	}
	for _, row := range append(items, rest...) {
		item := row.(map[string]any)
		id := item["id"].(string)
		if !allowed[id] || item["state"] != "DRAFT" || item["version"] != 1.0 {
			t.Fatalf("out-of-scope or repeated property %v", item)
		}
		delete(allowed, id)
	}
	if len(allowed) != 0 {
		t.Fatal("omitted property")
	}
	f.exec("UPDATE property_operations.memberships SET state='REVOKED' WHERE workspace_id=$1", d.business)
	page(d.business, query, http.StatusNotFound)
	f.exec("UPDATE property_operations.sessions SET revoked_at=now() WHERE id=$1", d.session)
	page(d.business, "", http.StatusUnauthorized)
}
