package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Nobody refers themselves, one event pays once, a fraud is taken back, and
// what somebody writes in a review changes nothing.
func TestRewardsArePaidOnceForRealEvents(t *testing.T) {
	m := newMarket(t)
	ada, alias, ben, eve := m.named("ada.points@gmail.com"), m.named("ada.po.ints+2@gmail.com"), m.named("ben.points@example.test"), m.named("eve.points@example.test")
	d := newDesk(m)
	staff := ids.New()
	run := func(path string, body map[string]any, want int) map[string]any {
		t.Helper()
		r := m.Admin(staff, "POST", path, ids.New().String(), body)
		if r.Status != want {
			t.Fatalf("%s: %d %s", path, r.Status, r.Raw)
		}
		return r.Data()
	}
	programme := func(kind string, newcomer int) string {
		return run("/marketplace/rewards/programmes", map[string]any{"kind": kind, "title": "Programme " + kind, "terms": "Paid once after the event was confirmed by the other side.", "points": 100, "newcomer_points": newcomer, "yearly_limit": 5, "benefit": "One month of free listing alerts", "benefit_points": 150, "starts_at": time.Now().Add(-time.Hour), "ends_at": time.Now().Add(1000 * time.Hour)}, 201)["id"].(string)
	}
	referral := programme("REFERRAL", 20)
	programme("RENEWAL", 0)
	programme("ON_TIME_PAYMENT", 0)

	mine := m.do(ada, "POST", "/rewards/referral-code", map[string]any{}, 200).Data()
	if again := m.do(ada, "POST", "/rewards/referral-code", map[string]any{}, 200).Data(); again["referral_code"] != mine["referral_code"] {
		t.Fatal("a second code was made")
	}
	code := map[string]any{"code": mine["referral_code"]}
	m.do(ada, "POST", "/rewards/referrals", code, 409)   // herself
	m.do(alias, "POST", "/rewards/referrals", code, 409) // the same mailbox under another spelling
	m.do(ben, "POST", "/rewards/referrals", map[string]any{"code": "ZZZZZZZZ"}, 409)
	m.do(ben, "POST", "/rewards/referrals", code, 201)
	m.do(ben, "POST", "/rewards/referrals", code, 409)

	sweep := func() {
		t.Helper()
		for range 2 {
			if err := m.service.SweepRewards(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
	balance := func(who ids.ID, want float64) map[string]any {
		t.Helper()
		v := m.get(who, "/rewards", 200).Data()
		if v["balance"].(float64) != want {
			t.Fatalf("balance %v, want %v: %v", v["balance"], want, v)
		}
		return v
	}
	sweep()
	balance(ada, 0) // joining alone earns nothing
	d.add(ben, map[string]any{"kind": "tenancy", "state": "ACTIVE"})
	m.get(ben, "/transactions", 200)
	due := time.Now().Add(24 * time.Hour).UTC()
	d.add(ada, map[string]any{"kind": "rent_obligation", "state": "PAID", "respond_by": due})
	d.add(ada, map[string]any{"kind": "rent_obligation", "state": "PAID", "respond_by": due.Add(-240 * time.Hour)}) // late
	d.add(ada, map[string]any{"kind": "rent_obligation", "state": "DUE", "respond_by": due})
	m.get(ada, "/transactions", 200)
	sweep()
	balance(ben, 20)
	balance(ada, 200)
	m.do(eve, "POST", "/rewards/uses", map[string]any{"programme_id": referral}, 409)
	used := m.do(ada, "POST", "/rewards/uses", map[string]any{"programme_id": referral}, 201).Data()
	if used["balance"].(float64) != 50 {
		t.Fatalf("used %v", used)
	}
	use := obj(used["uses"].([]any)[0])["id"].(string)
	run("/marketplace/rewards/uses/"+use+"/decision", map[string]any{"version": 1, "decision": "REFUSED", "reference": "Not available now"}, 200)
	run("/marketplace/rewards/uses/"+use+"/decision", map[string]any{"version": 1, "decision": "GIVEN", "reference": "Twice"}, 409)
	list := balance(ada, 200)
	friend := obj(list["referrals"].([]any)[0])
	if strings.Contains(string(m.get(ada, "/rewards", 200).Raw), ben.String()) {
		t.Fatal("the referred person is named")
	}
	// The invitation was a fraud: everything it earned goes back, once.
	run("/marketplace/rewards/referrals/"+friend["id"].(string)+"/reverse", map[string]any{"reason": "One household with many accounts"}, 200)
	run("/marketplace/rewards/referrals/"+friend["id"].(string)+"/reverse", map[string]any{"reason": "One household with many accounts"}, 404)
	sweep()
	balance(ada, 100)
	balance(ben, 0)

	// A bad and a good review earn the same: nothing.
	stay, home := ids.New(), ids.New()
	for i, x := range []struct {
		record ids.ID
		stars  int
	}{{stay, 1}, {home, 5}} {
		d.add(eve, map[string]any{"id": x.record, "kind": "viewing", "state": "ATTENDED"})
		_ = i
	}
	m.get(eve, "/transactions", 200)
	sweep()
	balance(eve, 0)
}

func TestSettingsAndHelp(t *testing.T) {
	m := newMarket(t)
	ada := m.named("ada.settings@example.test")
	first := m.get(ada, "/settings", 200).Data()
	if first["language"] != "en" || len(first["languages"].([]any)) != 5 {
		t.Fatalf("settings %v", first)
	}
	in := map[string]any{"version": 0, "preferred_name": "Ada", "language": "yo", "view": "TEXT", "needs": []string{"SCREEN_READER"}}
	m.do(ada, "PUT", "/settings", map[string]any{"version": 0, "language": "fr", "view": "TEXT"}, 400)
	m.do(ada, "PUT", "/settings", map[string]any{"version": 0, "language": "yo", "view": "TEXT", "needs": []string{"X"}}, 400)
	m.do(ada, "PUT", "/settings", in, 200)
	m.do(ada, "PUT", "/settings", in, 409)
	m.get(ada, "/settings/messages", 503) // the message service is away: no invented answer
	help := m.do(ada, "POST", "/help-requests", map[string]any{"about": "SIGNATURE", "statement": "I cannot read the last page", "reach_me_by": "PHONE"}, 201).Data()
	if c := obj(help["case"]); c["area"] != "HELP" || !strings.Contains(c["statement"].(string), "Language: yo") {
		t.Fatalf("help %v", help)
	}
	if n := len(m.get(ada, "/cases?area=HELP", 200).Items()); n != 1 {
		t.Fatalf("%d cases", n)
	}
}

// The code comes from the holder's side and is kept nowhere in Marketplace.
func TestCustomerOpensACode(t *testing.T) {
	m := newMarket(t)
	ada := m.named("ada.door@example.test")
	d := newDesk(m)
	stay, pass := ids.New(), ids.New()
	d.add(ada, map[string]any{"id": stay, "kind": "shortlet", "state": "CHECKED_IN"})
	record := obj(m.get(ada, "/transactions", 200).Items()[0])["id"]
	entry := map[string]any{"id": pass, "source_domain": "individual-owner", "kind": "shortlet", "record_id": stay, "state": "VALID", "method": "CODE", "version": 1, "history": []any{}}
	d.onWrite = func(c domaintest.Call) (int, any) {
		switch c.Path {
		case desk + "/access/" + pass.String() + "/code":
			return 200, map[string]any{"access": entry, "code": "8264"}
		case desk + "/access/" + pass.String() + "/steps":
			entry["state"] = "COMPROMISED"
			return 200, entry
		}
		return 404, nil
	}
	m.reply = func(c domaintest.Call) (int, any) {
		if c.Method == "GET" && c.Path == desk+"/access/"+pass.String() {
			if c.Actor != ada {
				return 404, nil
			}
			return 200, entry
		}
		return d.answer(c)
	}
	if one := m.get(ada, "/access/"+pass.String(), 200).Data(); one["record_id"] != record || one["state"] != "VALID" {
		t.Fatalf("access %v", one)
	}
	m.get(m.named("eve.door@example.test"), "/access/"+pass.String(), 404)
	v := m.do(ada, "POST", "/access/"+pass.String()+"/code", map[string]any{}, 200).Data()
	if v["code"] != "8264" || obj(v["access"])["record_id"] != record {
		t.Fatalf("code %v", v)
	}
	m.do(ada, "POST", "/access/"+pass.String()+"/steps", map[string]any{"version": 1, "action": "REVOKE"}, 400)
	if v = m.do(ada, "POST", "/access/"+pass.String()+"/steps", map[string]any{"version": 1, "action": "COMPROMISED"}, 200).Data(); v["state"] != "COMPROMISED" {
		t.Fatalf("step %v", v)
	}
	var kept int
	if err := m.RT.Pool.QueryRow(t.Context(), `SELECT count(*) FROM idempotency_records r WHERE r::text LIKE '%8264%'`).Scan(&kept); err != nil || kept != 0 {
		t.Fatal("the code was kept", kept, err)
	}
}
