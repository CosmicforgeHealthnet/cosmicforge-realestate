package e2e

import (
	"bytes"
	"database/sql"
	"net/http"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// The original suite uses its unchanged standalone property. The consolidated
// case assigns the hotel and a separate property to an explicit portfolio
// before title verification so no property authority is rewritten later.
type graphHotel struct {
	branch, portfolio, sibling ids.ID
}

func (g *graphHotel) prepare(b *bizEnv, branch ids.ID) {
	b.t.Helper()
	g.branch = branch
	g.portfolio = dataOf[bizNode](b.t, b.must(b.owner, "POST", "/portfolios", map[string]any{
		"branch_id": branch, "code": "GRAPH-HOTELS", "name": "Hotel portfolio", "attributes": map[string]any{},
	}, 201)).ID
	g.sibling = dataOf[bizNode](b.t, b.must(b.owner, "POST", "/properties", map[string]any{
		"branch_id": branch, "portfolio_ids": []ids.ID{g.portfolio}, "code": "GRAPH-SIBLING", "name": "Neighbouring hotel", "capacity_code": "HOSPITALITY", "attributes": map[string]any{"classification": "HOTEL"},
	}, 201)).ID
}

// The representative cannot change their own grants via the public API.
// Inject only a denial against that exact disposable membership. Every grant,
// session, verification, property and inventory record comes from the APIs.
func denyGraphScope(t *testing.T, b *bizEnv, capability, kind string, scope ids.ID, check func()) {
	t.Helper()
	if !consolidatePropertyOperations() {
		t.Fatal("requires the disposable consolidated fixture")
	}
	db, err := sql.Open("pgx", b.p.businessDB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	denial := ids.New()
	result, err := db.ExecContext(t.Context(), `INSERT INTO po_business.staff_scope_grants
 (id,organisation_id,membership_id,capability,scope_kind,scope_id,inherit,deny,effective_at,expires_at)
 SELECT $1,m.organisation_id,m.id,$4,$5,$6,true,true,now(),now()+interval '5 minutes'
 FROM po_business.staff_memberships m JOIN po_business.organisations o ON m.organisation_id=o.id
 WHERE m.organisation_id=$2 AND m.account_id=$3 AND o.representative_account_id=m.account_id
 AND m.status='ACTIVE' AND current_database()='property_operations_db'`, denial, b.owner.org, b.owner.account, capability, kind, scope)
	if err != nil {
		t.Fatal(err)
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		t.Fatalf("expected one scoped denial, got %d: %v", n, e)
	}
	defer func() {
		result, err := db.ExecContext(t.Context(), `UPDATE po_business.staff_scope_grants SET revoked_at=now()
   WHERE id=$1 AND organisation_id=$2 AND scope_id=$3 AND deny AND revoked_at IS NULL`, denial, b.owner.org, scope)
		if err != nil {
			t.Error(err)
			return
		}
		if n, e := result.RowsAffected(); e != nil || n != 1 {
			t.Errorf("scoped denial cleanup %d: %v", n, e)
		}
	}()
	check()
}

func (g graphHotel) check(t *testing.T, b *bizEnv) {
	t.Helper()
	p := b.p
	priorBiz, priorPlatform := b.t, p.t
	b.t, p.t = t, t
	defer func() { b.t, p.t = priorBiz, priorPlatform }()
	const prefix = "/api/v1/property-operations"
	type token struct {
		Access string `json:"access_token"`
	}
	post := func(access, path string, body any) response {
		t.Helper()
		return mustStatus(t, p.as(access, http.MethodPost, prefix+path, body), 200)
	}
	b.stepUp(b.owner)
	identity := dataOf[token](t, post("", "/auth/exchange", map[string]any{
		"origin": "BUSINESS", "access_token": b.owner.access, "create_account": true,
	}))
	workspace := dataOf[struct {
		ID         ids.ID
		Kind, Role string
	}](t, post(identity.Access, "/workspaces/import-origin", map[string]string{"origin": "BUSINESS"}))
	if workspace.ID.ValidateV7() != nil || workspace.ID == b.owner.org || workspace.Kind != "BUSINESS" || workspace.Role != "REPRESENTATIVE" {
		t.Fatal("incorrect representative workspace")
	}
	ws := "/workspaces/" + workspace.ID.String()
	scoped := dataOf[token](t, post(identity.Access, ws+"/switch", nil))
	property := dataOf[bizNode](t, post(scoped.Access, ws+"/properties/import-origin", map[string]any{"origin": "BUSINESS", "source_property_id": b.property}))
	if property.ID.ValidateV7() != nil || property.ID == b.property || property.State != "VERIFIED" {
		t.Fatal("incorrect canonical property")
	}
	legacyPath := "/api/v1/business/properties/" + b.property.String()
	propertyPath := prefix + "/business/properties/" + property.ID.String()
	legacy := dataOf[bizNode](t, mustStatus(t, p.as(b.owner.access, "GET", legacyPath, nil), 200))
	compatibility := dataOf[bizNode](t, mustStatus(t, p.as(b.owner.access, "GET", "/api/v1/business-operations/properties/"+b.property.String(), nil), 200))
	translated := mustStatus(t, p.as(scoped.Access, "GET", propertyPath, nil), 200)
	if legacy.ID != b.property || compatibility != legacy || dataOf[bizNode](t, translated) != legacy ||
		translated.header.Get("X-Canonical-Property-ID") != property.ID.String() {
		t.Fatal("the legacy and canonical Business property reads diverged")
	}
	p.platformEnv.checkPropertyGatewayBoundary(t, legacyPath, propertyPath, b.owner.access, identity.Access, scoped.Access, b.owner.account, workspace.ID)
	department := dataOf[bizNode](t, b.must(b.owner, "POST", "/departments", map[string]any{"branch_id": g.branch, "name": "Engineering"}, 201)).ID
	category := dataOf[bizNode](t, b.must(b.owner, "POST", "/room-types", map[string]any{
		"parent_id": b.property, "code": "KING", "name": "King", "attributes": map[string]any{"beds": 1, "capacity": 2},
	}, 201)).ID
	room := dataOf[bizNode](t, b.must(b.owner, "POST", "/rooms", map[string]any{
		"parent_id": b.property, "room_type_id": category, "code": "KING-102", "name": "King room", "attributes": map[string]any{"capacity": 2},
	}, 201)).ID
	asset := dataOf[bizNode](t, b.must(b.owner, "POST", "/assets", map[string]any{
		"parent_id": room, "code": "AC-KING-102", "name": "Air conditioner", "department_id": department, "attributes": map[string]any{"serial": "GRAPH-AC-1"},
	}, 201)).ID
	type item struct {
		ID     ids.ID
		Kind   string
		Parent ids.ID `json:"parent_id"`
		Type   ids.ID `json:"room_type_id"`
	}
	type page struct {
		Root  ids.ID `json:"root_id"`
		Items []item `json:"items"`
	}
	type summary struct {
		Root   ids.ID         `json:"root_id"`
		Count  int            `json:"visible_count"`
		ByKind map[string]int `json:"counts_by_kind"`
		Active map[string]int `json:"active_counts_by_kind"`
	}
	source := "/inventory-nodes/" + b.property.String()
	target := prefix + "/business/inventory-nodes/" + property.ID.String()
	read := func(suffix string, want int) response {
		t.Helper()
		out := mustStatus(t, p.as(scoped.Access, http.MethodGet, target+suffix, nil), want)
		if want == 200 {
			if headers := out.header.Values("X-Canonical-Property-ID"); len(headers) != 1 || headers[0] != property.ID.String() {
				t.Fatalf("unbound graph response %s", suffix)
			}
			for _, private := range []string{g.sibling.String(), b.owner.account.String(), "GRAPH-AC-1", "verification_id"} {
				if bytes.Contains(out.body, []byte(private)) {
					t.Fatal("scope or attribute disclosure")
				}
			}
		} else if out.header.Get("X-Canonical-Property-ID") != "" || bytes.Contains(out.body, []byte(b.property.String())) {
			t.Fatal("denied graph disclosed source")
		}
		return out
	}
	mustStatus(t, p.as(scoped.Access, "GET", prefix+"/business"+source+"/summary", nil), 404)
	read("/hierarchy?branch_id="+g.branch.String(), 400)
	read("/history", 403)
	check := func(withAsset bool) {
		t.Helper()
		legacy := dataOf[page](t, b.must(b.owner, "GET", source+"/hierarchy", nil, 200))
		current := read("/hierarchy", 200)
		graph := dataOf[page](t, current)
		aggregate := dataOf[summary](t, read("/summary", 200))
		want := map[ids.ID]string{g.portfolio: "PORTFOLIO", b.property: "PROPERTY", b.unit: "UNIT", category: "ROOM_TYPE", room: "ROOM"}
		if withAsset {
			want[asset] = "ASSET"
		} else if bytes.Contains(current.body, []byte(asset.String())) {
			t.Fatal("denied department asset exposed")
		}
		if graph.Root != b.property || legacy.Root != b.property || aggregate.Root != b.property || len(legacy.Items) != len(want)-1 || len(graph.Items) != len(want) || aggregate.Count != len(want) || len(aggregate.ByKind) != len(want) || aggregate.Active["PROPERTY"] != 1 || aggregate.Active["UNIT"] != 1 {
			t.Fatalf("scope mismatch: legacy=%d canonical=%d summary=%+v expected=%d", len(legacy.Items), len(graph.Items), aggregate, len(want))
		}
		for _, n := range legacy.Items {
			if want[n.ID] != n.Kind || n.ID == g.portfolio {
				t.Fatal("legacy graph crossed property boundary")
			}
		}
		for _, n := range graph.Items {
			if want[n.ID] != n.Kind || aggregate.ByKind[n.Kind] != 1 {
				t.Fatal("unrecognized or duplicate graph node")
			}
			if n.ID == room && (n.Type != category || n.Parent != b.property) || n.ID == asset && n.Parent != room {
				t.Fatal("incorrect physical graph links")
			}
			delete(want, n.ID)
		}
		if len(want) != 0 {
			t.Fatal("missing visible nodes")
		}
	}
	check(true)
	denyGraphScope(t, b, "assets:read", "DEPARTMENT", department, func() { check(false) })
	check(true)
	denyGraphScope(t, b, "structure:read", "BRANCH", g.branch, func() {
		b.must(b.owner, "GET", source+"/hierarchy", nil, 403)
		read("/hierarchy", 403)
		read("/summary", 403)
	})
	check(true)
}
