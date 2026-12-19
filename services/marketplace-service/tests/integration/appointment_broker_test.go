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
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Use the production durable, a real JetStream store and two independent
// customers. The captures stand in for the signed Provider and Push endpoints.
func TestMarketplaceAppointmentBrokerRecovery(t *testing.T) {
	ctx := t.Context()
	booking, slot, otherBooking, otherSlot := ids.New(), ids.New(), ids.New(), ids.New()
	event := func(ref, when ids.ID, kind string, version int) events.Envelope {
		if version > 0 {
			return domaintest.Envelope(t, platform.ArtisanService, "artisan.crew.changed.v1", "service_booking", ref, map[string]any{"id": ref, "action": kind, "version": version, "crew_size": 2})
		}
		return domaintest.Envelope(t, platform.ArtisanService, "artisan.occurrence.alert.v1", "service_booking", ref, map[string]any{"id": ref, "slot_id": when, "kind": kind})
	}
	stale := event(booking, slot, "ASSIGNED", 2)
	crew := event(booking, slot, "REPLACED", 3)
	due := event(booking, slot, "DUE", 0)
	duplicate := event(booking, slot, "DUE", 0)
	missed := event(otherBooking, otherSlot, "MISSED", 0)
	hints := []events.Envelope{stale, crew, due, duplicate, missed}
	var people atomic.Value
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") == "" {
			t.Error("unsigned Provider lookup")
		}
		for _, e := range hints {
			if r.URL.Path != "/internal/v1/vendor-artisan/booking-activity/"+e.EventID.String() {
				continue
			}
			w.Header().Set("Content-Type", "application/json")
			if e.EventID == stale.EventID {
				w.WriteHeader(404)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "BOOKING_NOT_FOUND", "message": "Assignment changed"}})
				return
			}
			kind, at := "DUE", slot
			switch e.EventID {
			case crew.EventID:
				kind = "REPLACED"
			case missed.EventID:
				kind, at = "MISSED", otherSlot
			}
			bound := people.Load().(map[ids.ID]ids.ID)
			v := domainkit.AppointmentAlert{Buyer: bound[e.AggregateID], Booking: e.AggregateID, Resource: e.AggregateID, Event: e.EventID, Topic: e.EventType, Slot: at, Kind: kind, Until: time.Now().UTC().Add(time.Hour)}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": v})
			return
		}
		t.Error("unknown appointment event")
	}))
	defer source.Close()
	var sent atomic.Int32
	capture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Reference string `json:"caller_reference"`
			Template  string `json:"template_key"`
			Recipient struct {
				ID     ids.ID `json:"recipient_id"`
				Domain string `json:"recipient_domain"`
			} `json:"recipient"`
			Destinations any `json:"destinations"`
		}
		if r.Method != "POST" || r.Header.Get("Authorization") == "" || json.NewDecoder(r.Body).Decode(&in) != nil || in.Reference != r.Header.Get("Idempotency-Key") || in.Destinations != nil || in.Recipient.Domain != "marketplace" {
			t.Error("unsafe notification")
			return
		}
		owner, category := booking, "TRANSACTIONAL"
		switch in.Template {
		case "marketplace.visit_due":
			category = "ACTIVITY"
		case "marketplace.visit_team":
			if in.Reference != "visit:"+crew.EventID.String() {
				t.Error("stale worker assignment sent")
			}
		case "marketplace.visit_missed":
			owner = otherBooking
		default:
			t.Error("unexpected alert", in.Template)
		}
		if in.Recipient.ID != people.Load().(map[ids.ID]ids.ID)[owner] {
			t.Error("wrong buyer")
		}
		sent.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"notification_id": ids.New(), "caller_reference": in.Reference, "template_key": in.Template, "category": category, "recipient": in.Recipient, "requested_by_service": platform.MarketplaceService, "suppressed": []map[string]string{{"channel": "PUSH", "reason": "PREFERENCE_OFF"}}}})
	}))
	defer capture.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		client := func(server *httptest.Server, service platform.Service) *httpx.Client {
			c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: server.URL, Audience: string(service), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
			if err != nil {
				t.Fatal(err)
			}
			return c
		}
		return customer.NewWith(rt, customer.Deps{Artisans: client(source, platform.ArtisanService), Notifications: client(capture, platform.NotificationService)})
	})
	buyer, second := k.Account("booking-a@example.test"), k.Account("booking-b@example.test")
	people.Store(map[ids.ID]ids.ID{booking: buyer, otherBooking: second})
	b := k.Broker()
	prefix := k.RT.Cfg.SubjectPrefix
	if err := b.Conn.EnsureStream(ctx, jetstream.StreamConfig{Name: jetstream.StreamName(prefix, "artisan"), Subjects: []string{prefix + ".artisan.>"}}); err != nil {
		t.Fatal(err)
	}
	for _, e := range hints[:3] {
		b.Publish(t, prefix, e)
	}
	b.Server.Restart()
	testkit.Eventually(t, 20*time.Second, func() bool { return b.Conn.Ready(ctx) == nil }, "JetStream did not reconnect")
	if err := k.App.Consumers(ctx, b.Conn); err != nil {
		t.Fatal(err)
	}
	for _, e := range hints {
		b.Publish(t, prefix, e)
	}
	testkit.Eventually(t, 20*time.Second, func() bool {
		var n int
		return k.RT.Pool.QueryRow(ctx, "SELECT count(*) FROM processed_events WHERE consumer=$1", customer.AppointmentConsumer).Scan(&n) == nil && n == len(hints)
	}, "appointment durable did not resume")
	for range 2 {
		if err := k.App.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var ok bool
	if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*)=5 AND count(*) FILTER(WHERE state='SUPPRESSED')=3
 AND count(*) FILTER(WHERE state='INACTIVE')=2 FROM customer_provider_alerts`).Scan(&ok); err != nil || !ok || sent.Load() != 3 {
		t.Fatal("replayed, lost or stale alert", ok, sent.Load(), err)
	}
	for _, id := range []ids.ID{buyer, second} {
		got := k.Actor(id, "GET", "/service-booking-alerts", "", nil)
		expected, foreign := 2, otherBooking
		if id == second {
			expected, foreign = 1, booking
		}
		if got.Status != 200 || len(got.Items()) != expected || strings.Contains(string(got.Raw), foreign.String()) {
			t.Fatal("cross-account activity history", got.Status)
		}
	}
}
