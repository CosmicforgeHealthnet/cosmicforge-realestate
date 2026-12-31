package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// The buyer follows the building of the flat, asks for compensation for the
// delay, and turns to the platform when the developer refuses.
func TestBuyerFollowsTheBuildAndEscalates(t *testing.T) {
	m := newMarket(t)
	ada, eve := m.named("ada.offplan@example.test"), m.named("eve.offplan@example.test")
	d := newDesk(m)
	flat, remedy, file, picture := ids.New(), ids.New(), ids.New(), ids.New()
	d.add(ada, map[string]any{"id": flat, "kind": "development_allocation", "source_domain": "business-operations", "organisation_id": ids.New(), "state": "CONTRACTED", "title": "Flat 4B"})
	m.reply = func(c domaintest.Call) (int, any) {
		if c.Path == desk+"/deal-files/"+file.String()+"/read" && c.Actor == ada {
			return 200, map[string]any{"media_id": picture}
		}
		if c.Path != desk+"/deals/business-operations/development_allocation/"+flat.String() {
			return d.answer(c)
		}
		return 200, map[string]any{"steps": []any{map[string]any{"part": "CONSTRUCTION", "id": ids.New(), "kind": "ROOFING", "title": "Roof", "state": "DELAYED", "updated_at": time.Now()}},
			"delay": map[string]any{"late_days": 100}, "files": []any{map[string]any{"id": file, "category": "PROGRESS", "title": "Roof photographs"}}, "owner_data_room_id": nil}
	}
	record := obj(m.get(ada, "/transactions", 200).Items()[0])["id"].(string)
	v := m.get(ada, "/transactions/"+record+"/progress", 200).Data()
	if obj(v["delay"])["late_days"].(float64) != 100 || len(v["files"].([]any)) != 1 {
		t.Fatalf("progress %v", v)
	}
	m.get(eve, "/transactions/"+record+"/progress", 404)
	m.get(ada, "/transactions/"+record+"/files/"+ids.New().String()+"/link", 404)
	m.get(eve, "/transactions/"+record+"/files/"+file.String()+"/link", 404)
	m.get(ada, "/transactions/"+record+"/files/"+file.String()+"/link", 200)
	opened := m.Media.Calls()[len(m.Media.Calls())-1]
	if mark, _ := opened.Body["mark"].(string); !strings.HasSuffix(opened.Path, picture.String()+"/download-url") || !strings.HasPrefix(mark, "Shared copy ") {
		t.Fatalf("opened %+v", opened)
	}

	one := map[string]any{"id": remedy, "source_domain": "business-operations", "kind": "development_allocation", "record_id": flat, "reason": "DELAY", "wanted": "COMPENSATION", "state": "ASKED", "facts": map[string]any{}, "facts_support_it": true, "version": 1}
	d.onWrite = func(c domaintest.Call) (int, any) {
		switch c.Path {
		case desk + "/remedies":
			return 201, one
		case desk + "/remedies/" + remedy.String() + "/steps":
			d.change(ada, remedy, map[string]any{"state": "ESCALATED", "next_actions": []string{}})
			return 200, one
		}
		return 404, nil
	}
	ask := map[string]any{"record_id": record, "reason": "DELAY", "wanted": "COMPENSATION", "statement": "The flat is a hundred days late."}
	m.do(eve, "POST", "/remedies", ask, 404)
	if v = m.do(ada, "POST", "/remedies", ask, 201).Data(); v["record_id"] != record {
		t.Fatalf("remedy %v", v)
	}
	d.add(ada, map[string]any{"id": remedy, "kind": "remedy", "source_domain": "business-operations", "organisation_id": ids.New(), "state": "REFUSED", "title": "Flat 4B", "next_actions": []string{"ESCALATE", "WITHDRAW"}, "version": 2})
	var row map[string]any
	for _, x := range m.get(ada, "/transactions?family=REMEDY", 200).Items() {
		row = obj(x)
	}
	m.do(ada, "POST", "/transactions/"+row["id"].(string)+"/actions", map[string]any{"version": row["version"], "action": "ESCALATE", "statement": "They refused without a reason."}, 200)
	found := false
	for _, x := range m.get(ada, "/cases", 200).Items() {
		found = found || obj(x)["area"] == "DISPUTE"
	}
	if !found {
		t.Fatal("nobody at the platform looks at it")
	}
}

func TestSomebodyKnowsAboutAVisit(t *testing.T) {
	m := newMarket(t)
	ada, eve := m.named("ada.visit@example.test"), m.named("eve.visit@example.test")
	d := newDesk(m)
	visit := ids.New()
	now := time.Now()
	d.add(ada, map[string]any{"id": visit, "kind": "viewing", "state": "CONFIRMED", "title": "3 Palm Road", "starts_at": now.Add(time.Hour), "ends_at": now.Add(2 * time.Hour)})
	record := obj(m.get(ada, "/transactions", 200).Items()[0])["id"]
	in := map[string]any{"record_id": record, "contact_name": "Bola", "safe_by": now.Add(3 * time.Hour)}
	m.do(eve, "POST", "/safety-shares", in, 404)
	v := m.do(ada, "POST", "/safety-shares", in, 200).Data()
	token, id := v["token"], obj(v["share"])["id"].(string)
	m.do(ids.Nil, "POST", "/safety-shares/open", map[string]any{"token": "wrong-token-wrong-token"}, 404)
	if seen := m.do(ids.Nil, "POST", "/safety-shares/open", map[string]any{"token": token}, 200).Data(); seen["title"] != "3 Palm Road" || seen["state"] != "WATCHING" {
		t.Fatalf("visit %v", seen)
	}
	if _, err := m.RT.Pool.Exec(t.Context(), `UPDATE market_safety_shares SET safe_by=now()-interval '1 minute' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := m.service.SweepSafety(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	alerts := 0
	for _, x := range m.get(ada, "/alerts", 200).Items() {
		if obj(x)["kind"] == "SAFETY_CHECK" {
			alerts++
		}
	}
	if alerts != 1 {
		t.Fatalf("%d questions", alerts)
	}
	if seen := m.do(ids.Nil, "POST", "/safety-shares/open", map[string]any{"token": token}, 200).Data(); seen["state"] != "OVERDUE" || seen["advice"] == "" {
		t.Fatalf("visit %v", seen)
	}
	m.do(eve, "POST", "/safety-shares/"+id+"/state", map[string]any{"state": "SAFE"}, 404)
	m.do(ada, "POST", "/safety-shares/"+id+"/state", map[string]any{"state": "HELP"}, 200)
	if list := m.get(ada, "/cases", 200).Items(); len(list) != 1 || obj(list[0])["category"] != "EMERGENCY" {
		t.Fatalf("cases %v", list)
	}
	m.do(ada, "POST", "/safety-shares/"+id+"/state", map[string]any{"state": "WITHDRAWN"}, 200)
	m.do(ids.Nil, "POST", "/safety-shares/open", map[string]any{"token": token}, 404)
}
