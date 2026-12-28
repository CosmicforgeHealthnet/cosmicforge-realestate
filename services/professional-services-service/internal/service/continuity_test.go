package service

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// PS-J44 and PS-J45.
func TestPS20AccessibleAssistedClosure(t *testing.T) {
	w := newWorld(t)
	p, u, m := w.solo("sole", "SURVEYOR", "LAND_SURVEY")
	h, other := w.signUp("helper"), w.signUp("other")
	home := w.scan(`SELECT id::text FROM workspaces WHERE account_id=$1`, p.id)

	// Help is invited with a second look, accepted by the named person and
	// always done under the helper's own name.
	in := obj{"email": h.email, "purpose": "Types for me after an injury", "days": 30}
	p.stepUp()
	p.refused(422, "SELF_ASSISTANCE", "POST", "/assistants", obj{"email": p.email, "purpose": "Types for me after an injury", "days": 30})
	a := p.ok("POST", "/assistants", in)
	p.refused(409, "DUPLICATE", "POST", "/assistants", in)
	other.refused(404, "INVITATION_NOT_FOUND", "POST", "/assistance/"+a["id"].(string)+"/accept", nil)
	h.ok("POST", "/assistance/"+a["id"].(string)+"/accept", nil)
	mineBefore := w.scan(`SELECT id::text FROM workspaces WHERE account_id=$1`, h.id)
	if n := w.scan(`SELECT count(*)::text FROM workspace_memberships WHERE account_id=$1 AND state='ACTIVE'`, h.id); n != "2" || mineBefore == home {
		t.Fatalf("%s memberships", n)
	}
	h.refused(404, "MANDATE_NOT_FOUND", "GET", "/mandates/"+m, nil) // still in their own workspace
	h.use(home)
	h.refused(404, "MANDATE_NOT_FOUND", "GET", "/mandates/"+m, nil) // no assignment yet
	p.ok("POST", "/mandates/"+m+"/members", obj{"account_id": h.id, "role": "OBSERVER"})
	h.ok("GET", "/mandates/"+m, nil)
	h.stepUp()
	h.refused(409, "PERSONAL_WORKSPACE_ONLY", "POST", "/assistants", in)
	draft := p.final(m, "GENERAL_REPORT", nil)
	sign := obj{"manifest_digest": draft["manifest_digest"], "discipline": "LAND_SURVEY"}
	for path, body := range map[string]obj{"/reports/" + draft["id"].(string) + "/sign": sign, "/mandates/" + m + "/accept": {"terms_digest": "x"}, "/mandates/" + m + "/end": {"outcome": "COMPLETED", "reason": "Finished"}} {
		h.refused(403, "PERMISSION_DENIED", "POST", path, body)
	}

	// An offline draft sent twice is stored once, and the app can ask.
	ref, lost := ids.New(), ids.New()
	task := obj{"title": "Print the beacon list", "priority": "NORMAL", "client_ref": ref}
	first, second := h.ok("POST", "/tasks", task), h.ok("POST", "/tasks", task)
	if first["id"] != second["id"] || w.scan(`SELECT created_by::text FROM tasks WHERE id=$1`, first["id"]) != h.id.String() {
		t.Fatal("an offline draft was stored twice or under another name")
	}
	sync := h.ok("POST", "/sync/status", obj{"items": []obj{{"kind": "TASK", "client_ref": ref}, {"kind": "WORK_ENTRY", "client_ref": lost}, {"kind": "CASE_RECORD", "client_ref": lost}}})
	l := items(sync)
	if l[0].(map[string]any)["state"] != "STORED" || l[0].(map[string]any)["id"] != first["id"] || l[1].(map[string]any)["state"] != "NOT_RECEIVED" {
		t.Fatalf("sync %v", l)
	}
	if x := items(p.ok("POST", "/sync/status", obj{"items": []obj{{"kind": "TASK", "client_ref": ref}}})); x[0].(map[string]any)["state"] != "NOT_RECEIVED" {
		t.Fatal("another person's draft was shown")
	}
	h.ok("PUT", "/tasks/"+first["id"].(string), obj{"version": first["version"], "title": "Print the list twice", "priority": "HIGH"})
	h.refused(409, "", "PUT", "/tasks/"+first["id"].(string), obj{"version": first["version"], "title": "An old edit", "priority": "LOW"})

	// Ending the help ends access at once.
	p.ok("POST", "/assistants/"+a["id"].(string)+"/end", nil)
	h.refused(403, "WORKSPACE_ACCESS_REVOKED", "GET", "/mandates/"+m, nil)

	// Everybody can read out their own data and nobody else's.
	report := p.sign(draft, "LAND_SURVEY")
	report = p.ok("POST", "/reports/"+report["id"].(string)+"/deliver", nil)
	for _, s := range []string{"ACCOUNT", "PREFERENCES", "CREDENTIALS", "MEMBERSHIPS", "SECURITY", "NOTICES", "NOTES", "WORK_ENTRIES"} {
		p.ok("GET", "/account/data/"+s, nil)
	}
	p.refused(404, "SECTION_NOT_FOUND", "GET", "/account/data/SESSIONS", nil)
	stranger := w.customer(u.service)
	for _, s := range []string{"REQUESTS", "MANDATES", "REPORTS", "DOCUMENTS", "CHARGES", "COMPLAINTS", "REVIEWS"} {
		if n := len(u.ok("GET", "/my-data/"+s, nil)["rows"].([]any)); (s == "REQUESTS" || s == "MANDATES" || s == "REPORTS") != (n == 1) {
			t.Fatalf("client %s: %d rows", s, n)
		}
		if n := len(stranger.ok("GET", "/my-data/"+s, nil)["rows"].([]any)); n != 0 {
			t.Fatalf("a stranger read %d rows of %s", n, s)
		}
	}
	p.stepUp()
	x := p.ok("POST", "/exports", obj{"purpose": "My yearly archive"})
	for _, s := range x["sections"].([]any) {
		p.ok("GET", "/exports/"+x["id"].(string)+"/"+s.(string), nil)
	}
	if len(x["sections"].([]any)) != 12 {
		t.Fatalf("sections %v", x["sections"])
	}
	other.refused(404, "EXPORT_NOT_FOUND", "GET", "/exports/"+x["id"].(string)+"/CLIENTS", nil)
	w.now += 25 * time.Hour
	w.session(p)
	p.refused(404, "EXPORT_NOT_FOUND", "GET", "/exports/"+x["id"].(string)+"/CLIENTS", nil)

	// Closing says exactly what is open, and then keeps the signed report.
	c := p.ok("GET", "/account/closure", nil)
	if c["ready"] != false || len(c["blockers"].([]any)) != 1 {
		t.Fatalf("closure %v", c)
	}
	p.stepUp()
	p.refused(409, "OPEN_OBLIGATIONS", "POST", "/account/close", obj{"reason": "I retire."})
	p.ok("POST", "/mandates/"+m+"/end", obj{"outcome": "COMPLETED", "reason": "The report is delivered."})
	complaint := u.ok("POST", "/mandates/"+m+"/complaints", obj{"kind": "SERVICE", "statement": "One beacon is missing on the plan.", "wanted": "A corrected plan"})
	if c = p.ok("GET", "/account/closure", nil); len(c["blockers"].([]any)) != 2 {
		t.Fatalf("closure with a complaint %v", c)
	}
	u.ok("POST", "/complaints/"+complaint["id"].(string)+"/settle", obj{"version": complaint["version"], "action": "WITHDRAW"})
	if s := w.scan(`SELECT state FROM legal_holds WHERE mandate_id=$1`, m); s != "RELEASED" {
		t.Fatalf("hold %s after the complaint was withdrawn", s)
	}
	p.ok("POST", "/me/preferences", obj{"version": 0, "phone": "+2348000000000", "push": true, "email": true})
	if c = p.ok("GET", "/account/closure", nil); c["ready"] != true {
		t.Fatalf("closure %v", c)
	}
	p.ok("POST", "/account/close", obj{"reason": "I retire."})
	want(t, p.do("GET", "/account/closure", nil), 403, "PERMISSION_DENIED")
	if n := w.scan(`SELECT count(*)::text FROM account_preferences WHERE account_id=$1`, p.id); n != "0" {
		t.Fatal("contact details were kept")
	}
	if d := u.ok("GET", "/reports/"+report["id"].(string), nil); d["state"] != "SIGNED" {
		t.Fatalf("report after closing %v", d["state"])
	}

	// A firm keeps its records when the lead closes their own account, and
	// the mandate waits for a new lead.
	lead, mate, buyer, fm := w.firmMandate("BUILDING_INSPECTION", "INSPECTOR")
	mate.refused(403, "PERMISSION_DENIED", "GET", "/firm/closure", nil)
	if c = lead.ok("GET", "/firm/closure", nil); c["ready"] != false {
		t.Fatal("a firm with an open mandate may close")
	}
	mate.clearFor(w, buyer, fm)
	lead.ok("POST", "/mandates/"+fm+"/members", obj{"account_id": mate.id, "role": "LEAD"})
	mate.stepUp()
	mate.ok("POST", "/account/close", obj{"reason": "I leave the profession."})
	if s := w.scan(`SELECT state FROM mandates WHERE id=$1`, fm); s != "PAUSED" {
		t.Fatalf("mandate %s after its lead left", s)
	}
	if s := w.scan(`SELECT string_agg(DISTINCT state,',') FROM workspace_memberships WHERE account_id=$1`, mate.id); s != "LEFT" {
		t.Fatalf("memberships %s", s)
	}

	// Help that runs out ends by itself.
	w.session(other)
	w.session(h)
	other.stepUp()
	b := other.ok("POST", "/assistants", obj{"email": h.email, "purpose": "Keeps my calendar", "days": 1})
	h.ok("POST", "/assistance/"+b["id"].(string)+"/accept", nil)
	w.now += 26 * time.Hour
	w.sweep()
	if s := w.scan(`SELECT a.state||'/'||m.state FROM assistants a JOIN workspace_memberships m ON m.workspace_id=a.workspace_id AND m.account_id=a.assistant_id WHERE a.id=$1`, b["id"]); !strings.HasPrefix(s, "EXPIRED/REVOKED") {
		t.Fatalf("expired help %s", s)
	}
}
