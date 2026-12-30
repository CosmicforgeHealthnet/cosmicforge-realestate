package integration

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// The rules about purchases are Property Operations' own and are proved in its
// tests; here is what Marketplace adds: who a buyer may name, what is sent, and
// that the customer's transactions follow.
func TestMarketAcquisitionsNameOnlyKnownPeople(t *testing.T) {
	m := newMarket(t)
	ada, ben, cyn := m.named("ada.buys@example.test"), m.named("ben.buys@example.test"), m.named("cyn.buys@example.test")
	d := newDesk(m)
	id := ids.New()
	view := map[string]any{"id": id, "state": "OPEN", "title_state": "PENDING", "facts": map[string]any{"payment": "RECORDED", "possession": "NOT_RECORDED", "registration": "NOT_RECORDED"}, "history": []any{map[string]any{"action": "RECORDED", "to_state": "OPEN"}}, "version": 1}
	var last domaintest.Call
	m.reply = func(c domaintest.Call) (int, any) {
		switch {
		case c.Path == desk+"/purchases":
			if c.Actor != ada {
				return 200, map[string]any{"items": []any{}}
			}
			return 200, map[string]any{"items": []any{view}}
		case c.Path == desk+"/purchases/"+id.String() && c.Method == "GET":
			if c.Actor == cyn {
				return 404, nil
			}
			return 200, view
		case c.Method == "POST":
			last = c
			return 200, view
		}
		return d.answer(c)
	}
	path := "/acquisitions/" + id.String()
	if n := len(m.get(ada, "/acquisitions", 200).Items()); n != 1 || len(m.get(cyn, "/acquisitions", 200).Items()) != 0 {
		t.Fatalf("%d purchases", n)
	}
	m.get(cyn, path, 404)
	if x := m.get(ada, path, 200).Data(); obj(x["facts"])["registration"] != "NOT_RECORDED" || x["title_state"] != "PENDING" {
		t.Fatalf("purchase %v", x)
	}
	if n := len(m.get(ada, path+"/history", 200).Items()); n != 1 {
		t.Fatalf("%d steps", n)
	}

	group := obj(m.do(ada, "POST", "/groups", map[string]any{"kind": "JOINT_BUYERS", "name": "Creek house"}, 201).Data()["circle"])["id"].(string)
	invite := m.do(ada, "POST", "/groups/"+group+"/invitations", map[string]any{"name": "Ben", "role": "JOINT_BUYER", "permissions": []string{"VIEW", "SIGN"}}, 201).Data()
	buyers := func(member any) map[string]any {
		return map[string]any{"version": 1, "group_id": group, "buyers": []any{map[string]any{"kind": "PERSON", "name": "Ada", "share_bps": 6000}, map[string]any{"member_id": member, "kind": "PERSON", "name": "Ben", "share_bps": 4000}}}
	}
	member := obj(m.get(ada, "/groups/"+group, 200).Data()["members"].([]any)[1])["id"]
	m.do(ada, "POST", path+"/buyers", buyers(member), 400) // invited is not joined
	m.do(ben, "POST", "/group-invitations/answer", map[string]any{"token": invite["token"], "accept": true}, 200)
	m.do(cyn, "POST", path+"/buyers", buyers(member), 404)
	m.do(ada, "POST", path+"/buyers", buyers(ids.New()), 400)
	m.do(ada, "POST", path+"/buyers", buyers(member), 200)
	sent := last.Body["buyers"].([]any)
	if last.Path != desk+"/purchases/"+id.String()+"/buyers" || obj(sent[0])["customer_id"] != ada.String() || obj(sent[1])["customer_id"] != ben.String() {
		t.Fatalf("sent %+v", last)
	}

	// A co-buyer answers from their own list, and only for themselves.
	d.add(ben, map[string]any{"kind": "acquisition", "id": id, "state": "INVITED", "next_actions": []string{"CONFIRM_SHARE", "DECLINE_SHARE"}})
	mine := obj(m.get(ben, "/transactions?family=OWNERSHIP", 200).Items()[0])
	m.do(ben, "POST", "/transactions/"+mine["id"].(string)+"/actions", map[string]any{"action": "CONFIRM_SHARE", "version": 1}, 200)
	if last.Path != desk+"/purchases/"+id.String()+"/answer" || last.Body["decision"] != "CONFIRM" || last.Actor != ben {
		t.Fatalf("answer %+v", last)
	}
	m.do(ada, "POST", path+"/reviews", map[string]any{"version": 1, "evidence": []ids.ID{ids.New()}, "ask_to_build": true}, 200)
	if last.Path != desk+"/purchases/"+id.String()+"/review" || last.Body["ask_to_build"] != true {
		t.Fatalf("review %+v", last)
	}
	m.do(ada, "POST", path+"/reviews", map[string]any{"version": 1, "evidence": []ids.ID{}}, 400)
	m.do(ada, "POST", path+"/sharing-consents", map[string]any{"documents": true, "consent_text_version": "2026-12-purchase-sharing"}, 200)
	m.do(ada, "DELETE", path+"/sharing-consents", nil, 200)
	if last.Path != desk+"/purchases/"+id.String()+"/sharing/end" {
		t.Fatalf("end %+v", last)
	}
	m.do(ada, "POST", path+"/disputes", map[string]any{"statement": "I never bought this."}, 200)
	d.down = true
	m.reply = d.answer
	m.get(ada, "/acquisitions", 503)
}
