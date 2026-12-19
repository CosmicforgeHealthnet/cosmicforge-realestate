package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestAssignedModerationEvidence(t *testing.T) {
	type body = map[string]any
	var response, mode atomic.Value
	mode.Store("current")
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/internal/v1/cases/by-source" || r.Header.Get("Authorization") == "" {
			t.Error("wrong admin authority")
		}
		d := response.Load().(body)
		if r.URL.Query().Get("reference") != d["source_reference"] || r.URL.Query().Get("kind") != "MODERATION" {
			t.Error("wrong source reference")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body{"data": d})
	}))
	defer admin.Close()
	t.Setenv("ADMIN_SERVICE_URL", admin.URL)
	exerciseCommerce(t, func(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, line domainkit.CommerceLine) {
		ctx := t.Context()
		file, reviewer, review := ids.New(), ids.New(), ids.New()
		var workspace, policy, category ids.ID
		digest := strings.Repeat("c", 64)
		if e := k.RT.Pool.QueryRow(ctx, `SELECT p.workspace_id,r.policy_id,r.category_case_id FROM vendor_products p JOIN vendor_publication_reviews r ON p.id=r.product_id WHERE p.id=$1`, line.Product).Scan(&workspace, &policy, &category); e != nil {
			t.Fatal(e)
		}
		exec := func(sql string, args ...any) {
			t.Helper()
			if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
				t.Fatal(e)
			}
		}
		exec("INSERT INTO vendor_product_uploads(media_id,workspace_id,created_by,purpose) VALUES ($1,$2,$3,'CERTIFICATION')", file, workspace, owner)
		exec(`INSERT INTO vendor_product_versions(product_id,version,schema_version,schema_snapshot,payload,created_by)
 VALUES($1,2,1,'{}',$2,$3)`, line.Product, body{"inspection_certificate_id": file, "attributes": body{"certification_refs": []ids.ID{file}}}, owner)
		exec("UPDATE vendor_products SET version=2,state='UNDER_REVIEW' WHERE id=$1", line.Product)
		exec("INSERT INTO vendor_publication_reviews(product_id,version,policy_id,category_case_id,digest,admin_case_id) VALUES($1,2,$2,$3,$4,$5)", line.Product, policy, category, digest, review)
		details := func(state string) body {
			return body{"id": review, "kind": "MODERATION", "source_service": platform.ArtisanService, "source_reference": "vendor-product:" + line.Product.String() + ":2:" + policy.String(), "state": state, "version": 3, "assignee_id": reviewer, "attributes": body{"scope": body{"product_id": line.Product, "product_version": 2, "policy_id": policy, "category_case_id": category, "digest": digest}}}
		}
		response.Store(details("IN_REVIEW"))
		var downloads atomic.Int32
		media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var d any
			if r.Header.Get("Authorization") == "" {
				t.Error("unsigned media fetch")
			}
			switch r.URL.Path {
			case "/internal/v1/media/" + file.String():
				id, status := owner, "READY"
				if mode.Load() == "foreign" {
					id = other
				}
				if mode.Load() == "scan" {
					status = "SCANNING"
				}
				d = domainkit.MediaRef{ID: file, OwnerDomain: string(platform.DomainArtisan), OwnerType: "USER", OwnerID: id, Class: "DOCUMENT", Classification: "DOMAIN_RESTRICTED", Status: status}
			case "/internal/v1/media/" + file.String() + "/download-url":
				downloads.Add(1)
				var purpose map[string]string
				if json.NewDecoder(r.Body).Decode(&purpose) != nil || !strings.Contains(purpose["purpose"], review.String()) {
					t.Error("missing case correlation")
				}
				d = body{"media_id": file, "method": "GET", "url": "https://storage.example.test/example", "expires_at": time.Now().UTC().Add(time.Minute)}
			default:
				t.Error("unrelated file accessed")
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(body{"data": d})
		}))
		defer media.Close()
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: media.URL, Audience: string(platform.MediaDocumentService), Tokens: k.RT.Cfg.Identity.Signer})
		if e != nil {
			t.Fatal(e)
		}
		k.RT.Media = c
		path := "/vendor-artisan/admin/listings/" + review.String() + "/document"
		read := func(caller platform.Service, actor ids.ID, v int, purpose string, want int) {
			t.Helper()
			r := k.Service(caller, ids.Nil, "POST", path, ids.New().String(), body{"reviewer_id": actor, "version": v, "purpose": purpose, "index": 0})
			if r.Status != want {
				t.Fatalf("expected %d, got %d %s", want, r.Status, r.Raw)
			}
		}
		read(platform.MarketplaceService, reviewer, 3, "INSPECTION", 403)
		read(platform.AdminService, other, 3, "INSPECTION", 404)
		read(platform.AdminService, reviewer, 2, "INSPECTION", 404)
		read(platform.AdminService, reviewer, 3, "SAFETY", 404)
		for _, m := range []string{"foreign", "scan"} {
			mode.Store(m)
			read(platform.AdminService, reviewer, 3, "INSPECTION", 404)
		}
		mode.Store("current")
		read(platform.AdminService, reviewer, 3, "INSPECTION", 200)
		response.Store(details("DECIDED"))
		read(platform.AdminService, reviewer, 3, "INSPECTION", 404)
		var n int
		e = k.RT.Pool.QueryRow(ctx, "SELECT count(*) FROM vendor_moderation_downloads WHERE admin_case_id=$1 AND case_version=3 AND reviewer_id=$2 AND media_id=$3 AND revision=2 AND expires_at>now()", review, reviewer, file).Scan(&n)
		if e != nil || n != 1 || downloads.Load() != 1 {
			t.Fatal("incorrect evidence history", n, e, downloads.Load())
		}
	}, http.NotFoundHandler())
}
