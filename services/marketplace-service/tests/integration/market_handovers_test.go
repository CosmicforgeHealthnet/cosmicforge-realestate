package integration

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// The colleague who began a company's lease leaves. The deal, and what follows
// from it, passes to another person whom the company allows to sign.
func TestCompanyDealPassesToAColleague(t *testing.T) {
	m := newMarket(t)
	ada, ben, cyn, dee := m.named("ada.hand@example.test"), m.named("ben.hand@example.test"), m.named("cyn.hand@example.test"), m.named("dee.hand@example.test")
	d := newDesk(m)
	listing := ids.New()
	d.add(ada, map[string]any{"kind": "agreement", "state": "SENT", "listing_id": listing, "next_actions": []string{"CONFIRM_SIGNATURE"}})
	d.add(ada, map[string]any{"kind": "viewing", "state": "REQUESTED"})
	deal := obj(m.get(ada, "/transactions?family=AGREEMENT", 200).Items()[0])["id"].(string)
	private := obj(m.get(ada, "/transactions?family=VIEWING", 200).Items()[0])["id"].(string)

	group := func(kind string) string {
		return obj(m.do(ada, "POST", "/groups", map[string]any{"kind": kind, "name": "Ada Trading"}, 201).Data()["circle"])["id"].(string)
	}
	id := group("COMPANY")
	join := func(who ids.ID, group, name string, can ...string) string {
		t.Helper()
		invite := m.do(ada, "POST", "/groups/"+group+"/invitations", map[string]any{"name": name, "role": "REPRESENTATIVE", "permissions": can}, 201).Data()
		m.do(who, "POST", "/group-invitations/answer", map[string]any{"token": invite["token"], "accept": true}, 200)
		for _, x := range m.get(who, "/groups/"+group, 200).Data()["members"].([]any) {
			if obj(x)["me"] == true {
				return obj(x)["id"].(string)
			}
		}
		t.Fatal("not joined")
		return ""
	}
	signer, reader := join(ben, id, "Ben", "VIEW", "ACT", "SIGN"), join(cyn, id, "Cyn", "VIEW")
	hand := func(member string, want int) domaintest.Response {
		t.Helper()
		return m.do(ada, "POST", "/groups/"+id+"/handovers", map[string]any{"record_id": deal, "member_id": member, "reason": "I leave the company"}, want)
	}
	hand(signer, 404) // the deal is not the group's yet
	m.do(ada, "POST", "/groups/"+id+"/records", map[string]any{"record_id": deal, "shared": true}, 200)
	hand(reader, 409) // the company does not let Cyn sign
	home := group("HOUSEHOLD")
	m.do(ada, "POST", "/groups/"+home+"/records", map[string]any{"record_id": deal, "shared": true}, 200)
	m.do(ada, "POST", "/groups/"+home+"/handovers", map[string]any{"record_id": deal, "member_id": signer, "reason": "Not a company"}, 409)

	act := func(who ids.ID, want int) {
		t.Helper()
		m.do(who, "POST", "/transactions/"+deal+"/actions", map[string]any{"action": "CONFIRM_SIGNATURE", "version": 1, "statement": "Agreed"}, want)
	}
	offered := hand(signer, 201).Data()
	answer := "/groups/" + id + "/handovers/" + offered["id"].(string) + "/answer"
	act(ben, 403) // nothing changed yet
	m.do(cyn, "POST", answer, map[string]any{"accept": true}, 404)
	if got := m.do(ben, "POST", answer, map[string]any{"accept": true}, 200).Data(); got["state"] != "ACCEPTED" || got["for_me"] != true {
		t.Fatalf("%v", got)
	}
	m.do(ben, "POST", answer, map[string]any{"accept": true}, 404)

	// Ada reads what she did and does nothing more in it. Her own matters stay.
	act(ada, 409)
	if page := m.get(ada, "/transactions/"+deal, 200).Data(); page["handed_over"] != true || len(obj(page["record"])["next_actions"].([]any)) != 0 {
		t.Fatalf("%v", page)
	}
	m.get(ben, "/transactions/"+private, 404)
	m.get(cyn, "/transactions/"+deal, 200)
	families := func(who ids.ID) (out []string) {
		t.Helper()
		for _, x := range m.get(who, "/tasks", 200).Items() {
			out = append(out, obj(x)["family"].(string))
		}
		return out
	}
	if slices.Contains(families(ada), "AGREEMENT") || !slices.Contains(families(ben), "AGREEMENT") {
		t.Fatalf("tasks: %v and %v", families(ada), families(ben))
	}

	// Ben signs. The owner keeps the same customer and learns who signed.
	d.onWrite = func(c domaintest.Call) (int, any) {
		if c.Actor != ada || !strings.Contains(fmt.Sprint(c.Body), "Signed by Person ben.hand") {
			t.Errorf("unexpected %+v", c)
		}
		return 200, map[string]any{"id": ids.New()}
	}
	act(ben, 200)

	// The lease that follows is the company's too, and no longer keeps Ada.
	d.add(ada, map[string]any{"kind": "tenancy", "state": "ACTIVE", "listing_id": listing})
	if _, err := m.RT.Pool.Exec(t.Context(), `UPDATE market_record_sync SET synced_at=now()-interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	m.get(ada, "/transactions?family=TENANCY", 200)
	if list := m.get(ben, "/transactions?family=TENANCY", 200).Items(); len(list) != 1 {
		t.Fatalf("Ben holds %v", list)
	}
	kinds := func(who ids.ID) string {
		return string(m.get(who, "/account-closure-requests", 200).Raw)
	}
	if strings.Contains(kinds(ada), "AGREEMENTS") || !strings.Contains(kinds(ben), "AGREEMENTS") {
		t.Fatalf("obligations %s and %s", kinds(ada), kinds(ben))
	}

	// Ben hands it on. A deal has one holder at a time.
	next := join(dee, id, "Dee", "VIEW", "ACT", "SIGN")
	again := m.do(ben, "POST", "/groups/"+id+"/handovers", map[string]any{"record_id": deal, "member_id": next, "reason": "I move on"}, 201).Data()
	if n := len(m.get(ben, "/groups/"+id+"/handovers", 200).Items()); n != 2 {
		t.Fatalf("%d handovers of the company", n)
	}
	m.get(m.named("stranger.deals@example.test"), "/groups/"+id+"/handovers", 404)
	m.do(dee, "POST", "/groups/"+id+"/handovers/"+again["id"].(string)+"/answer", map[string]any{"accept": true}, 200)
	act(ben, 403)
	if list := m.get(dee, "/transactions", 200).Items(); len(list) != 2 {
		t.Fatalf("Dee holds %v", list)
	}
}
