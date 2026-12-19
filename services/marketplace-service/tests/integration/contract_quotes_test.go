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
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func TestMarketplaceContractApproval(t *testing.T) {
	id := ids.New()
	start := time.Now().UTC().Add(48 * time.Hour)
	plan := &domainkit.ServiceSchedule{RepeatRule: domainkit.RepeatRule{Count: 2, Frequency: "WEEKLY", Checklist: "Clean stairs", SLA: "Respond in two hours"}, Dates: []time.Time{start, start.AddDate(0, 0, 7)}, Total: 4000}
	terms := domainkit.BookingTerms{Contract: &id, Service: domainkit.PublicService{ServiceTerms: domainkit.ServiceTerms{Currency: "NGN", Rate: 2000}, ID: ids.New(), Version: 1}, Slot: domainkit.ServiceSlot{ID: ids.New(), Schedule: plan, Start: start, End: start.Add(time.Hour), Zone: "Africa/Lagos"}, Property: "HOUSE"}
	raw, err := json.Marshal(terms)
	if err != nil {
		t.Fatal(err)
	}
	proposal := domainkit.ContractProposal{Booking: id, Version: 1, Digest: security.SHA256Hex(raw), Cycle: "WEEKLY"}
	q := domainkit.ContractQuote{Terms: domainkit.ContractTerms{ContractProposal: proposal, Visit: terms, Expires: time.Now().UTC().Add(time.Minute), Renewal: "EXPLICIT_APPROVAL", Termination: "FUTURE_VISITS_ONLY"}}
	q.Digest = q.Terms.Fingerprint()
	path := "/service-contracts/" + id.String() + "/"
	prefix := "/internal/v1/vendor-artisan/contracts/" + id.String() + "/"
	occurrence := "/internal/v1/vendor-artisan/occurrences/" + id.String() + "/"
	var tamper atomic.Bool
	var proof atomic.Int32
	var actor atomic.Value
	var posts atomic.Int32
	supplier := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned supplier call")
		}
		w.Header().Set("Content-Type", "application/json")
		send := func(data any) {
			if e := json.NewEncoder(w).Encode(map[string]any{"data": data}); e != nil {
				t.Error(e)
			}
		}
		if r.Method == "POST" {
			if len(r.Header.Get("Idempotency-Key")) != 64 {
				t.Error("missing replay key")
			}
			posts.Add(1)
		}
		switch r.URL.Path {
		case prefix + "occurrences":
			v := domainkit.RecurringVisit{Start: start, End: start.Add(time.Hour), Invoice: &domainkit.OccurrenceInvoice{ID: ids.New(), Amount: 2000, Currency: "NGN"}, ID: id, Version: 3, State: "CONFIRMED", Visit: "COMPLETED", Funds: "REVIEW", PaymentAmount: 2000, Refunded: 500}
			c := domainkit.ServiceContract{ContractStatus: domainkit.ContractStatus{ID: id, Version: 2, State: "TERMINATED"}, Digest: proposal.Digest, Zone: "Africa/Lagos", Approval: &q, Visits: []domainkit.RecurringVisit{v}}
			c.Statements, _ = c.ExpectedStatements()
			switch proof.Load() {
			case 1:
				c.ID = ids.New()
			case 2:
				c.Visits[0].Refunded = 2001
			case 3:
				c.Visits = append(c.Visits, v)
			case 4:
				c.Visits[0].Funds = "REFUNDED"
			case 5:
				c.Statements[0].InReview = 0
			case 6:
				c.Statements[0].Refunded = 501
			case 7:
				c.Statements[0].Invoices[0] = ids.New()
			case 8:
				c.Statements[0].Period = "2021-W09"
			}
			send(domainkit.ServiceContracts{Items: []domainkit.ServiceContract{c}})
		case prefix + "quote":
			out := q
			if tamper.Load() {
				out.Terms.Cycle = "PER_VISIT"
			}
			send(out)
		case prefix + "accept":
			var in domainkit.BuyerBooking
			if e := json.NewDecoder(r.Body).Decode(&in); e != nil || in.Buyer != actor.Load() || in.ContractQuote != q.Digest || in.Digest != proposal.Digest || in.Version != 1 {
				t.Error("incorrect quote approval", e)
			}
			association := in.Maintenance
			if tamper.Load() {
				other := ids.New()
				association = &other
			}
			send(domainkit.Booking{Maintenance: association, ID: id, Version: 2, State: "CONFIRMED", Terms: terms, Digest: proposal.Digest})
		case occurrence + "reschedule", occurrence + "decline-reschedule", occurrence + "report-missed":
			var in domainkit.BuyerVisit
			if e := json.NewDecoder(r.Body).Decode(&in); e != nil || in.Buyer != actor.Load() || in.Version != 2 {
				t.Error("incorrect acting customer", e)
			}
			out := domainkit.VisitReceipt{ID: id, Version: 3, State: "SCHEDULED"}
			if strings.HasSuffix(r.URL.Path, "report-missed") {
				out.State = "NO_SHOW"
			} else if in.Digest != q.Digest {
				t.Error("wrong proposal")
			}
			if tamper.Load() {
				out.ID = ids.New()
			}
			send(out)
		case prefix + "terminate":
			var in domainkit.ContractDecision
			if e := json.NewDecoder(r.Body).Decode(&in); e != nil || in.Buyer != actor.Load() || in.Digest != proposal.Digest || in.Reason == "" {
				t.Error("wrong termination", e)
			}
			send(domainkit.ContractStatus{ID: id, State: "TERMINATED", Version: 2})
		default:
			t.Error("unexpected route", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer supplier.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: supplier.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
		if e != nil {
			t.Fatal(e)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})
	buyer := k.Account("contract-resident@example.test")
	actor.Store(buyer)
	for x := int32(0); x < 9; x++ {
		proof.Store(x)
		r := k.Actor(buyer, "GET", path+"occurrences", "", nil)
		if x == 0 && (r.Status != 200 || !strings.Contains(string(r.Raw), `"refunded_minor":500`)) || x > 0 && r.Status != 409 {
			t.Fatalf("invalid contract read %d %d %s", x, r.Status, r.Raw)
		}
	}
	tamper.Store(true)
	if r := k.Actor(buyer, "GET", path+"quote", "", nil); r.Status != 409 {
		t.Fatal("crossed terms", r.Status)
	}
	tamper.Store(false)
	if r := k.Actor(buyer, "GET", path+"quote", "", nil); r.Status != 200 || r.Data()["digest"] != q.Digest {
		t.Fatal("quote missing", string(r.Raw))
	}
	input := domainkit.BookingInput{Version: 1, Digest: proposal.Digest}
	if r := k.Actor(buyer, "POST", path+"accept", ids.New().String(), input); r.Status != 400 || posts.Load() != 0 {
		t.Fatal("unsigned quote accepted", r.Status)
	}
	input.ContractQuote = q.Digest
	if r := k.Actor(buyer, "POST", path+"accept", ids.New().String(), domainkit.BuyerBooking{BookingInput: input, Buyer: ids.New()}); r.Status != 400 || posts.Load() != 0 {
		t.Fatal("forged buyer forwarded", r.Status)
	}
	key := ids.New().String()
	for range 2 {
		if r := k.Actor(buyer, "POST", path+"accept", key, input); r.Status != 200 || r.Data()["state"] != "CONFIRMED" || strings.Contains(string(r.Raw), buyer.String()) {
			t.Fatal(string(r.Raw))
		}
	}
	if posts.Load() != 1 {
		t.Fatal("duplicate approval")
	}
	ref := ids.New()
	input.Maintenance = &ref
	tamper.Store(true)
	if r := k.Actor(buyer, "POST", path+"accept", ids.New().String(), input); r.Status != 409 {
		t.Fatalf("unrelated purchase accepted %s", r.Raw)
	}
	tamper.Store(false)
	if r := k.Actor(buyer, "POST", path+"accept", ids.New().String(), input); r.Status != 200 || r.Data()["maintenance_checkout_id"] != ref.String() {
		t.Fatalf("lost maintenance purchase %s", r.Raw)
	}
	if r := k.Actor(buyer, "POST", path+"terminate", ids.New().String(), domainkit.ContractAction{Version: 1, Digest: proposal.Digest, Reason: "No future visits"}); r.Status != 200 || r.Data()["state"] != "TERMINATED" {
		t.Fatal(string(r.Raw))
	}

	for _, action := range []string{"reschedule", "decline-reschedule", "report-missed"} {
		path := "/occurrences/" + id.String() + "/" + action
		in := domainkit.VisitInput{Version: 2, Detail: "Customer response"}
		if action != "report-missed" {
			in.Digest = q.Digest
		}
		tamper.Store(true)
		if got := k.Actor(buyer, "POST", path, ids.New().String(), in); got.Status != 409 {
			t.Fatalf("crossed occurrence %s %d", action, got.Status)
		}
		tamper.Store(false)
		if got := k.Actor(buyer, "POST", path, ids.New().String(), in); got.Status != 200 {
			t.Fatalf("failed occurrence %s %s", action, got.Raw)
		}
	}
}
