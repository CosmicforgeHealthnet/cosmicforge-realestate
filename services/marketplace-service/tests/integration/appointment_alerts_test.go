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
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestMarketplaceAppointmentAlertsAndPaidRecalls(t *testing.T) {
	ctx := t.Context()
	booking, slot, product, recall := ids.New(), ids.New(), ids.New(), ids.New()
	event := func(topic, kind string, id ids.ID, payload any) events.Envelope {
		v, e := events.New(ctx, platform.ArtisanService, topic, kind, id, payload)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	crew := event("artisan.crew.changed.v1", "service_booking", booking, map[string]any{"id": booking, "version": 3, "crew_size": 2, "action": "REPLACED", "buyer_id": ids.New()})
	due := event("artisan.occurrence.alert.v1", "service_booking", booking, map[string]any{"id": booking, "slot_id": slot, "kind": "DUE"})
	recallEvent := func(state string) events.Envelope {
		return event("artisan.product_recall.changed.v1", "product_recall", recall, map[string]any{"state": state, "product_id": product, "product_version": 2})
	}
	final := recallEvent("RECALLED")
	category := ids.New()
	suspension := event("artisan.restriction.changed.v1", "category_case", category, map[string]any{"id": category, "version": 3, "state": "SUSPENDED", "buyer_id": ids.New()})
	var restrictions, checks, claims atomic.Int32
	claim := func() events.Envelope {
		id := ids.New()
		return event("artisan.claim.changed.v1", "insurance_claim", id, map[string]any{"id": id, "version": 3, "state": "AWAITING_CONFIRMATION", "buyer_ref": ids.New()})
	}
	current, old, internal, changed := claim(), claim(), claim(), claim()
	var switched atomic.Bool
	var buyer, other ids.ID
	var approved atomic.Bool
	var attempts, reminders, recalls atomic.Int32
	ref := "visit:" + crew.EventID.String()
	notification := ids.New()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned authority request")
		}
		var out any
		switch r.URL.Path {
		case "/internal/v1/vendor-artisan/insurance/claims/" + current.AggregateID.String() + "/notice",
			"/internal/v1/vendor-artisan/insurance/claims/" + old.AggregateID.String() + "/notice",
			"/internal/v1/vendor-artisan/insurance/claims/" + internal.AggregateID.String() + "/notice",
			"/internal/v1/vendor-artisan/insurance/claims/" + changed.AggregateID.String() + "/notice":
			for _, ev := range []events.Envelope{current, old, internal, changed} {
				if !strings.Contains(r.URL.Path, ev.AggregateID.String()) {
					continue
				}
				proof := map[string]any{"id": ev.AggregateID, "event_id": ev.EventID, "version": 3, "state": "AWAITING_CONFIRMATION", "buyer_ref": buyer}
				switch ev.EventID {
				case old.EventID:
					proof["version"] = 4
				case internal.EventID:
					delete(proof, "buyer_ref")
				case current.EventID:
					if !approved.Load() {
						proof["event_id"] = ids.New()
					}
				case changed.EventID:
					if switched.Load() {
						proof["buyer_ref"] = other
					}
				}
				out = proof
			}
		case "/internal/v1/vendor-artisan/restriction-notices/" + suspension.EventID.String():
			var in domainkit.RestrictionLookup
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&in) != nil || r.URL.RawQuery != "" {
				t.Error("unsafe scope read")
			}
			proof := domainkit.RestrictionRecipients{Event: suspension.EventID, Category: category, Version: 3, Until: time.Now().UTC().Add(time.Hour), Buyers: []ids.ID{buyer, other}}
			if !approved.Load() {
				proof.Version++
			}
			if in.Target != nil {
				if *in.Target == other {
					proof.Buyers = []ids.ID{}
				} else if *in.Target == buyer {
					if checks.Add(1) == 1 {
						proof.Buyers = []ids.ID{other}
					} else {
						proof.Buyers = []ids.ID{buyer}
					}
				} else {
					t.Error("event-provided recipient used")
				}
			}
			out = proof
		case "/internal/v1/vendor-artisan/booking-activity/" + crew.EventID.String():
			id := crew.EventID
			if !approved.Load() {
				id = ids.New()
			}
			out = domainkit.AppointmentAlert{Buyer: buyer, Booking: booking, Event: id, Resource: booking, Kind: "REPLACED", Topic: crew.EventType, Slot: slot, Until: time.Now().Add(time.Hour)}
		case "/internal/v1/vendor-artisan/booking-activity/" + due.EventID.String():
			out = domainkit.AppointmentAlert{Buyer: buyer, Booking: booking, Event: due.EventID, Resource: booking, Kind: "DUE", Topic: due.EventType, Slot: slot, Until: time.Now().Add(time.Hour)}
		case "/internal/v1/vendor-artisan/product-recalls/" + recall.String() + "/notice":
			version := 2
			if !approved.Load() {
				version++
			}
			out = map[string]any{"state": "RECALLED", "product_id": product, "product_version": version, "recall_id": recall, "event_id": final.EventID}
		default:
			t.Error("unexpected provider path", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": out})
	}))
	defer provider.Close()
	transport := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned notification command")
		}
		recipient := map[string]any{"recipient_domain": "marketplace", "recipient_id": buyer}
		out := map[string]any{"requested_by_service": platform.MarketplaceService, "template_key": "marketplace.visit_team", "category": "TRANSACTIONAL", "caller_reference": ref, "notification_id": notification, "recipient": recipient}
		if r.Method == "POST" {
			var body map[string]any
			if e := json.NewDecoder(r.Body).Decode(&body); e != nil {
				t.Error(e)
				return
			}
			raw, _ := json.Marshal(body["recipient"])
			want, _ := json.Marshal(recipient)
			if string(raw) != string(want) || body["destinations"] != nil || len(body["channels"].([]any)) != 1 || body["channels"].([]any)[0] != "PUSH" || body["caller_reference"] != r.Header.Get("Idempotency-Key") {
				t.Error("control violation", body)
			}
			switch body["template_key"] {
			case "marketplace.visit_team":
				if body["caller_reference"] != ref {
					t.Error("retry changed idempotency key")
				}
				switch attempts.Add(1) {
				case 1:
					http.Error(w, "offline", http.StatusServiceUnavailable)
					return
				case 2:
					out["recipient"] = map[string]any{"recipient_domain": "marketplace", "recipient_id": other}
				}
				out["deliveries"] = []any{map[string]any{"channel": "PUSH", "status": "QUEUED"}}
			case "marketplace.claim_changed":
				if r.Header.Get("Idempotency-Key") == "claim:"+changed.EventID.String() && !switched.Swap(true) {
					http.Error(w, "offline", http.StatusServiceUnavailable)
					return
				}
				if !approved.Load() || r.Header.Get("Idempotency-Key") != "claim:"+current.EventID.String() {
					t.Error("wrong claim authority")
				}
				claims.Add(1)
				out["template_key"] = body["template_key"]
				out["caller_reference"] = body["caller_reference"]
				out["notification_id"] = ids.New()
				out["suppressed"] = []any{map[string]any{"channel": "PUSH", "reason": "NO_ACTIVE_PUSH_ENDPOINT"}}
			case "marketplace.provider_restriction":
				restrictions.Add(1)
				if !strings.HasPrefix(r.Header.Get("Idempotency-Key"), "restriction:") || checks.Load() < 2 {
					t.Error("missing valid restriction proof")
				}
				out["template_key"] = body["template_key"]
				out["caller_reference"] = body["caller_reference"]
				out["notification_id"] = ids.New()
				out["suppressed"] = []any{map[string]any{"channel": "PUSH", "reason": "NO_ACTIVE_PUSH_ENDPOINT"}}
			case "marketplace.visit_due", "marketplace.product_recall":
				if body["template_key"] == "marketplace.visit_due" {
					reminders.Add(1)
					out["category"] = "ACTIVITY"
				} else {
					recalls.Add(1)
				}
				out["template_key"] = body["template_key"]
				out["caller_reference"] = body["caller_reference"]
				out["notification_id"] = ids.New()
				out["suppressed"] = []any{map[string]any{"channel": "PUSH", "reason": "NO_ACTIVE_PUSH_ENDPOINT"}}
			default:
				t.Error("unexpected template", body)
			}
		} else if r.Method == "GET" && r.URL.Path == "/internal/v1/notifications/"+notification.String() {
			out["deliveries"] = []any{map[string]any{"channel": "PUSH", "status": "SENT"}}
		} else {
			t.Error(r.Method, r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": out})
	}))
	defer transport.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		client := func(server *httptest.Server, service platform.Service) *httpx.Client {
			c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: server.URL, Audience: string(service), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
			if e != nil {
				t.Fatal(e)
			}
			return c
		}
		return customer.NewWith(rt, customer.Deps{Artisans: client(provider, platform.ArtisanService), Notifications: client(transport, platform.NotificationService)})
	})
	buyer = k.Account("appointment@example.test")
	other = k.Account("different@example.test")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	purchase := func(actor, item ids.ID, revision int, state string, valid bool) {
		id, accept := ids.New(), ids.New()
		quote, consent := strings.Repeat("a", 64), strings.Repeat("b", 64)
		exec(`INSERT INTO commerce_checkouts(id,account_id,lines,state,quote) VALUES($1,$2,'[]',$3,$4)`, id, actor, state, map[string]any{"checkout_ref": id, "digest": quote, "lines": []any{map[string]any{"product_id": item, "product_version": revision}}})
		if !valid {
			quote = strings.Repeat("c", 64)
		}
		exec(`INSERT INTO commerce_acceptances(checkout_id,id,buyer_id,digest,snapshot) VALUES($1,$2,$3,$4,$5)`, id, accept, actor, consent, map[string]any{"checkout_id": id, "quote_digest": quote, "digest": consent})
		exec(`INSERT INTO commerce_collections(checkout_id,quote_ref,locked_quote,policy_version,requires_custody,intent_ref,allocation_ref,payment_state)
    VALUES($1,$2,'{}','1',true,$3,$4,'VERIFIED_SUCCESS')`, id, accept, ids.New(), ids.New())
	}
	purchase(buyer, product, 1, "PAID", true)
	purchase(buyer, product, 2, "PAID", true)
	purchase(other, ids.New(), 2, "PAID", true)
	purchase(other, product, 3, "PAID", true)
	purchase(other, product, 2, "PAYMENT_FAILED", true)
	purchase(other, product, 2, "PAID", false)
	apply := func(e events.Envelope) {
		t.Helper()
		if err := k.RT.ApplyOnce(ctx, customer.AppointmentConsumer, e, customer.AppointmentHandler()); err != nil {
			t.Fatal(err)
		}
	}
	pump := func() {
		t.Helper()
		exec("UPDATE customer_recall_sources SET next_attempt=now()")
		exec("UPDATE customer_restriction_sources SET next_attempt=now()")
		exec("UPDATE customer_restriction_notices SET next_attempt=now() WHERE next_attempt IS NOT NULL")
		exec("UPDATE customer_provider_alerts SET next_attempt=now() WHERE next_attempt IS NOT NULL")
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
	}
	for _, ev := range []events.Envelope{current, old, internal, changed} {
		apply(ev)
	}
	apply(crew)
	apply(recallEvent("PENDING"))
	apply(recallEvent("CLEARED"))
	apply(final)
	apply(suspension)
	pump()
	if restrictions.Load() != 0 || checks.Load() != 0 || recalls.Load() != 0 || attempts.Load() != 0 {
		t.Fatal("unbound source delivered")
	}
	approved.Store(true)
	apply(due)
	for range 5 {
		apply(current)
		apply(crew)
		apply(due)
		apply(final)
		apply(suspension)
		pump()
	}
	var inactive int
	if err := k.RT.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM customer_provider_alerts WHERE kind='CLAIM' AND state='INACTIVE'").Scan(&inactive); err != nil || inactive != 3 || claims.Load() != 1 || !switched.Load() {
		t.Fatal("unverified claim sent or lost", err, inactive, claims.Load())
	}
	var scoped bool
	if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*)=2 AND count(*) FILTER(WHERE buyer_id=$1 AND state='SUPPRESSED')=1 AND count(*) FILTER(WHERE buyer_id=$2 AND state='INACTIVE')=1 FROM customer_restriction_notices WHERE event_id=$3`, buyer, other, suspension.EventID).Scan(&scoped); err != nil || !scoped || restrictions.Load() != 1 || checks.Load() != 2 {
		t.Fatal("restriction source retry, duplicate or recipient mismatch", err, restrictions.Load(), checks.Load())
	}
	if attempts.Load() != 3 || reminders.Load() != 1 || recalls.Load() != 1 {
		t.Fatalf("physical attempts %d reminders %d product alerts %d", attempts.Load(), reminders.Load(), recalls.Load())
	}
	for _, path := range []string{"/service-booking-alerts", "/product-recalls"} {
		if r := k.Actor(other, "GET", path, "", nil); r.Status != 200 || len(r.Items()) != 0 {
			t.Fatalf("cross-customer alert history %s", r.Raw)
		}
		r := k.Actor(buyer, "GET", path, "", nil)
		if r.Status != 200 || !strings.Contains(string(r.Raw), "SUPPRESSED") || strings.Contains(string(r.Raw), buyer.String()) {
			t.Fatalf("misreported fallback %s", r.Raw)
		}
		if path == "/service-booking-alerts" && (!strings.Contains(string(r.Raw), "SENT") || len(r.Items()) != 2) || path == "/product-recalls" && (len(r.Items()) != 1 || !strings.Contains(string(r.Raw), product.String())) {
			t.Fatalf("wrong alert history %s", r.Raw)
		}
	}
}
