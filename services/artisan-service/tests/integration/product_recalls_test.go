package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestRecallReview(t *testing.T) {
	exerciseCommerce(t, func(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, line domainkit.CommerceLine) {
		type body = map[string]any
		var request, mode atomic.Value
		maker, checker := ids.New(), ids.New()
		authority := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "" {
				t.Error("unsigned review")
			}
			var d body
			switch r.URL.Path {
			case "/internal/v1/cases":
				if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
					t.Error(err)
					return
				}
				if d["kind"] != "MODERATION" || !strings.HasPrefix(r.Header.Get("Idempotency-Key"), "vendor-recall:") || d["source_reference"] != r.Header.Get("Idempotency-Key") {
					t.Error("wrong scope", d)
				}
				request.Store(d)
			case "/internal/v1/cases/by-source":
				d = request.Load().(body)
				if d["source_reference"] != r.URL.Query().Get("reference") || r.URL.Query().Get("kind") != "MODERATION" {
					t.Error("wrong decision scope")
				}
				d["id"], d["source_service"], d["state"], d["outcome"] = ids.New(), "artisan-service", "DECIDED", "KEEP"
				d["proposed_by"], d["decided_by"] = maker, checker
				switch mode.Load() {
				case "self":
					d["decided_by"] = maker
				case "foreign":
					d["attributes"].(body)["recall"].(body)["product_id"] = ids.New()
				case "remove":
					d["outcome"] = "REMOVE"
				}
			default:
				t.Error("unexpected review path", r.URL.Path)
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(body{"data": d})
		}))
		defer authority.Close()
		t.Setenv("ADMIN_SERVICE_URL", authority.URL)
		k.RT.Cfg.Loader = config.New()
		worker := usecases.New(k.RT)
		ctx := t.Context()
		expect := func(r domaintest.Response, want int) {
			t.Helper()
			if r.Status != want {
				t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
			}
		}
		path := "/vendor/products/" + line.Product.String() + "/recall"
		report := func(actor ids.ID, want int) {
			t.Helper()
			expect(k.Actor(actor, "POST", path, ids.New().String(), body{"version": line.Revision, "reason": "Seal separated in transit"}), want)
		}
		read := func(want int) {
			t.Helper()
			expect(k.Service(platform.MarketplaceService, ids.Nil, "GET", "/vendor-artisan/products/"+line.Product.String(), "", nil), want)
		}
		receive := func(want int) {
			t.Helper()
			expect(k.Actor(owner, "POST", "/vendor/inventory/receive", ids.New().String(), body{"warehouse_id": warehouse, "sku_id": line.Variant, "batch": "recall-review", "qty": "1", "unit": line.Unit, "owner_ref": "VENDOR"}), want)
		}
		review := func(result string, invalid bool) {
			t.Helper()
			mode.Store(result)
			if _, e := k.RT.Pool.Exec(ctx, "UPDATE vendor_recall_cases SET reconcile_at=now() WHERE state='PENDING'"); e != nil {
				t.Fatal(e)
			}
			e := worker.Sweep(ctx)
			if (e != nil) != invalid || invalid && !strings.Contains(e.Error(), "unmatched recall decision") {
				t.Fatal("unexpected review result", result, e)
			}
		}
		read(200)
		receive(201)
		var lot, workspace ids.ID
		if err := k.RT.Pool.QueryRow(ctx, "SELECT id,workspace_id FROM vendor_stock_lots WHERE batch='recall-review' AND sku_id=$1", line.Variant).Scan(&lot, &workspace); err != nil {
			t.Fatal(err)
		}
		checkSale := func(allowed bool) {
			t.Helper()
			res := k.Actor(owner, "GET", "/vendor/inventory?workspace_id="+workspace.String(), "", nil)
			expect(res, 200)
			var reply struct {
				Data struct {
					Items []struct {
						Lot       ids.ID `json:"lot_id"`
						Available string `json:"available"`
					} `json:"items"`
				} `json:"data"`
			}
			if err := json.Unmarshal(res.Raw, &reply); err != nil {
				t.Fatal(err)
			}
			for _, item := range reply.Data.Items {
				if item.Lot != lot {
					continue
				}
				if (strings.Trim(item.Available, "0.") != "") != allowed {
					t.Fatalf("lot availability %q, allowed %t", item.Available, allowed)
				}
				if !allowed {
					expect(k.Actor(owner, "POST", "/vendor/inventory/reserve", ids.New().String(), body{"lot_id": lot, "unit": line.Unit, "qty": "1", "expires_at": time.Now().UTC().Add(time.Minute)}), 422)
				}
				return
			}
			t.Fatal("missing existing stock lot")
		}
		checkSale(true)
		report(other, 404)
		report(owner, 200)
		report(owner, 409)
		checkSale(false)
		for _, invalid := range []string{"self", "foreign"} {
			review(invalid, true)
			read(404)
			receive(422)
		}
		review("keep", false)
		checkSale(true)
		read(200)
		receive(201)
		report(owner, 200)
		review("remove", false)
		review("keep", false)
		read(404)
		receive(422)
		checkSale(false)
		var history bool
		if e := k.RT.Pool.QueryRow(ctx, `SELECT count(*)=2 AND count(DISTINCT admin_case)=2
 AND count(*) FILTER(WHERE state='CLEARED')=1 AND count(*) FILTER(WHERE state='RECALLED')=1
 FROM vendor_recall_cases WHERE product_id=$1`, line.Product).Scan(&history); e != nil || !history {
			t.Fatal(history, e)
		}
	})
}
