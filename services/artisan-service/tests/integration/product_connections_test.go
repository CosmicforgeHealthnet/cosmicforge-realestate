package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"strings"
	"testing"
)

func TestPublishedProductConnections(t *testing.T) {
	exerciseCommerce(t, func(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, line domainkit.CommerceLine) {
		ctx := t.Context()
		exec := func(sql string, args ...any) {
			t.Helper()
			if _, err := k.RT.Pool.Exec(ctx, sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		related := ids.New()
		exec(`WITH p AS (INSERT INTO vendor_products(id,workspace_id,category_type_id,state,version)
 SELECT $1,workspace_id,category_type_id,'PUBLISHED',1 FROM vendor_products WHERE id=$2 RETURNING id)
 INSERT INTO vendor_product_versions(product_id,version,schema_version,schema_snapshot,payload,created_by)
 SELECT p.id,1,1,'{}',jsonb_set(jsonb_set(v.payload,'{title}','"Cement mixer"'),'{variants,0,id}',to_jsonb($3::uuid)),v.created_by FROM p,vendor_product_versions v WHERE v.product_id=$2 AND v.version=1`, related, line.Product, ids.New())
		exec(`INSERT INTO vendor_publication_reviews(product_id,version,policy_id,category_case_id,digest,admin_case_id,decision)
 SELECT $1,1,policy_id,category_case_id,repeat('c',64),$2,'KEEP' FROM vendor_publication_reviews WHERE product_id=$3`, related, ids.New(), line.Product)
		path := "/vendor/products/" + line.Product.String() + "/links"
		read := func() domaintest.Response {
			return k.Service(platform.MarketplaceService, ids.Nil, "GET", "/vendor-artisan/products/"+line.Product.String()+"/related", "", nil)
		}
		link := map[string]any{"kind": "ACCESSORY", "id": related, "version": 1}
		in := map[string]any{"product_version": 1, "revision": 0, "links": []any{link}}
		check := func(r domaintest.Response, expected int) {
			t.Helper()
			if r.Status != expected {
				t.Fatalf("expected %d, received %d %s", expected, r.Status, r.Raw)
			}
		}
		save := func(actor ids.ID) domaintest.Response { return k.Actor(actor, "PUT", path, ids.New().String(), in) }
		check(save(other), 409)
		link["kind"] = "INSTALLATION"
		check(save(owner), 409)
		link["kind"] = "ACCESSORY"
		link["id"] = line.Product
		check(save(owner), 400)
		link["id"] = related
		check(save(owner), 200)
		check(save(owner), 409)
		details := read()
		check(details, 200)
		if len(details.Items()) != 1 || details.Items()[0].(map[string]any)["title"] != "Cement mixer" || strings.Contains(string(details.Raw), owner.String()) {
			t.Fatal(string(details.Raw))
		}
		exec("UPDATE vendor_products SET state='PAUSED' WHERE id=$1", related)
		hidden := read()
		check(hidden, 200)
		if len(hidden.Items()) != 0 || strings.Contains(string(hidden.Raw), related.String()) {
			t.Fatal("paused target leaked")
		}
		private := k.Actor(owner, "GET", path, "", nil)
		check(private, 200)
		if len(private.Data()["links"].([]any)) != 1 {
			t.Fatal("private link lost")
		}
		check(k.Actor(other, "GET", path, "", nil), 404)
		in["links"], in["revision"] = []any{}, 1
		check(save(owner), 200)
		exec("UPDATE vendor_products SET state='PAUSED' WHERE id=$1", line.Product)
		check(read(), 404)
	})
}
