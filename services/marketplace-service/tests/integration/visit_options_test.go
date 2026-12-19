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

func TestMarketplaceVisitOptionsAndWorkRecord(t *testing.T) {
	id, group, booking := ids.New(), ids.New(), ids.New()
	until := time.Now().UTC().Add(time.Hour)
	primary := domainkit.JobQuote{ID: ids.New(), Request: id, Digest: strings.Repeat("a", 64), OptionGroup: &group, OptionNumber: 1, JobEstimate: domainkit.JobEstimate{Until: until}}
	second := primary
	second.ID, second.Digest, second.OptionNumber = ids.New(), strings.Repeat("b", 64), 2
	third, fourth := primary, primary
	third.ID, third.OptionNumber, third.Digest = ids.New(), 3, strings.Repeat("c", 64)
	fourth.ID, fourth.OptionNumber, fourth.Digest = ids.New(), 4, strings.Repeat("d", 64)
	var mismatch atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned request")
		}
		w.Header().Set("Content-Type", "application/json")
		var data any
		switch r.URL.Path {
		case "/internal/v1/vendor-artisan/job-requests/" + id.String() + "/accept":
			mode := mismatch.Load()
			selected := second.Digest
			if mode == 8 || mode == 9 {
				selected = fourth.Digest
			}
			var decision domainkit.BuyerJobDecision
			if e := json.NewDecoder(r.Body).Decode(&decision); e != nil || decision.Buyer.IsZero() || decision.Digest != selected || decision.Version != 3 || r.Header.Get("Idempotency-Key") == "" {
				t.Error("wrong option request", e)
			}
			out := domainkit.JobRequest{ID: id, State: "ACCEPTED", Booking: &booking, AcceptedQuoteDigest: second.Digest, Version: 4, Quotes: []domainkit.JobQuote{primary, second}}
			switch mismatch.Load() {
			case 1:
				out.AcceptedQuoteDigest = primary.Digest
			case 2:
				other := ids.New()
				out.Quotes[1].OptionGroup = &other
			case 3:
				out.Quotes[1].Request = ids.New()
			case 8, 9:
				out.AcceptedQuoteDigest = fourth.Digest
				out.Quotes = append(out.Quotes, third, fourth)
				out.Quotes[1].Addons = []string{"Polish rail"}
				out.Quotes[2].Addons = []string{"Apply sealant"}
				out.Quotes[3].Addons = []string{"Polish rail", "Apply sealant"}
				if mode == 9 {
					out.Quotes[3].Addons[1] = "Different scope"
				}
			}
			data = out
		case "/internal/v1/vendor-artisan/bookings/" + booking.String() + "/visit/raise-cap":
			var in domainkit.BuyerVisit
			if e := json.NewDecoder(r.Body).Decode(&in); e != nil || in.Buyer.IsZero() || in.Digest != second.Digest || in.Version != 5 || in.PreviousCap != 75000 || !in.AuthorizeCap || in.Cap != 80000 {
				t.Error("wrong emergency consent", e)
			}
			out := domainkit.VisitReceipt{ID: booking, Version: 6, State: "PAUSED", Cap: in.Cap}
			if mismatch.Load() != 0 {
				out.Cap++
			}
			data = out
		case "/internal/v1/vendor-artisan/bookings":
			if mode := mismatch.Load(); mode >= 4 {
				now := time.Now().UTC()
				slot := domainkit.ServiceSlot{ID: ids.New(), Start: now.Add(time.Hour), End: now.Add(2 * time.Hour)}
				delay := &domainkit.VisitDelay{Version: 5, Revision: 1, Reported: now, Reason: "TRAFFIC", ETA: slot.Start.Add(10 * time.Minute)}
				switch mode {
				case 5:
					delay.Version--
				case 6:
					delay.ETA = slot.End
				case 7:
					delay.Reason = "Street address"
				}
				data = map[string]any{"items": []domainkit.Appointment{{Booking: domainkit.Booking{ID: booking, Version: 5, State: "CONFIRMED", Terms: domainkit.BookingTerms{Slot: slot}}, Visit: domainkit.Visit{State: "SCHEDULED", Delay: delay}}}}
				break
			}
			work := &domainkit.VisitWork{Steps: []domainkit.WorkStep{{Name: "Inspect pipe", Status: "DONE"}}, TestResult: "No leaks", Cleanup: "Tools removed"}
			cert := &domainkit.WorkCertificate{ID: ids.New(), Booking: booking, Kind: "ARTISAN_WORK_RECORD", ReportDigest: strings.Repeat("c", 64), BookingDigest: second.Digest, Version: 11, Authority: "marketplace", Issued: time.Now()}
			data = map[string]any{"items": []domainkit.Appointment{{Booking: domainkit.Booking{ID: booking, Version: 11, Digest: second.Digest}, Visit: domainkit.Visit{State: "COMPLETED", ReportDigest: cert.ReportDigest, Certificate: cert, History: []domainkit.VisitEntry{{Version: 10, Work: work}}}}}}
		default:
			t.Error("unexpected route", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer upstream.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: upstream.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer})
		if e != nil {
			t.Fatal(e)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})
	buyer := k.Account("choices@market.test")
	post := func(status int) {
		t.Helper()
		res := k.Actor(buyer, "POST", "/service-requests/"+id.String()+"/accept", ids.New().String(), domainkit.JobDecision{Digest: second.Digest, Version: 3})
		if res.Status != status {
			t.Fatalf("option %d expected %d: %s", res.Status, status, res.Raw)
		}
	}
	post(200)
	for i := int32(1); i <= 3; i++ {
		mismatch.Store(i)
		post(409)
	}
	for mode, want := range map[int32]int{8: 200, 9: 409} {
		mismatch.Store(mode)
		res := k.Actor(buyer, "POST", "/service-requests/"+id.String()+"/accept", ids.New().String(), domainkit.JobDecision{Digest: fourth.Digest, Version: 3})
		if res.Status != want {
			t.Fatalf("combined selection %d expected %d: %s", mode, want, res.Raw)
		}
	}
	raise := func(want int) {
		t.Helper()
		r := k.Actor(buyer, "POST", "/service-bookings/"+booking.String()+"/visit/raise-cap", ids.New().String(), domainkit.VisitInput{Version: 5, Digest: second.Digest, Detail: "Additional joint", Cap: 80000, PreviousCap: 75000, AuthorizeCap: true})
		if r.Status != want {
			t.Fatalf("cap %d expected %d: %s", r.Status, want, r.Raw)
		}
	}
	raise(409)
	mismatch.Store(0)
	raise(200)
	r := k.Actor(buyer, "GET", "/service-bookings", "", nil)
	if r.Status != 200 || !strings.Contains(string(r.Raw), `"kind":"ARTISAN_WORK_RECORD"`) || !strings.Contains(string(r.Raw), `"test_result":"No leaks"`) {
		t.Fatalf("missing typed work readback %s", r.Raw)
	}

	for mode := int32(4); mode <= 7; mode++ {
		mismatch.Store(mode)
		r = k.Actor(buyer, "GET", "/service-bookings", "", nil)
		if mode == 4 && (r.Status != 200 || !strings.Contains(string(r.Raw), `"reason":"TRAFFIC"`)) || mode > 4 && r.Status != 409 {
			t.Fatalf("arrival estimate %d: %s", mode, r.Raw)
		}
	}
}
