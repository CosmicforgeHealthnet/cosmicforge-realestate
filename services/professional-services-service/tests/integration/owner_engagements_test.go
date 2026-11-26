package integration

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func appointmentPayload(appointment, ref, property ids.ID, status string, version int64) map[string]any {
	return map[string]any{"schema_version": 1, "appointment_id": appointment, "professional_ref": ref, "property_id": property, "sale_id": nil, "purpose": "VALUATION",
		"scope": "Market valuation for refinancing", "status": status, "data_room_grant_id": nil, "due_by": "2027-01-31", "appointment_version": version, "occurred_at": time.Now().UTC()}
}

func ownerAppointment(t *testing.T, id ids.ID, p map[string]any) events.Envelope {
	return domaintest.Envelope(t, platform.IndividualOwnerService, "owner.professional_appointment.updated.v1", "professional_appointment", id, p)
}

func engagementEvents(t *testing.T, k *domaintest.Kit) []map[string]any {
	t.Helper()
	rows, err := k.RT.Pool.Query(t.Context(), `SELECT payload FROM outbox_events WHERE event_type='professional.engagement.updated.v1' ORDER BY occurred_at,event_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		m := map[string]any{}
		_ = json.Unmarshal(raw, &m)
		out = append(out, m)
	}
	return out
}

func TestOwnerEngagementProjectionAndProviderUpdates(t *testing.T) {
	k := domaintest.New(t, platform.ProfessionalServicesService, migrations.FS, withoutVerification)
	h := usecases.OwnerHandler(k.RT)
	deliver := func(e events.Envelope) error { return k.Deliver(usecases.OwnerConsumer, h, e) }
	pro, other := k.Account("valuer@owner-pro.test"), k.Account("other@owner-pro.test")
	// The owner names the professional by profile id (from search).
	profile, verification := ids.New(), ids.New()
	if _, err := k.RT.Pool.Exec(t.Context(), `INSERT INTO professional_profiles(account_id,id,profession,license_number,state,verification_id,verified_at) VALUES($1,$2,'VALUER','VAL-12345','VERIFIED',$3,now())`,
		pro, profile, verification); err != nil {
		t.Fatal(err)
	}
	appointment, property := ids.New(), ids.New()
	requested := ownerAppointment(t, appointment, appointmentPayload(appointment, profile, property, "REQUESTED", 1))
	for range 2 {
		if err := deliver(requested); err != nil {
			t.Fatal(err)
		}
	}
	forged := requested
	forged.EventID, forged.Producer = ids.New(), string(platform.MarketplaceService)
	if err := deliver(forged); !events.IsPermanent(err) {
		t.Fatalf("forged producer: %v", err)
	}
	stranger := ids.New()
	if err := deliver(ownerAppointment(t, stranger, appointmentPayload(stranger, ids.New(), property, "REQUESTED", 1))); !events.IsPermanent(err) {
		t.Fatalf("unknown professional: %v", err)
	}
	items := k.Actor(pro, "GET", "/owner-engagements", "", nil).Items()
	if len(items) != 1 || len(k.Actor(other, "GET", "/owner-engagements", "", nil).Items()) != 0 {
		t.Fatalf("engagements %v", items)
	}
	g := items[0].(map[string]any)
	gid := g["id"].(string)
	if g["status"] != "REQUESTED" || g["due_by"] != "2027-01-31" || !strings.Contains(strings.Join(toStrings(g["allowed_updates"]), ","), "QUOTE") {
		t.Fatalf("engagement %v", g)
	}
	path := "/owner-engagements/" + gid + "/updates"
	if r := k.Actor(pro, "POST", path, "u-start", map[string]any{"type": "START"}); r.Status != 409 {
		t.Fatalf("start before appointment %d", r.Status)
	}
	if r := k.Actor(pro, "POST", path, "u-bad", map[string]any{"type": "QUOTE"}); r.Status != 400 {
		t.Fatalf("quote without amount %d", r.Status)
	}
	if r := k.Actor(other, "POST", path, "u-other", map[string]any{"type": "QUOTE", "quote_amount_minor": 1}); r.Status != 404 {
		t.Fatalf("other professional %d", r.Status)
	}
	quote := map[string]any{"type": "QUOTE", "quote_amount_minor": 25000000, "quote_valid_until": time.Now().UTC().Add(72 * time.Hour), "conflict_declared": true, "conflict_note": "Valued it in 2024"}
	q1 := k.Actor(pro, "POST", path, "u-quote", quote)
	q2 := k.Actor(pro, "POST", path, "u-quote", quote)
	if q1.Status != 201 || string(q1.Raw) != string(q2.Raw) {
		t.Fatalf("quote %d %s / %s", q1.Status, q1.Raw, q2.Raw)
	}
	evs := engagementEvents(t, k)
	if len(evs) != 1 || evs[0]["appointment_id"] != appointment.String() || evs[0]["professional_ref"] != profile.String() || evs[0]["type"] != "QUOTE" ||
		evs[0]["licence_ref"] != "verification-service:"+verification.String() || evs[0]["quote_amount_minor"].(float64) != 25000000 || evs[0]["conflict_declared"] != true {
		t.Fatalf("engagement events %v", evs)
	}
	// Owner appoints; a stale REQUESTED arriving later changes nothing; START is sent.
	if err := deliver(ownerAppointment(t, appointment, appointmentPayload(appointment, profile, property, "APPOINTED", 4))); err != nil {
		t.Fatal(err)
	}
	if err := deliver(ownerAppointment(t, appointment, appointmentPayload(appointment, profile, property, "QUOTING", 2))); err != nil {
		t.Fatal(err)
	}
	if r := k.Actor(pro, "POST", path, "u-start-2", map[string]any{"type": "START"}); r.Status != 201 {
		t.Fatalf("start %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(pro, "POST", path, "u-report", map[string]any{"type": "REPORT", "report_signed": false}); r.Status != 412 {
		t.Fatalf("unsigned report %d", r.Status)
	}
	// Owner cancels: everything stops.
	if err := deliver(ownerAppointment(t, appointment, appointmentPayload(appointment, profile, property, "CANCELLED", 6))); err != nil {
		t.Fatal(err)
	}
	if r := k.Actor(pro, "POST", path, "u-decline", map[string]any{"type": "DECLINE"}); r.Status != 409 {
		t.Fatalf("update after cancellation %d %s", r.Status, r.Raw)
	}
	detail := k.Actor(pro, "GET", "/owner-engagements/"+gid, "", nil).Data()
	if detail["engagement"].(map[string]any)["status"] != "CANCELLED" || len(detail["updates"].([]any)) != 2 {
		t.Fatalf("detail %v", detail)
	}
}

// withoutVerification composes the service without a Verification client
// (credentials are seeded directly in these tests).
func withoutVerification(rt *domainkit.Runtime) domainkit.App {
	return usecases.NewWithVerification(rt, nil)
}

func toStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func TestOwnerEngagementsOverRealJetStream(t *testing.T) {
	k := domaintest.New(t, platform.ProfessionalServicesService, migrations.FS, withoutVerification)
	b := k.Broker()
	prefix, ctx := k.RT.Cfg.SubjectPrefix, t.Context()
	// The professional stream (professional.>) and the owner stream must coexist.
	if err := b.Conn.EnsureStream(ctx, k.RT.StreamConfig()); err != nil {
		t.Fatal(err)
	}
	if err := b.Conn.EnsureStream(ctx, jetstream.StreamConfig{Name: jetstream.StreamName(prefix, "owner"), Subjects: []string{prefix + ".owner.>"}}); err != nil {
		t.Fatalf("owner stream overlaps the professional stream: %v", err)
	}
	pro := k.Account("live@owner-pro.test")
	k.App.Consumers(ctx, b.Conn)
	appointment := ids.New()
	e := ownerAppointment(t, appointment, appointmentPayload(appointment, pro, ids.New(), "REQUESTED", 1))
	b.Publish(t, prefix, e)
	b.Publish(t, prefix, e)
	testkit.Eventually(t, 30*time.Second, func() bool {
		return len(k.Actor(pro, "GET", "/owner-engagements", "", nil).Items()) == 1
	}, "owner appointment never projected (account-id professional_ref)")
}
