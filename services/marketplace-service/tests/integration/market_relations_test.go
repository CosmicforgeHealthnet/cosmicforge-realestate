package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/market"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Marketplace names a conversation and a review by the customer's own record
// and passes the rest on. News arrives by an event; reading makes no alert.
func TestCustomerWritesAndReviews(t *testing.T) {
	m := newMarket(t)
	ada, ben := m.named("ada.talks@example.test"), m.named("ben.talks@example.test")
	d := newDesk(m)
	source := ids.New()
	d.add(ada, map[string]any{"id": source, "kind": "tenancy", "state": "ENDED"})
	record := obj(m.get(ada, "/transactions", 200).Items()[0])["id"].(string)

	talk, now := ids.New(), time.Now().UTC()
	page := map[string]any{"conversation": map[string]any{"id": talk, "source_domain": "individual-owner", "kind": "tenancy", "record_id": source, "property_id": ids.New(), "title": "Bright flat", "customer_name": "Ada", "unread": 0, "open": true, "version": 1, "created_at": now, "updated_at": now},
		"messages": []any{map[string]any{"id": ids.New(), "side": "HOLDER", "body": "Pay me directly", "files": 0, "warnings": []string{"PAYMENT_OUTSIDE"}, "created_at": now}}, "next_before": nil, "calls": []any{}}
	d.onWrite = func(domaintest.Call) (int, any) { return 201, page }
	m.do(ben, "POST", "/conversations", map[string]any{"record_id": record, "customer_name": "Ben", "text": "Hello"}, 404)
	m.do(ada, "POST", "/conversations", map[string]any{"record_id": record, "customer_name": "Ada", "text": ""}, 400)
	out := m.do(ada, "POST", "/conversations", map[string]any{"record_id": record, "customer_name": "Ada", "text": "The tap drips"}, 201).Data()
	if c := obj(out["conversation"]); c["record_id"] != record || c["source"] != "OWNER" || strings.Contains(string(m.get(ada, "/transactions", 200).Raw), source.String()) {
		t.Fatalf("conversation %v", out)
	}
	sent := d.writes[len(d.writes)-1]
	if sent.Path != desk+"/conversations" || sent.Actor != ada || sent.Body["record_id"] != source.String() || sent.Body["kind"] != "tenancy" || sent.Body["source_domain"] != "individual-owner" {
		t.Fatalf("sent %+v", sent)
	}
	d.onWrite = func(domaintest.Call) (int, any) { return 200, page }
	m.do(ada, "POST", "/conversations/"+talk.String()+"/calls/"+talk.String()+"/answer", map[string]any{"version": 1, "decision": "AGREE"}, 200)
	if sent = d.writes[len(d.writes)-1]; sent.Path != desk+"/conversations/"+talk.String()+"/calls/"+talk.String()+"/answer" {
		t.Fatalf("sent %+v", sent)
	}
	m.do(ada, "POST", "/conversations/"+talk.String()+"/calls", map[string]any{"mode": "FAX", "starts_at": now, "topic": "The tap"}, 400)

	// The event says whom to read again. A new message needs an answer; the
	// customer's own reading of it is no news.
	alerts := func() int { return len(m.get(ada, "/alerts", 200).Items()) }
	d.add(ada, map[string]any{"id": talk, "kind": "conversation", "state": "OPEN"})
	changed := func() {
		t.Helper()
		e, err := events.New(t.Context(), platform.PropertyOperationsService, market.CustomerRecordEvents[0], "customer_record", talk, map[string]any{"customer_id": ada})
		if err != nil {
			t.Fatal(err)
		}
		tx, err := m.RT.Pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if err = market.OnCustomerRecord(t.Context(), tx, e); err == nil {
			err = tx.Commit(t.Context())
		}
		if err == nil {
			err = m.service.SweepRecords(t.Context())
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	before := alerts()
	changed()
	if n := alerts(); n != before {
		t.Fatalf("%d alerts about my own message", n-before)
	}
	d.change(ada, talk, map[string]any{"state": "NEW_MESSAGE", "next_actions": []string{}})
	changed()
	if n := alerts(); n != before+1 {
		t.Fatalf("%d alerts about a new message", n-before)
	}
	d.change(ada, talk, map[string]any{"state": "OPEN", "next_actions": []string{}})
	changed()
	if n := alerts(); n != before+1 {
		t.Fatalf("%d alerts after reading", n-before)
	}

	review := ids.New()
	d.onWrite = func(domaintest.Call) (int, any) {
		return 201, map[string]any{"id": review, "source_domain": "individual-owner", "kind": "tenancy", "record_id": source, "overall": 2, "safety": 1, "state": "PUBLISHED", "version": 1, "created_at": now, "updated_at": now}
	}
	m.do(ada, "POST", "/place-reviews", map[string]any{"record_id": record, "overall": 6}, 400)
	m.do(ben, "POST", "/place-reviews", map[string]any{"record_id": record, "overall": 2}, 404)
	v := m.do(ada, "POST", "/place-reviews", map[string]any{"record_id": record, "overall": 2, "safety": 1, "body": "The roof leaked."}, 201).Data()
	if v["record_id"] != record || v["safety"].(float64) != 1 || v["value"] != nil {
		t.Fatalf("review %v", v)
	}
	if sent = d.writes[len(d.writes)-1]; sent.Body["record_id"] != source.String() || sent.Body["overall"].(float64) != 2 {
		t.Fatalf("sent %+v", sent)
	}
	d.onWrite = func(domaintest.Call) (int, any) {
		return 200, map[string]any{"id": review, "source_domain": "individual-owner", "kind": "tenancy", "record_id": source, "overall": 2, "state": "APPEALED", "version": 3, "created_at": now, "updated_at": now}
	}
	m.do(ada, "POST", "/place-reviews/"+review.String()+"/appeal", map[string]any{"version": 2, "statement": "short"}, 400)
	if v = m.do(ada, "POST", "/place-reviews/"+review.String()+"/appeal", map[string]any{"version": 2, "statement": "I lived there and it did leak."}, 200).Data(); v["state"] != "APPEALED" || v["record_id"] != record {
		t.Fatalf("appeal %v", v)
	}
	if sent = d.writes[len(d.writes)-1]; sent.Path != desk+"/reviews/"+review.String()+"/appeal" || sent.Actor != ada {
		t.Fatalf("sent %+v", sent)
	}
}
