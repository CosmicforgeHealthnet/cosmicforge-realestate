package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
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
		var calls atomic.Int32
		var firstKey atomic.Value
		evidence := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var b body
			if r.Header.Get("Authorization") == "" || json.NewDecoder(r.Body).Decode(&b) != nil || !strings.HasSuffix(r.URL.Path, "/case-holds") {
				t.Error("wrong media authority")
				http.NotFound(w, r)
				return
			}
			media := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/internal/v1/media/"), "/case-holds")
			key := r.Header.Get("Idempotency-Key")
			if key != "recall:"+b["case_id"].(string)+":"+media+":"+b["action"].(string) {
				t.Error("unstable recall key")
			}
			b["media_id"] = media
			switch calls.Add(1) {
			case 1:
				firstKey.Store(key)
				b["media_id"] = ids.New().String()
			case 2:
				if firstKey.Load() != key {
					t.Error("changed key on retry")
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(body{"data": b})
		}))
		defer evidence.Close()
		mediaClient, err := httpx.NewClient(httpx.ClientConfig{BaseURL: evidence.URL, Audience: string(platform.MediaDocumentService), Tokens: k.RT.Cfg.Identity.Signer})
		if err != nil {
			t.Fatal(err)
		}
		k.RT.Media = mediaClient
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
			if _, e := k.RT.Pool.Exec(ctx, "UPDATE vendor_recall_evidence SET due_at=now() WHERE released_at IS NULL"); e != nil {
				t.Fatal(e)
			}
			e := worker.Sweep(ctx)
			if result == "self" && (e == nil || !strings.Contains(e.Error(), "mismatched recall hold receipt")) {
				t.Fatal("wrong media receipt accepted", e)
			}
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
		if _, e := k.RT.Pool.Exec(ctx, "UPDATE vendor_recall_evidence SET released_at=NULL WHERE released_at IS NOT NULL"); e == nil || !strings.Contains(e.Error(), "immutable recall receipt") {
			t.Fatal("released receipt must be immutable", e)
		}
		readMetrics := func(caller platform.Service) domaintest.Response {
			return k.Service(caller, ids.Nil, "GET", "/vendor-artisan/worker-observations", "", nil)
		}
		expect(readMetrics(platform.MarketplaceService), 403)
		metrics := readMetrics(platform.AdminService)
		expect(metrics, 200)
		if strings.Contains(string(metrics.Raw), "mismatched recall hold receipt") || strings.Contains(string(metrics.Raw), owner.String()) {
			t.Fatal("worker observation exposed a downstream error or account")
		}
		successful := map[string]bool{}
		for _, raw := range metrics.Items() {
			row := raw.(body)
			name := row["operation"].(string)
			switch name {
			case "syncRecalls", "syncRecallEvidence", "expireStock":
				failures := map[string]float64{"syncRecalls": 2, "syncRecallEvidence": 1, "expireStock": 0}
				if row["attempts"] != 5.0 || row["failures"] != failures[name] || row["consecutive_failures"] != 0.0 || row["last_success_at"] == nil || (row["last_failure_at"] != nil) != (failures[name] > 0) {
					t.Fatal("incorrect worker observation", row)
				}
				successful[name] = true
			}
		}
		if len(successful) != 3 {
			t.Fatal("missing worker observations")
		}
		var preserved, released int
		if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE c.state='RECALLED' AND e.retained_at IS NOT NULL AND e.released_at IS NULL),
            count(*) FILTER(WHERE c.state='CLEARED' AND e.released_at IS NOT NULL)
            FROM vendor_recall_evidence e JOIN vendor_recall_cases c ON c.id=e.recall_id`).Scan(&preserved, &released); err != nil || preserved != 1 || released != 1 || calls.Load() != 4 {
			t.Fatalf("preserved %d released %d calls %d %v", preserved, released, calls.Load(), err)
		}
		rows, err := k.RT.Pool.Query(ctx, "SELECT id,state FROM vendor_recall_cases WHERE product_id=$1", line.Product)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var recall ids.ID
			var state string
			if err = rows.Scan(&recall, &state); err != nil {
				t.Fatal(err)
			}
			lookup := "/vendor-artisan/product-recalls/" + recall.String() + "/notice"
			expect(k.Service(platform.IndividualOwnerService, ids.Nil, "GET", lookup, "", nil), 403)
			response := k.Service(platform.MarketplaceService, ids.Nil, "GET", lookup, "", nil)
			if state != "RECALLED" {
				expect(response, 404)
				continue
			}
			expect(response, 200)
			var event string
			if err = k.RT.Pool.QueryRow(ctx, `SELECT event_id::text FROM outbox_events WHERE aggregate_id=$1 AND payload->>'state'='RECALLED'`, recall).Scan(&event); err != nil {
				t.Fatal(err)
			}
			if response.Data()["event_id"] != event || response.Data()["product_id"] != line.Product.String() || strings.Contains(string(response.Raw), "Seal separated") {
				t.Fatal("unbound buyer notice")
			}
		}
		if err = rows.Err(); err != nil {
			t.Fatal(err)
		}
		if _, e := k.RT.Pool.Exec(ctx, "DELETE FROM vendor_recall_evidence WHERE released_at IS NOT NULL"); e == nil {
			t.Fatal("deleted preservation history")
		}
		if _, e := k.RT.Pool.Exec(ctx, "UPDATE vendor_recall_cases SET decision_event=NULL WHERE state='RECALLED'"); e == nil {
			t.Fatal("rewrote notice authority")
		}
		var history bool
		if e := k.RT.Pool.QueryRow(ctx, `SELECT count(*)=2 AND count(DISTINCT admin_case)=2
 AND count(*) FILTER(WHERE state='CLEARED')=1 AND count(*) FILTER(WHERE state='RECALLED')=1
 FROM vendor_recall_cases WHERE product_id=$1`, line.Product).Scan(&history); e != nil || !history {
			t.Fatal(history, e)
		}
	})
}
