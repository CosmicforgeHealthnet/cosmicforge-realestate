package service

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// timed finds the timeline entries of one kind.
func timed(d map[string]any, kind string) []map[string]any {
	var out []map[string]any
	for _, x := range d["steps"].([]any) {
		if s := x.(map[string]any); s["kind"] == kind {
			out = append(out, s)
		}
	}
	return out
}

// PS-J48 (service part): a client abroad follows a lawyer, an inspector and a
// designer for one property. The source's own purchase, building and
// management decisions are in the cross-service journey.
func TestPS28RemoteAcquisitionToManagement(t *testing.T) {
	var pay payments
	w := newWorld(t, withPayment(&pay))
	home := ids.New()
	law, abroad, title := func() (*person, *customer, string) {
		p := w.signUp("lawyer")
		p.qualify("LAWYER", "NG")
		u := w.customer(platform.MarketplaceService)
		return p, u, p.engage(u, p.offer("CONVEYANCING", "NG"), "CONVEYANCING", "NG-LA", obj{"property_ref": home})
	}()
	inspector := w.signUp("inspector")
	inspector.qualify("INSPECTOR", "NG")
	look := inspector.engage(abroad, inspector.offer("BUILDING_INSPECTION", "NG"), "BUILDING_INSPECTION", "NG-LA", obj{"property_ref": home, "currency": "USD"})
	elsewhere := inspector.engage(abroad, inspector.offer("BUILDING_INSPECTION", "NG"), "BUILDING_INSPECTION", "NG-LA", obj{"property_ref": ids.New()})
	neighbour := w.customer(platform.MarketplaceService)
	theirs := law.engage(neighbour, law.offer("CONVEYANCING", "NG"), "CONVEYANCING", "NG-LA", obj{"property_ref": home})

	// The client answers in their own time zone; the slot is one instant.
	call := law.ok("POST", "/bookings", obj{"mandate_id": title, "kind": "CONSULTATION", "mode": "REMOTE", "title": "Title results", "local_start": w.day(5) + "T10:00", "timezone": "America/Toronto", "minutes": 30})
	abroad.ok("POST", "/bookings/"+call["id"].(string)+"/answer", obj{"version": call["version"], "state": "CONFIRMED"})
	law.ok("POST", "/mandates/"+title+"/evidence/requests", obj{"from": "CLIENT", "items": []any{obj{"category": "IDENTITY", "label": "Proof of address abroad", "confidentiality": "STANDARD", "required": true}}})
	law.file(title, "OTHER", nil)
	final := inspector.final(look, "GENERAL_REPORT", nil)
	path := "/timeline?property_ref=" + home.String()
	before := abroad.ok("GET", path, nil)
	if len(timed(before, "REPORT")) != 0 || len(timed(before, "DOCUMENT")) != 1 || timed(before, "DOCUMENT")[0]["action"] != "PROVIDE_DOCUMENT" {
		t.Fatalf("unfinished or private work was shown: %v", before)
	}
	inspector.ok("POST", "/reports/"+inspector.sign(final, "BUILDING_INSPECTION")["id"].(string)+"/deliver", nil)
	bill := func(p *person, mandate string) map[string]any {
		id := p.ok("POST", "/mandates/"+mandate+"/invoices", obj{"lines": []any{obj{"description": "Agreed work", "component": "REPORT", "amount_minor": 5000000}}})["id"].(string)
		return charge(p.ok("POST", "/invoices/"+id+"/issue", nil), 0)
	}
	bill(inspector, elsewhere)
	naira, dollars := bill(law, title), bill(inspector, look)

	d := abroad.ok("GET", path, nil)
	if m := d["mandates"].([]any); len(m) != 2 || m[0].(map[string]any)["id"] != look || m[1].(map[string]any)["id"] != title {
		t.Fatalf("mandates %v", m)
	}
	for _, x := range d["steps"].([]any) {
		if id := x.(map[string]any)["mandate_id"]; id == elsewhere || id == theirs {
			t.Fatalf("another matter was shown: %v", x)
		}
	}
	if b := timed(d, "APPOINTMENT"); len(b) != 1 || b[0]["remote"] != true || b[0]["timezone"] != "America/Toronto" || b[0]["at"] != call["starts_at"] {
		t.Fatalf("appointment %v", b)
	}
	report := timed(d, "REPORT")
	if len(report) != 1 || report[0]["action"] != "ACKNOWLEDGE_REPORT" || report[0]["digest"] != final["manifest_digest"] {
		t.Fatalf("report %v", report)
	}
	money := func() map[string]map[string]any {
		out := map[string]map[string]any{}
		for _, x := range abroad.ok("GET", path, nil)["money"].([]any) {
			out[x.(map[string]any)["currency"].(string)] = x.(map[string]any)
		}
		return out
	}
	// A delivered report did not charge anybody, and currencies stay apart.
	m := money()
	if len(m) != 2 || m["NGN"]["awaiting_approval_minor"] != 5000000.0 || m["USD"]["awaiting_approval_minor"] != 5000000.0 || m["USD"]["paid_minor"] != 0.0 || d["conversion"] != "NOT_ENABLED" {
		t.Fatalf("money %v", m)
	}
	r := report[0]["id"].(string)
	abroad.ok("POST", "/reports/"+r+"/acknowledge", obj{"manifest_digest": final["manifest_digest"]})
	abroad.ok("POST", "/charges/"+dollars["id"].(string)+"/answer", approve(dollars, true))
	if m = money(); m["USD"]["approved_minor"] != 5000000.0 || m["NGN"]["approved_minor"] != 0.0 || naira["currency"] != "NGN" {
		t.Fatalf("one consent moved another charge: %v", m)
	}
	if s := timed(abroad.ok("GET", path, nil), "REPORT")[0]["action"]; s != "" {
		t.Fatalf("still asks to acknowledge: %v", s)
	}
	if n := len(neighbour.ok("GET", path, nil)["mandates"].([]any)); n != 1 {
		t.Fatalf("a neighbour with an interest in the same property sees %d mandates", n)
	}
	abroad.refused(422, "", "GET", "/timeline?property_ref=home", nil)

	// A direct client abroad has the same view until the practice ends it.
	k := law.ok("POST", "/clients", obj{"kind": "INDIVIDUAL", "name": "Ada Overseas", "email": "ada@example.test", "country": "CA", "consent_basis": "CLIENT_REQUEST", "consent_at": w.RT.Now()})["id"].(string)
	req := law.ok("POST", "/requests", work("CONVEYANCING", "NG-LA", "BUYER", obj{"client_id": k, "property_label": "House in Lekki"}))["id"].(string)
	law.clear(req)
	law.quote(req, 100000, obj{"valid_days": 7})
	link := law.ok("POST", "/clients/"+k+"/access", obj{"days": 14})["access_token"]
	see := func() (int, map[string]any) {
		r := w.public("POST", "/client-access/timeline/read", obj{"access_token": link})
		return r.Status, r.Data()
	}
	if s, v := see(); s != 200 || len(v["mandates"].([]any)) != 0 {
		t.Fatalf("direct client %d %v", s, v)
	}
	want(t, law.do("DELETE", "/clients/"+k+"/access", nil), 200, "")
	if s, _ := see(); s != 401 {
		t.Fatalf("revoked link still answers %d", s)
	}
}
