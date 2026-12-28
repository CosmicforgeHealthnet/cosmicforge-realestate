package service

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// PS-J13: every fee basis is exact, and an offer ends by refusal or by time.
func TestPS04FeeBasesDeclineAndExpiry(t *testing.T) {
	w := newWorld(t)
	law := w.signUp("fees")
	law.qualify("LAWYER", "NG")
	offering := law.offer("CONVEYANCING", "NG")
	u := w.customer(platform.MarketplaceService)
	ask := func() string { return u.request(offering, "CONVEYANCING", "NG-LA", "BUYER", nil) }
	quote := func(r string, basis string, lines ...obj) obj {
		return law.quote(r, 1, obj{"basis": basis, "lines": lines})
	}
	r := ask()
	hours := obj{"code": "TIME", "description": "Review of the papers", "component": "APPOINTMENT", "hours": "2.5", "rate_minor": 1000001, "amount_minor": 2500003}
	draft := obj{"basis": "HOURLY", "lines": []obj{hours}, "deliverables": []string{"Note"}, "reliance": "Only the named client.", "ends_on": w.day(30), "valid_days": 2}
	if q := quote(r, "HOURLY", hours); q["amount_minor"] != 2500003.0 { // half a kobo rounds up
		t.Fatalf("hourly quote %v", q)
	}
	hours["amount_minor"] = 2400000
	law.refused(422, "AMOUNT_MISMATCH", "POST", "/requests/"+r+"/quotes", draft)
	delete(hours, "hours")
	law.refused(422, "HOURS_REQUIRED", "POST", "/requests/"+r+"/quotes", draft)
	stage := func(code string, n int) obj {
		return obj{"code": code, "description": "Stage " + code, "component": "MILESTONE", "amount_minor": n, "due_on": w.day(10)}
	}
	draft["basis"], draft["lines"] = "MILESTONE", []obj{stage("STAGE_A", 1), stage("STAGE_A", 2)}
	law.refused(422, "DUPLICATE_LINE", "POST", "/requests/"+r+"/quotes", draft)
	if q := quote(r, "MILESTONE", stage("STAGE_A", 300000), stage("STAGE_B", 700000)); q["amount_minor"] != 1000000.0 || q["expense_cap_minor"] != 100000.0 {
		t.Fatalf("staged quote %v", q)
	}

	fixed := quote(ask(), "FIXED", obj{"code": "ALL", "description": "Everything", "component": "REPORT", "amount_minor": 900000})
	path := "/quotes/" + fixed["id"].(string)
	u.ok("POST", path+"/decline", obj{"reason": "Too expensive for us"})
	u.refused(409, "", "POST", path+"/accept", acceptance(fixed))

	late := quote(ask(), "FIXED", obj{"code": "ALL", "description": "Everything", "component": "REPORT", "amount_minor": 900000})
	w.now += 15 * 24 * time.Hour
	u.refused(409, "", "POST", "/quotes/"+late["id"].(string)+"/accept", acceptance(late))
	if n := w.scan(`SELECT count(*)::text FROM mandates`); n != "0" {
		t.Fatalf("%s mandates from ended offers", n)
	}
}

// PS-J25: a local time that the clocks skip is refused, and a repeated one
// means its first occurrence.
func TestPS15ClockChanges(t *testing.T) {
	w := newWorld(t)
	p, _, m := w.solo("clock", "INSPECTOR", "BUILDING_INSPECTION")
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	var skipped, repeated time.Time // the next two Sundays on which the offset changes
	for day := w.RT.Now().In(london).AddDate(0, 0, 2); skipped.IsZero() || repeated.IsZero(); day = day.AddDate(0, 0, 1) {
		_, before := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, london).Zone()
		_, after := time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, london).Zone()
		if after > before && skipped.IsZero() {
			skipped = day
		}
		if after < before && repeated.IsZero() {
			repeated = day
		}
	}
	at := func(day time.Time, clock string) obj {
		return obj{"mandate_id": m, "kind": "CONSULTATION", "mode": "REMOTE", "title": "Results call", "local_start": day.Format(time.DateOnly) + "T" + clock, "timezone": "Europe/London", "minutes": 30}
	}
	p.refused(422, "TIME_DOES_NOT_EXIST", "POST", "/bookings", at(skipped, "01:30"))
	if v := p.ok("POST", "/bookings", at(repeated, "01:30")); v["starts_at"] != repeated.Format(time.DateOnly)+"T00:30:00Z" {
		t.Fatalf("a repeated hour became %v", v["starts_at"])
	}
	if v := p.ok("POST", "/bookings", at(repeated, "10:00")); v["starts_at"] != repeated.Format(time.DateOnly)+"T10:00:00Z" {
		t.Fatalf("after the change: %v", v["starts_at"])
	}
	p.refused(400, "INVALID_REQUEST", "POST", "/bookings", func() obj { b := at(repeated, "12:00"); b["timezone"] = "Mars/Base"; return b }())
}

// PS-J40: a rejected claim of payment is settled only by the client.
func TestPS16ExternalPaymentConflict(t *testing.T) {
	w := newWorld(t)
	lead, mate, u := w.signUp("lead"), w.signUp("mate"), w.customer(platform.MarketplaceService)
	lead.qualify("LAWYER", "NG")
	_, firm := lead.firm("Careful Chambers")
	lead.join(mate, firm, "FINANCE_APPROVER")
	mandate := lead.engage(u, lead.offer("CONVEYANCING", "NG"), "CONVEYANCING", "NG-LA", nil)
	i := lead.ok("POST", "/mandates/"+mandate+"/invoices", obj{"lines": []obj{{"description": "Agreed work", "component": "MILESTONE", "amount_minor": 5000000}}, "instalments": []obj{{"label": "First", "amount_minor": 2000000, "due_on": w.day(1)}, {"label": "Second", "amount_minor": 3000000, "due_on": w.day(9)}}})["id"].(string)
	d := lead.ok("POST", "/invoices/"+i+"/issue", nil)
	first, second := "/charges/"+charge(d, 0)["id"].(string), "/charges/"+charge(d, 1)["id"].(string)
	claim := obj{"amount_minor": 2000000, "currency": "NGN", "method": "BANK_TRANSFER", "reference": "TRF-9", "paid_on": w.day(0), "media_id": ids.New()}
	record := func(path string) string {
		return "/external-payments/" + lead.ok("POST", path+"/external-payments", claim)["id"].(string)
	}
	yes, no := obj{"version": 1, "approve": true}, obj{"version": 1, "approve": false, "reason": "I sent no such transfer"}

	a := record(first)
	claim["amount_minor"] = 3000000
	lead.refused(409, "DUPLICATE", "POST", second+"/external-payments", claim) // one transfer pays one charge
	lead.stepUp()
	lead.refused(403, "", "POST", a+"/decide", yes) // not the person who recorded it
	u.refused(422, "REASON_REQUIRED", "POST", a+"/confirm", obj{"version": 1, "approve": false})
	u.ok("POST", a+"/confirm", no)
	if n := w.scan(`SELECT count(*)::text FROM notices WHERE account_id=$1 AND title='A payment you recorded was rejected'`, lead.id); n != "1" {
		t.Fatalf("%s notices of the conflict", n)
	}
	claim["amount_minor"], claim["reference"] = 2000000, "TRF-10"
	b := record(first)
	mate.stepUp()
	mate.refused(409, "CLIENT_CONFIRMS", "POST", b+"/decide", yes)
	if s := w.scan(`SELECT state FROM charges WHERE id=$1`, charge(d, 0)["id"]); s != "PROPOSED" {
		t.Fatalf("charge %s during a conflict", s)
	}
	u.ok("POST", b+"/confirm", yes)

	// Without a conflict a second person of the firm may confirm the evidence.
	claim["amount_minor"], claim["reference"] = 3000000, "TRF-11"
	mate.ok("POST", record(second)+"/decide", yes)
	if s := lead.ok("GET", "/invoices/"+i, nil)["state"]; s != "PAID" {
		t.Fatalf("invoice %v", s)
	}
}
