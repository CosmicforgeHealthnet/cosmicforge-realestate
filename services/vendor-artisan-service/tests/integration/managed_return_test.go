package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func exerciseManagedSupplyRefund(t *testing.T, k *domaintest.Kit, claim string, order, quote, allocation, variant ids.ID, invoice, delivery string) {
	t.Helper()
	id, err := ids.ParseV7(claim)
	if err != nil {
		t.Fatal(err)
	}
	digest := domainkit.SupplyReturnDigest(id, quote, allocation, order, variant, 202, invoice, delivery)
	var mode atomic.Value
	var posts, admin atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned request")
		}
		var d map[string]any
		if r.Method == "POST" {
			if e := json.NewDecoder(r.Body).Decode(&d); e != nil {
				t.Error(e)
				return
			}
		}
		switch r.URL.Path {
		case "/internal/v1/goods-return-reviews":
			if r.Header.Get("Idempotency-Key") != "review-"+claim || d["amount_minor"] != 202.0 || d["digest"] != digest || d["allocation_id"] != allocation.String() || d["quote_id"] != quote.String() || d["order_id"] != order.String() || d["variant_id"] != variant.String() {
				t.Error("misbound return review")
			}
			posts.Add(1)
			d["state"] = "PENDING_PAYMENT"
		case "/internal/v1/cases":
			attrs := d["attributes"].(map[string]any)
			if r.Header.Get("Idempotency-Key") != "goods-return:"+claim || attrs["digest"] != digest || attrs["inspection"].(map[string]any)["kind"] != "PROPERTY_SUPPLY" {
				t.Error("missing inspection")
			}
			admin.Add(1)
			if mode.Load() == "lost" {
				w.WriteHeader(503)
				return
			}
		case "/internal/v1/goods-return-reviews/" + claim:
			d = map[string]any{"return_id": id, "quote_id": quote, "allocation_id": allocation, "order_id": order, "variant_id": variant, "digest": digest, "amount_minor": 202, "decision": "APPROVED", "state": "REFUNDED", "refunded_minor": 202}
			switch mode.Load() {
			case "foreign":
				d["allocation_id"] = ids.New()
			case "unapproved":
				delete(d, "decision")
			case "partial":
				d["state"] = "PENDING_PAYMENT"
				d["refunded_minor"] = 2
			case "reversed":
				d["state"] = "FAILED"
				d["refunded_minor"] = 0
			}
		default:
			t.Error("unexpected endpoint", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": d})
	}))
	defer remote.Close()
	t.Setenv("PAYMENT_SERVICE_URL", remote.URL)
	t.Setenv("ADMIN_SERVICE_URL", remote.URL)
	k.RT.Cfg.Loader = config.New()
	worker := usecases.New(k.RT)
	sweep := func(result, state string, want, count int, fail bool) {
		t.Helper()
		mode.Store(result)
		if _, e := k.RT.Pool.Exec(t.Context(), "UPDATE managed_supply_returns SET reconcile_at=now() WHERE return_id=$1", claim); e != nil {
			t.Fatal(e)
		}
		if e := worker.Sweep(t.Context()); (e != nil) != fail {
			t.Fatal(result, e)
		}
		var ok bool
		e := k.RT.Pool.QueryRow(t.Context(), `SELECT state=$2 AND refunded_minor=$3 AND (SELECT count(*) FROM managed_supply_return_history WHERE return_id=$1)=$4 FROM managed_supply_returns WHERE return_id=$1`, claim, state, want, count).Scan(&ok)
		if e != nil || !ok {
			t.Fatal("wrong return projection", result, e)
		}
		e = k.RT.Pool.QueryRow(t.Context(), "SELECT EXISTS(SELECT FROM provider_open_commitments WHERE resource_id=$1 AND kind='MANAGED_SUPPLY')", claim).Scan(&ok)
		if e != nil || ok != (state != "REFUNDED") {
			t.Fatal("wrong closure decision", result, e)
		}
	}
	sweep("lost", "PENDING_REVIEW", 0, 0, true)
	sweep("accepted", "PENDING_PAYMENT", 0, 1, false)
	if posts.Load() < 2 || admin.Load() < 2 {
		t.Fatal("receipt retry missing")
	}
	n := posts.Load()
	sweep("partial", "PENDING_PAYMENT", 2, 2, false)
	sweep("foreign", "PENDING_PAYMENT", 2, 2, true)
	sweep("unapproved", "PENDING_PAYMENT", 2, 2, true)
	sweep("paid", "REFUNDED", 202, 3, false)
	sweep("paid", "REFUNDED", 202, 3, false)
	sweep("reversed", "FAILED", 0, 4, false)
	if posts.Load() != n {
		t.Fatal("resubmitted after acknowledgement")
	}
}

// Test the complete Goose down/up chain on a clean disposable database.
// A live return has its own separate rollback retention guard.
func TestSupplyReturnViewRollback(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	ctx := t.Context()
	db, e := migrate.Open(k.RT.Cfg.DatabaseURL.Reveal())
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	definition := func(name string) string {
		t.Helper()
		var result string
		if err := k.RT.Pool.QueryRow(ctx, "SELECT pg_get_viewdef($1::text::regclass)", name).Scan(&result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	original := definition("provider_before_supply_returns")
	live := definition("provider_open_commitments")
	if e = migrate.DownTo(ctx, db, migrations.FS, 175); e != nil {
		t.Fatal(e)
	}
	if definition("provider_open_commitments") != original {
		t.Fatal("prior commitment logic changed during rollback")
	}
	if e = migrate.Up(ctx, db, migrations.FS); e != nil {
		t.Fatal(e)
	}
	if definition("provider_open_commitments") != live {
		t.Fatal("commitment logic changed after reapplication")
	}
}
