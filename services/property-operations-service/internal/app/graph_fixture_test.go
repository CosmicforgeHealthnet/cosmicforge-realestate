//go:build property_operations_fixture

package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestCanonicalBusinessPropertyGraphFixture(t *testing.T) {
	pool, signer, router := propertyReadRouter(t, authority.Business)
	ctx := t.Context()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	seed := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	person, session, org, member, role := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	branch, other, department := ids.New(), ids.New(), ids.New()
	seed("SET LOCAL search_path=po_business")
	seed("INSERT INTO business_accounts(id,email,display_name) VALUES($1,$2,'Graph reader')", person, person.String()+"@example.test")
	seed("INSERT INTO organisations(id,representative_account_id,name,state) VALUES($1,$2,'Company','ACTIVE')", org, person)
	seed("INSERT INTO role_templates(id,organisation_id,role_key,name,version) VALUES($1,$2,$3,'Graph role',1)", role, org, ids.New())
	seed(`INSERT INTO role_permissions(role_id,permission) VALUES($1,'structure:read'),($1,'property:read'),($1,'portfolio:read'),($1,'assets:read')`, role)
	seed(`INSERT INTO staff_memberships(id,organisation_id,account_id,role_id,kind,status,effective_at,scope_id)
 VALUES($1,$2,$3,$4,'OWNER','ACTIVE',now(),$2)`, member, org, person, role)
	seed(`INSERT INTO business_sessions(id,account_id,organisation_id,created_at,expires_at,last_refreshed_at,mfa_at)
 VALUES($1,$2,$3,now(),now()+interval '1 hour',now(),now())`, session, person, org)
	seed(`INSERT INTO verification_links(id,organisation_id,case_id,purpose,provider_status,expires_at)
 VALUES($1,$2,$3,'KYB','VERIFIED',now()+interval '1 hour')`, ids.New(), org, ids.New())
	seed(`INSERT INTO branches(id,organisation_id,name,timezone,currency) VALUES($1,$3,'Hotel','UTC','EUR'),($2,$3,'Elsewhere','UTC','EUR')`, branch, other, org)
	seed("INSERT INTO departments(id,organisation_id,branch_id,name) VALUES($1,$2,$3,'Restricted')", department, org, branch)
	node := func(kind string, location ids.ID, dept, roomType any) ids.ID {
		t.Helper()
		id := ids.New()
		seed(`INSERT INTO inventory_nodes(id,organisation_id,branch_id,department_id,kind,code,name,state,timezone,currency,created_by,updated_by,room_type_id)
   VALUES($1,$2,$3,$4,$5,$6,$5,'ACTIVE','UTC','EUR',$7,$7,$8)`, id, org, location, dept, kind, id.String(), person, roomType)
		return id
	}
	edge := func(parent, child ids.ID, rel string) {
		t.Helper()
		seed(`INSERT INTO inventory_edges(id,organisation_id,parent_id,child_id,relation,created_by) VALUES($1,$2,$3,$4,$5,$6)`, ids.New(), org, parent, child, rel, person)
	}
	portfolio := node("PORTFOLIO", branch, nil, nil)
	externalPortfolio := node("PORTFOLIO", other, nil, nil)
	property := node("PROPERTY", branch, nil, nil)
	sibling := node("PROPERTY", branch, nil, nil)
	edge(portfolio, property, "MEMBERSHIP")
	edge(externalPortfolio, property, "MEMBERSHIP")
	edge(portfolio, sibling, "MEMBERSHIP")
	floor := node("FLOOR", branch, nil, nil)
	edge(property, floor, "CONTAINS")
	category := node("ROOM_TYPE", branch, nil, nil)
	edge(property, category, "CONTAINS")
	room := node("ROOM", branch, nil, category)
	edge(floor, room, "CONTAINS")
	asset := node("ASSET", branch, nil, nil)
	edge(room, asset, "CONTAINS")
	restricted := node("FACILITY", branch, department, nil)
	edge(property, restricted, "CONTAINS")
	seed(`INSERT INTO inventory_verification_links(id,organisation_id,node_id,case_id,provider_status,node_version,provider_updated_at,expires_at)
 VALUES($1,$2,$3,$4,'VERIFIED',1,now(),now()+interval '1 hour')`, ids.New(), org, property, ids.New())
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	store := authority.New(pool)
	issued, err := store.Exchange(ctx, authority.OriginProof{Origin: authority.Business, AccountID: person, SessionID: session, WorkspaceID: org, TokenID: ids.New(), ExpiresAt: time.Now().Add(time.Minute)}, time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	current := authority.Session{AccountID: issued.Session.Subject, SessionID: issued.Session.ID}
	candidate, err := store.WorkspaceCandidate(ctx, current, authority.Business)
	if err != nil {
		t.Fatal(err)
	}
	expiry := time.Now().Add(time.Hour)
	workspace, err := store.ImportWorkspace(ctx, current, candidate, &expiry)
	if err != nil {
		t.Fatal(err)
	}
	title, err := store.PropertyCandidate(ctx, current, workspace.ID, property, authority.Business)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := store.ImportProperty(ctx, current, workspace.ID, title, &expiry)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		tag, e := pool.Exec(ctx, query, args...)
		if e != nil || tag.RowsAffected() != 1 {
			t.Fatalf("fixture mutation: %v %v", tag, e)
		}
	}
	grant := func(capability, kind string, id ids.ID, deny bool) ids.ID {
		t.Helper()
		gid := ids.New()
		exec(`INSERT INTO po_business.staff_scope_grants(id,organisation_id,membership_id,capability,scope_kind,scope_id,inherit,deny,effective_at)
  VALUES($1,$2,$3,$4,$5,$6,true,$7,now())`, gid, org, member, capability, kind, id, deny)
		return gid
	}
	actor := serviceauth.Delegation{ActorDomain: platform.DomainPropertyOperations, ActorID: current.AccountID, ActorSessionID: current.SessionID, OrganizationID: workspace.ID}
	read := func(as serviceauth.Delegation, root ids.ID, suffix string, want int) []byte {
		t.Helper()
		token, e := signer.TokenFor(string(platform.PropertyOperationsService), as)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest(http.MethodGet, Prefix+"/business/inventory-nodes/"+root.String()+"/"+suffix, nil)
		req.Header.Set(serviceauth.HeaderServiceAuthorization, "Bearer "+token)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("GET %s %d expected %d: %s", suffix, rr.Code, want, rr.Body)
		}
		header := rr.Header().Get("X-Canonical-Property-ID")
		if want == 200 {
			if header != canonical.ID.String() || rr.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing canonical response binding")
			}
		} else if header != "" || bytes.Contains(rr.Body.Bytes(), []byte(property.String())) {
			t.Fatal("denial disclosed source")
		}
		return rr.Body.Bytes()
	}
	type item struct {
		ID       ids.ID  `json:"id"`
		Kind     string  `json:"kind"`
		Parent   *ids.ID `json:"parent_id"`
		RoomType *ids.ID `json:"room_type_id"`
	}
	hierarchy := func(query string, expected int) map[ids.ID]item {
		t.Helper()
		raw := read(actor, canonical.ID, "hierarchy"+query, 200)
		var body struct {
			Data struct {
				Root   ids.ID         `json:"root_id"`
				Items  []item         `json:"items"`
				Active map[string]int `json:"active_counts_on_page"`
			}
		}
		if json.Unmarshal(raw, &body) != nil || body.Data.Root != property || len(body.Data.Items) != expected {
			t.Fatalf("graph: %s", raw)
		}
		for _, hidden := range []string{restricted.String(), externalPortfolio.String(), sibling.String(), department.String(), person.String(), "attributes", "verification"} {
			if bytes.Contains(raw, []byte(hidden)) {
				t.Fatalf("unauthorized graph field %s", hidden)
			}
		}
		items := map[ids.ID]item{}
		for _, n := range body.Data.Items {
			items[n.ID] = n
		}
		if len(items) != expected {
			t.Fatal("duplicate identities")
		}
		return items
	}
	wrongBranch := grant("structure:read", "BRANCH", other, false)
	grant("property:read", "BRANCH", branch, false)
	grant("portfolio:read", "COMPANY", org, false)
	read(actor, canonical.ID, "hierarchy", 403)
	grant("structure:read", "BRANCH", branch, false)
	grant("structure:read", "DEPARTMENT", department, true)
	exec("UPDATE po_business.staff_scope_grants SET revoked_at=now() WHERE id=$1", wrongBranch)

	// Both portfolio membership and branch grants are resolved at source.
	// No assets until the exact asset capability is granted.
	items := hierarchy("", 5)
	if items[portfolio].Kind != "PORTFOLIO" || items[property].Kind != "PROPERTY" || items[room].Parent == nil || *items[room].Parent != floor || items[room].RoomType == nil || *items[room].RoomType != category {
		t.Fatalf("incomplete connected graph: %v", items)
	}
	if _, ok := items[asset]; ok {
		t.Fatal("structure read leaked equipment")
	}
	read(actor, canonical.ID, "summary?branch_id="+other.String(), 400)
	read(actor, canonical.ID, "hierarchy?limit=1&limit=2", 400)
	read(actor, canonical.ID, "hierarchy?limit=101", 400)
	read(actor, canonical.ID, "history", 403)
	read(actor, property, "summary", 404)
	read(actor, room, "hierarchy", 404)
	otherActor := actor
	otherActor.OrganizationID = ids.New()
	read(otherActor, canonical.ID, "hierarchy", 404)
	assetGrant := grant("assets:read", "PROPERTY", property, false)
	items = hierarchy("", 6)
	if items[asset].Parent == nil || *items[asset].Parent != room {
		t.Fatal("asset relationship missing")
	}
	first, second := hierarchy("?limit=3", 3), hierarchy("?offset=3&limit=3", 3)
	for id := range first {
		if _, ok := second[id]; ok {
			t.Fatal("overlapping pages")
		}
	}
	var summary struct {
		Data struct {
			Root    ids.ID         `json:"root_id"`
			Total   int            `json:"visible_count"`
			ByKind  map[string]int `json:"counts_by_kind"`
			Active  map[string]int `json:"active_counts_by_kind"`
			ByState map[string]int `json:"counts_by_state"`
		}
	}
	raw := read(actor, canonical.ID, "summary", 200)
	if json.Unmarshal(raw, &summary) != nil || summary.Data.Root != property || summary.Data.Total != 6 || summary.Data.ByKind["PORTFOLIO"] != 1 || summary.Data.ByKind["PROPERTY"] != 1 || summary.Data.ByKind["FACILITY"] != 0 || summary.Data.Active["ASSET"] != 1 || summary.Data.ByState["ACTIVE"] != 6 {
		t.Fatalf("wrong visible counts: %s", raw)
	}
	grant("structure:read", "ROOM_TYPE", category, true)
	if hierarchy("", 5)[room].RoomType != nil {
		t.Fatal("room leaked denied classification")
	}
	exec("UPDATE po_business.staff_scope_grants SET revoked_at=now() WHERE id=$1", assetGrant)
	if _, ok := hierarchy("", 4)[asset]; ok {
		t.Fatal("revoked asset visible")
	}
	grant("property:read", "PROPERTY", property, true)
	read(actor, canonical.ID, "summary", 403)
	exec("UPDATE property_operations.property_workspace_grants SET state='REVOKED' WHERE property_id=$1", canonical.ID)
	read(actor, canonical.ID, "hierarchy", 404)
}
