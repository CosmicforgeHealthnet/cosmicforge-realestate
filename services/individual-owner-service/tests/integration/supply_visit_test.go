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
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestOwnerSupplyVisit(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	other := h.register(true)
	h.secure(o)
	h.verifyIdentity(o)
	p := h.createProperty(o, "33 Supply Crescent")
	h.verifyProperty(o, p.ID)
	revision := h.count("SELECT version FROM ownership_records WHERE property_id=$1 AND is_primary", p.ID)
	body := domainkit.SupplyInput{Action: domainkit.ManagedService, Property: p.ID, Terms: domainkit.ManagedTerms{SourceVersion: int64(revision), Listing: ids.New(), Revision: 1, Currency: "NGN", Deadline: h.clock.now().Add(time.Hour), Amount: 9800, Scope: "Repair garden wall", PropertyType: "RESIDENTIAL", Region: "NG-LA"}}
	r := h.post(o, "/supply/orders", body)
	h.expect(r, 201, "")
	var pending domainkit.SupplyOrder
	r.data(t, &pending)
	path := "/supply/orders/" + pending.ID.String()
	h.expect(h.post(o, path+"/authorize", domainkit.SupplyReview{Version: 1, Action: "AUTHORIZE", Digest: pending.Digest}), 200, "")

	booking := ids.New()
	out := domainkit.SupplyStatus{ManagedResult: domainkit.ManagedResult{Command: pending.ID, ID: ids.New(), State: "ACCEPTED", Version: 4}, Booking: &booking, Digest: pending.Digest}
	report := strings.Repeat("b", 64)
	photo := domainkit.SupplyVisitPhoto{Digest: report, Phase: "AFTER"}
	nowStamp := time.Now().UTC()
	feedbackID := ids.New()
	var malformed atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned supplier call")
		}
		w.Header().Set("Content-Type", "application/json")
		var data any
		switch r.Method + " " + r.URL.Path {
		case "POST " + domainkit.SupplyPrefix, "GET " + domainkit.SupplyPrefix + "/" + pending.ID.String() + "/status":
			data = out
		case "GET " + domainkit.SupplyPrefix + "/" + booking.String() + "/visit/feedback", "POST " + domainkit.SupplyPrefix + "/" + booking.String() + "/visit/feedback":
			kind, reason := "COMPLAINT", "WARRANTY"
			if r.Method == "POST" {
				var in domainkit.SupplyFeedbackCommand
				if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Command != pending.ID || in.Request != out.ID || in.Digest != pending.Digest || len(in.EmailHash) != 64 || in.Input.Version != 6 || in.Input.Report != report || r.Header.Get("Idempotency-Key") == "" {
					t.Error("wrong feedback authority")
				}
				if in.Input.Kind == "REVIEW" {
					kind, reason = "REVIEW", ""
					if in.Input.Scores["response"] != 4 || in.Input.Scores["quality"] != 5 || !in.Input.Independent || in.Input.Reason != "" {
						t.Error("lost signed review scores")
					}
				} else if in.Input.Kind != "COMPLAINT" || in.Input.Reason != "WARRANTY" {
					t.Error("wrong feedback kind")
				}
				w.WriteHeader(202)
			}
			response := domainkit.SupplyFeedbackReceipt{Version: 6, Report: report, Command: pending.ID, Request: out.ID, Booking: booking, Digest: pending.Digest, Items: []domainkit.SupplyFeedbackItem{{ID: feedbackID, Kind: kind, State: "PENDING", Reason: reason, Created: nowStamp}}}
			if malformed.Load() {
				response.Request = ids.New()
			}
			data = response
		case "GET " + domainkit.SupplyPrefix + "/" + booking.String() + "/visit":
			v := domainkit.SupplyVisit{Command: pending.ID, Request: out.ID, Booking: booking, SourceDigest: pending.Digest, Version: 5, State: "SUBMITTED", Starts: nowStamp, Ends: nowStamp.Add(time.Hour), Report: report, Before: 1, After: 1}
			if malformed.Load() {
				v.Command = ids.New()
			}
			data = v
		case "POST " + domainkit.SupplyPrefix + "/" + booking.String() + "/visit/evidence":
			data = map[string]any{"photo": photo, "booking_id": booking, "link": domainkit.VisitLink{URL: "https://storage.example.test/restricted", Expires: h.clock.now().Add(time.Minute)}}
		case "POST " + domainkit.SupplyPrefix + "/" + booking.String() + "/visit/accept":
			var in domainkit.BuyerVisit
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Buyer != out.ID || in.Version != 5 || in.Digest != report || r.Header.Get("Idempotency-Key") == "" {
				t.Error("bad source decision")
			}
			data = domainkit.VisitReceipt{ID: booking, Version: 6, State: "COMPLETED"}
		default:
			t.Error(r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer provider.Close()

	var e error
	h.app.Service.Suppliers, e = httpx.NewClient(httpx.ClientConfig{BaseURL: provider.URL, Tokens: h.app.Cfg.Identity.Signer, Audience: string(platform.ArtisanService)})
	if e != nil {
		t.Fatal(e)
	}
	visit := path + "/visit"
	decide := domainkit.SupplyVisitCommand{Action: "ACCEPT", Version: 5, Digest: report, Detail: "Source inspected work"}
	h.expect(h.get(o, visit), 409, "")
	h.expect(h.post(o, path+"/reconcile", map[string]any{"version": 2}), 200, "")
	h.expect(h.get(other, visit), 404, "")
	malformed.Store(true)
	h.expect(h.get(o, visit), 409, "")
	malformed.Store(false)
	h.expect(h.get(o, visit), 200, "")
	h.expect(h.post(o, visit+"/evidence", photo), 200, "")
	h.expect(h.post(o, visit, decide), 200, "")
	var result domainkit.SupplyOrder
	h.get(o, path).data(t, &result)
	if result.VisitDecision == nil || result.VisitDecision.ID != booking || result.VisitDecision.State != "COMPLETED" || result.VisitDecision.Version != 6 {
		t.Fatal(result)
	}
	feedback := visit + "/feedback"
	review := domainkit.SupplyFeedbackInput{Kind: "REVIEW", Version: 6, Report: report, Independent: true, Detail: "Answered on the first visit", Scores: map[string]int{"response": 4, "quality": 5}}
	h.expect(h.post(other, feedback, review), 404, "")
	h.expect(h.post(o, feedback, review), 202, "")
	in := domainkit.SupplyFeedbackInput{Kind: "COMPLAINT", Version: 6, Report: report, Reason: "WARRANTY", Detail: "Inspect the warranty period"}
	h.expect(h.post(o, feedback, in), 202, "")
	h.expect(h.get(other, feedback), 404, "")
	h.expect(h.get(o, feedback), 200, "")
	malformed.Store(true)
	h.expect(h.get(o, feedback), 409, "")
	h.expect(h.post(o, feedback, in), 409, "")
}
