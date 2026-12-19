package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestMarketplaceServicePricePreview(t *testing.T) {
	id := ids.New()
	path := "/services/" + id.String() + "/price-preview"
	var source atomic.Value
	source.Store(domainkit.PublicService{ID: id, Version: 2, Unit: "m3", ServiceTerms: domainkit.ServiceTerms{Currency: "NGN", Areas: []string{"NG-LA"}, Rate: 1001, Model: "PER_UNIT", Mode: "QUOTE"}})
	var tamper atomic.Bool
	supplier := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" || r.Method != "GET" || r.URL.Path != "/internal/v1/vendor-artisan"+path {
			t.Error("wrong source", r.Method, r.URL.Path)
		}
		measure, e := domainkit.PreviewMeasure(r.URL.Query())
		if e != nil {
			t.Error(e)
		}
		v, e := measure.EstimateFor(source.Load().(domainkit.PublicService))
		if e != nil {
			t.Error(e)
		}
		if tamper.Load() {
			v.Estimate++
			v.Binding = true
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": v})
	}))
	defer supplier.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: supplier.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
		if e != nil {
			t.Fatal(e)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})
	buyer := k.Account("estimator@example.test")
	get := func(extra string, want int) map[string]any {
		t.Helper()
		r := k.Actor(buyer, "GET", path+"?service_version=2&region=NG-LA"+extra, "", nil)
		if r.Status != want {
			t.Fatal(want, string(r.Raw))
		}
		if want != 200 {
			return nil
		}
		return r.Data()
	}
	measured := "&unit=m3&quantity=2.025"
	got := get(measured, 200)
	if got["estimate_minor"] != 2028.0 || got["quote_required"] != true || got["binding"] != false || got["rounded_up"] != true || got["unit"] != "m3" {
		t.Fatal(got)
	}
	tamper.Store(true)
	get(measured, 503)
	tamper.Store(false)
	for _, extra := range []string{"&quantity=0", "&quantity=1.0001", "&quantity=-1", "&quantity=2e3", "&quantity=1&quantity=2", "&region=NG-AB", "&rate_minor=1"} {
		get(extra, 400)
	}
	offer := source.Load().(domainkit.PublicService)
	offer.Unit = ""
	for _, c := range []struct {
		mode, model, unit, quantity, basis string
		total                              float64
		quote                              bool
	}{
		{"BOOKING", "FIXED", "", "1", "BOOKING_ESTIMATE", 1001, false},
		{"QUOTE", "HOURLY", "HOUR", "1.5", "LABOUR_ESTIMATE", 1502, true},
		{"QUOTE", "DAILY", "DAY", "2", "LABOUR_ESTIMATE", 2002, true},
		{"QUOTE", "PER_AREA", "m2", "3.25", "MEASURED_ESTIMATE", 3254, true},
		{"QUOTE", "PACKAGE", "PACKAGE", "3", "PACKAGE_ESTIMATE", 3003, true},
		{"RECURRING", "RECURRING", "VISIT", "4", "RECURRING_ESTIMATE", 4004, false},
		{"EMERGENCY", "CALLOUT", "", "1", "CALLOUT_FEE_ONLY", 1001, true},
		{"ASSESSMENT", "ASSESSMENT", "", "1", "ASSESSMENT_FEE_ONLY", 1001, true},
	} {
		offer.Mode, offer.Model, offer.Unit = c.mode, c.model, c.unit
		source.Store(offer)
		extra := "&quantity=" + c.quantity
		if c.unit != "" {
			extra += "&unit=" + url.QueryEscape(c.unit)
		}
		result := get(extra, 200)
		if result["estimate_minor"] != c.total || result["basis"] != c.basis || result["quote_required"] != c.quote || result["binding"] != false {
			t.Fatal(c, result)
		}
	}
	offer.Assessment, offer.Mode, offer.Model = true, "QUOTE", "FIXED"
	source.Store(offer)
	if v := get("", 200); v["estimate_minor"] != nil || v["basis"] != "ASSESSMENT_REQUIRED" || v["quote_required"] != true {
		t.Fatal(v)
	}
	offer.Assessment, offer.Model, offer.Rate, offer.Unit = false, "PER_UNIT", 9000000000000000, "m3"
	for _, m := range []domainkit.ServiceMeasure{{Version: 2, Milli: 2000, Unit: "m3"}, {Version: 2, Milli: 1000, Unit: "m2"}, {Version: 2, Milli: 1000}} {
		if _, e := m.EstimateFor(offer); e == nil {
			t.Fatal("unsafe amount or unit", m)
		}
	}
}
