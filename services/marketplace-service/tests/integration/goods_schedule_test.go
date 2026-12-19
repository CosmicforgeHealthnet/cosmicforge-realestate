package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestGoodsScheduleCheckout(t *testing.T) {
	start := time.Now().UTC().Truncate(time.Microsecond)
	line := domainkit.CommerceLine{Product: ids.New(), Variant: ids.New(), Revision: 1, Quantity: "4", Unit: "BAG"}
	other := line
	other.Product, other.Variant = ids.New(), ids.New()
	requested := domainkit.GoodsScheduleInput{Line: line, Model: "RECURRING", Count: 2, Interval: 7, Start: start}
	schedule, checkout := ids.New(), ids.New()
	terms := strings.Repeat("a", 64)
	var buyer ids.ID
	var approved atomic.Bool
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" || r.Method == "POST" && r.Header.Get("Idempotency-Key") == "" {
			t.Error("unsigned command")
		}
		w.Header().Set("Content-Type", "application/json")
		send := func(data any) { _ = json.NewEncoder(w).Encode(map[string]any{"data": data}) }
		switch {
		case strings.HasSuffix(r.URL.Path, "/goods-schedules"):
			var in domainkit.GoodsScheduleDemand
			if e := json.NewDecoder(r.Body).Decode(&in); e != nil || in.Buyer != buyer || in.GoodsScheduleInput != requested {
				t.Error("wrong demand", e)
				return
			}
			send(domainkit.GoodsSchedule{ID: schedule, GoodsScheduleInput: requested, State: "REQUESTED"})
		case strings.HasSuffix(r.URL.Path, "/"+schedule.String()):
			v := domainkit.GoodsSchedule{ID: schedule, GoodsScheduleInput: requested, State: "OFFERED", Offer: &domainkit.GoodsProposal{Line: other, Limit: 450, Expires: start.Add(time.Hour)}, Terms: terms, Substitution: true}
			if approved.Load() {
				v.State = "ACCEPTED"
			}
			for i := range 2 {
				due := start.Add(time.Duration(i) * 7 * 24 * time.Hour)
				state := "WAITING"
				if v.State == "ACCEPTED" && i == 0 {
					state = "AVAILABLE"
				}
				v.Releases = append(v.Releases, domainkit.GoodsRelease{Sequence: i + 1, Start: due, End: due.Add(24 * time.Hour), State: state})
			}
			send(v)
		case strings.HasSuffix(r.URL.Path, "/goods-schedules/actions"):
			var in domainkit.BuyerScheduleAction
			if e := json.NewDecoder(r.Body).Decode(&in); e != nil || in.Buyer != buyer || in.ID != schedule || in.Terms != terms {
				t.Error("incorrect terms", e)
				return
			}
			v := domainkit.ScheduleRelease{ID: schedule, Terms: terms, Occurrence: in.Occurrence, State: "ACCEPTED"}
			if in.Action == "ACCEPT" {
				approved.Store(true)
			}
			if in.Action == "RELEASE" {
				v.State, v.Checkout, v.Line = "CHECKOUT_CREATED", &checkout, &other
				if in.Occurrence == 2 {
					v.Line = &line
				}
			}
			send(v)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer vendor.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: vendor.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer})
		if e != nil {
			t.Fatal(e)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})
	buyer = k.Account("buyer@schedule.test")
	foreign := k.Account("other@schedule.test")
	post := func(path string, data any, want int) map[string]any {
		t.Helper()
		r := k.Actor(buyer, "POST", path, ids.New().String(), data)
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	post("/goods-schedules", requested, 201)
	path := "/goods-schedules/" + schedule.String()
	if v := k.Actor(foreign, "GET", path, "", nil); v.Status != 409 {
		t.Fatal("unscoped read", string(v.Raw))
	}
	if v := k.Actor(buyer, "GET", path, "", nil); v.Status != 200 || v.Data()["substitution"] != true {
		t.Fatal("hidden substitute", string(v.Raw))
	}
	action := domainkit.GoodsScheduleAction{Action: "ACCEPT", Terms: strings.Repeat("b", 64)}
	post(path+"/actions", action, 409)
	action.Terms = terms
	post(path+"/actions", action, 200)
	action.Action, action.Occurrence = "RELEASE", 2
	post(path+"/actions", action, 409)
	action.Occurrence = 1
	for range 2 {
		if v := post(path+"/actions", action, 200); v["checkout_id"] != checkout.String() {
			t.Fatal(v)
		}
	}
	var exact bool
	if e := k.RT.Pool.QueryRow(t.Context(), `SELECT count(*)=1 AND bool_and(c.state='DRAFT' AND c.account_id=$2 AND c.lines=$3::jsonb AND c.quote IS NULL AND c.hold_ref IS NULL)
 FROM commerce_schedule_checkouts x JOIN commerce_checkouts c ON c.id=x.checkout_id WHERE x.schedule_id=$1`, schedule, buyer, []domainkit.CommerceLine{other}).Scan(&exact); e != nil || !exact {
		t.Fatal("unapproved payment or wrong substitution", e)
	}
}
