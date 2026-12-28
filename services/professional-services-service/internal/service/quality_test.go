package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func stars(n int, more obj) obj {
	m := obj{"communication": n, "timeliness": n, "clarity": n, "professionalism": n, "quality": n, "comment": "Explained everything before I signed.", "show_comment": true}
	for k, v := range more {
		m[k] = v
	}
	return m
}

// admin acts through Admin, which names the administrator who decided.
func (w *world) admin(who ids.ID, method, path string, body any) domaintest.Response {
	w.mu.Lock()
	w.seq++
	n := w.seq
	w.mu.Unlock()
	return w.ServiceAs(platform.AdminService, serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: who}, method, path, "admin-step-"+itoa(n), body)
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func ruling(kind string, x map[string]any, outcome, ref string) obj {
	return obj{"subject_type": kind, "subject_id": x["id"], "subject_version": x["version"], "outcome": outcome, "reason": "Decided after reading both statements in full.", "decision_reference": ref}
}

// PS-J41, and the restriction and appeal of PS-J43.
func TestPS17ReputationComplaintsAndRestriction(t *testing.T) {
	w := newWorld(t)
	lead, mate, u, m := w.firmMandate("TITLE_SEARCH", "LAWYER")
	fake := w.customer(platform.MarketplaceService)
	practice := w.scan(`SELECT workspace_id::text FROM mandates WHERE id=$1`, m)
	review := "/mandates/" + m + "/review"
	doc := lead.file(m, "OWNERSHIP", obj{"client_visible": true})
	secret := lead.file(m, "OWNERSHIP", obj{"confidentiality": "PRIVILEGED"})
	u.refused(409, "NOT_ELIGIBLE_TO_REVIEW", "POST", review, stars(5, nil))
	fake.refused(404, "MANDATE_NOT_FOUND", "POST", review, stars(1, nil))

	// A complaint keeps the records and must be answered by somebody else.
	fake.refused(404, "MANDATE_NOT_FOUND", "POST", "/mandates/"+m+"/complaints", obj{"kind": "DELAY", "statement": "I was never a client of this firm.", "wanted": "Money back"})
	c := u.ok("POST", "/mandates/"+m+"/complaints", obj{"kind": "DELAY", "statement": "The search took three weeks longer than agreed.", "wanted": "A lower fee", "evidence_ids": []string{doc}})
	cid := "/complaints/" + c["id"].(string)
	u.refused(409, "DUPLICATE", "POST", "/mandates/"+m+"/complaints", obj{"kind": "DELAY", "statement": "The search took three weeks longer than agreed.", "wanted": "A lower fee"})
	if n := w.scan(`SELECT count(*)::text FROM legal_holds WHERE mandate_id=$1 AND state='ACTIVE'`, m); n != "1" {
		t.Fatalf("holds %s", n)
	}
	u.refused(409, "ANSWER_PENDING", "POST", cid+"/settle", obj{"version": c["version"], "action": "ESCALATE"})
	answer := obj{"version": c["version"], "response": "The registry was closed for two of the three weeks.", "proposal": "Ten percent off the final part"}
	mate.refused(403, "PERMISSION_DENIED", "POST", cid+"/respond", answer)
	c = lead.ok("POST", cid+"/respond", answer) // the only person with authority may answer
	fake.refused(404, "COMPLAINT_NOT_FOUND", "POST", cid+"/settle", obj{"version": c["version"], "action": "ACCEPT"})
	c = u.ok("POST", cid+"/settle", obj{"version": c["version"], "action": "ESCALATE", "note": "The registry was open."})
	lead.refused(409, "OPEN_OBLIGATIONS", "POST", "/firm/close", obj{"reason": "We are closing the practice."})

	judge := ids.New()
	d := ruling("COMPLAINT", c, "UPHELD", "complaint-1")
	want(t, w.Service(platform.AdminService, ids.Nil, "POST", "/professionals/quality/decisions", "nameless-1", d), 403, "ADMINISTRATOR_REQUIRED")
	want(t, w.Service(platform.MarketplaceService, ids.Nil, "POST", "/professionals/quality/decisions", "wrong-caller", d), 403, "")
	stale := ruling("COMPLAINT", c, "UPHELD", "complaint-1")
	stale["subject_version"] = 1
	want(t, w.admin(judge, "POST", "/professionals/quality/decisions", stale), 409, "")
	referral := ruling("COMPLAINT", c, "REFERRED", "referral-1")
	want(t, w.admin(judge, "POST", "/professionals/quality/decisions", referral), 422, "REGULATOR_REQUIRED")
	referral["regulator"], referral["regulator_reference"] = "Legal Practitioners Disciplinary Committee", "LPDC/22"
	want(t, w.admin(judge, "POST", "/professionals/quality/decisions", referral), 201, "")
	want(t, w.admin(judge, "POST", "/professionals/quality/decisions", d), 201, "")
	want(t, w.admin(judge, "POST", "/professionals/quality/decisions", d), 409, "")
	if n := w.scan(`SELECT upheld_complaints::text FROM reputations WHERE workspace_id=$1`, practice); n != "1" {
		t.Fatalf("upheld %s", n)
	}
	// One appeal, and the first decision stays in the history.
	objection := obj{"reason": "NEW_EVIDENCE", "statement": "The registry confirmed its closure in writing."}
	u.refused(409, "NOTHING_TO_APPEAL", "POST", cid+"/appeal", objection)
	a := lead.ok("POST", cid+"/appeal", objection)
	want(t, w.admin(judge, "POST", "/professionals/quality/decisions", ruling("CHALLENGE", a, "UPHELD", "appeal-1")), 201, "")
	lead.refused(409, "NOTHING_TO_APPEAL", "POST", cid+"/appeal", objection)
	if s := w.scan(`SELECT state||(SELECT count(*) FROM quality_decisions) FROM complaints WHERE id=$1`, c["id"]); s != "DISMISSED3" {
		t.Fatalf("after appeal %s", s)
	}
	if n := w.scan(`SELECT upheld_complaints::text FROM reputations WHERE workspace_id=$1`, practice); n != "0" {
		t.Fatalf("upheld after appeal %s", n)
	}

	// Work, end, review: one review with versions.
	report := lead.issue(m, "GENERAL_REPORT", "TITLE_SEARCH", nil)
	u.ok("POST", "/mandates/"+m+"/terminate", obj{"reason": "I choose another firm."})
	u.refused(400, "INVALID_REQUEST", "POST", review, stars(6, nil))
	u.ok("POST", review, stars(2, nil))
	r := u.ok("POST", review, stars(1, obj{"comment": "Late, and nobody called me back."}))
	if r["revision"] != 2.0 || w.scan(`SELECT count(*)::text FROM review_versions WHERE review_id=$1`, r["id"]) != "2" {
		t.Fatalf("review %v", r)
	}
	public := func() []any {
		return items(w.public("GET", "/directory/practices/"+practice+"/reviews", nil).Data())
	}
	l := public()
	if len(l) != 1 {
		t.Fatalf("public reviews %v", l)
	}
	if raw, _ := json.Marshal(l); strings.Contains(string(raw), m) || strings.Contains(string(raw), u.id.String()) || !strings.Contains(string(raw), "nobody called") {
		t.Fatalf("public review %s", raw)
	}
	lead.ok("POST", "/reviews/"+r["id"].(string)+"/reply", obj{"text": "We are sorry that we did not call."})
	lead.refused(409, "ALREADY_ANSWERED", "POST", "/reviews/"+r["id"].(string)+"/reply", obj{"text": "One more thing."})
	// A challenge does not hide an unwelcome review; only a decision does.
	x := lead.ok("POST", "/reviews/"+r["id"].(string)+"/challenge", obj{"reason": "FACTUALLY_WRONG", "statement": "We called the client twice in May."})
	if len(public()) != 1 {
		t.Fatal("a challenge hid a review")
	}
	want(t, w.admin(judge, "POST", "/professionals/quality/decisions", ruling("CHALLENGE", x, "UPHELD", "review-1")), 201, "")
	if len(public()) != 0 || w.scan(`SELECT rating_count::text FROM reputations WHERE workspace_id=$1`, practice) != "0" {
		t.Fatal("a hidden review is public or counted")
	}
	u.refused(409, "REVIEW_HIDDEN", "POST", review, stars(1, nil))
	y := u.ok("POST", review+"/object", obj{"reason": "WRONG_DECISION", "statement": "The calls were about another matter."})
	want(t, w.admin(judge, "POST", "/professionals/quality/decisions", ruling("CHALLENGE", y, "UPHELD", "review-2")), 201, "")
	if s := w.scan(`SELECT rating_count||':'||rating_sum FROM reputations WHERE workspace_id=$1`, practice); len(public()) != 1 || s != "1:5" {
		t.Fatalf("restored %s", s)
	}

	// A replacement receives exactly what the client chose.
	next := w.signUp("successor")
	next.qualify("LAWYER", "NG")
	off := next.offer("TITLE_SEARCH", "NG")
	m2 := next.engage(u, off, "TITLE_SEARCH", "NG-LA", obj{"property_ref": ids.New()})
	prior := "/mandates/" + m2 + "/prior-reports/" + report["id"].(string)
	next.refused(404, "REPORT_NOT_FOUND", "GET", prior, nil)
	hand := func(e ...string) obj {
		return obj{"to_mandate": m2, "reason": "The new firm continues", "evidence_ids": e, "report_ids": []any{report["id"]}}
	}
	fake.refused(404, "MANDATE_NOT_FOUND", "POST", "/mandates/"+m+"/handover", hand(doc))
	u.refused(404, "DOCUMENT_NOT_FOUND", "POST", "/mandates/"+m+"/handover", hand(secret))
	u.ok("POST", "/mandates/"+m+"/handover", hand(doc))
	old := next.ok("GET", prior, nil)
	if old["signatures"].([]any)[0].(map[string]any)["account_id"] != lead.id.String() || w.scan(`SELECT workspace_id::text FROM reports WHERE id=$1`, report["id"]) != practice {
		t.Fatalf("authorship changed: %v", old["signatures"])
	}
	next.refused(404, "REPORT_NOT_FOUND", "POST", "/reports/"+report["id"].(string)+"/withdraw", obj{"reason": "I do not agree with it"})
	if n := len(items(next.ok("GET", "/mandates/"+m2+"/evidence", nil))); n != 1 {
		t.Fatalf("handed over %d documents", n)
	}

	// A restriction hides the listing and stops new work; history stays.
	want(t, w.public("GET", "/directory/"+off, nil), 200, "")
	want(t, w.Service(platform.AdminService, ids.Nil, "POST", "/professionals/restrictions", "restrict-next", obj{"scope": "ACCOUNT", "target_id": next.id, "effect": "NO_NEW_WORK", "reason_code": "REGULATOR_NOTICE", "reason": "Regulator notice", "decision_reference": "case-17", "decision_version": 1}), 201, "")
	want(t, w.public("GET", "/directory/"+off, nil), 404, "")
	if res := u.do("POST", "/requests", func() obj {
		b := work("TITLE_SEARCH", "NG-LA", "BUYER", obj{"offering_id": off, "requester_name": "Chidi Buyer", "origin_type": "PROPERTY_ENQUIRY", "origin_id": ids.New()})
		return b
	}()); res.Status < 400 {
		t.Fatal("restricted practice took new work")
	}
	next.ok("GET", prior, nil)
	if f := lead.ok("GET", "/performance", nil); f["complaints"] != 1.0 || f["complaints_upheld"] != 0.0 || f["review_count"] != 1.0 || f["average_rating"] != 1.0 || f["reports_signed"] != 1.0 || f["source"] == "" {
		t.Fatalf("performance %v", f)
	}
}

// PS-J43: protected reports, private notes and refused decisions.
func TestPS19PrivacyDisputeAndFraudControls(t *testing.T) {
	w := newWorld(t)
	p, u, m := w.solo("lawyer", "LAWYER", "TITLE_SEARCH")
	other, _, _ := w.solo("other", "LAWYER", "TITLE_SEARCH")
	note := p.ok("POST", "/mandates/"+m+"/notes", obj{"body": "Privileged strategy about the vendor.", "privileged": true})
	if n := len(items(other.ok("GET", "/mandates/"+m+"/notes", nil))); n != 0 {
		t.Fatal("a private note reached another practice")
	}
	other.refused(404, "MANDATE_NOT_FOUND", "POST", "/mandates/"+m+"/notes", obj{"body": "I was never on this mandate.", "privileged": true})
	if raw := string(u.do("GET", "/mandates/"+m, nil).Raw); strings.Contains(raw, "Privileged strategy") || note["id"] == nil {
		t.Fatal("a private note reached the client")
	}
	report := p.issue(m, "GENERAL_REPORT", "TITLE_SEARCH", nil)

	in := obj{"kind": "FORGED_DOCUMENT", "subject": "Title report of a practice", "report_id": report["id"], "statement": "The stamp on this report is not from the registry.", "workspace_id": w.scan(`SELECT workspace_id::text FROM mandates WHERE id=$1`, m)}
	res := w.public("POST", "/protected-reports", in)
	want(t, res, 201, "")
	receipt := res.Data()["receipt"].(string)
	if n := w.scan(`SELECT count(*)::text FROM protected_reports WHERE receipt_hash=$1 OR statement LIKE '%'||$1||'%'`, receipt); n != "0" {
		t.Fatal("the receipt itself was stored")
	}
	want(t, w.public("POST", "/protected-reports/follow", obj{"receipt": strings.Repeat("x", 43)}), 404, "REPORT_NOT_FOUND")
	want(t, w.public("POST", "/protected-reports/follow", obj{"receipt": receipt, "message": "I can name the printer."}), 200, "")
	// Nobody accused can see it, and nothing is presented as a fact.
	if n := w.scan(`SELECT count(*)::text FROM notices WHERE message ILIKE '%forg%' OR title ILIKE '%forg%'`); n != "0" {
		t.Fatal("the accused was told")
	}
	if v := p.ok("GET", "/reports/"+report["id"].(string), nil); v["state"] != report["state"] {
		t.Fatalf("an allegation changed a report: %v", v["state"])
	}
	judge := ids.New()
	want(t, w.Service(platform.VerificationService, ids.Nil, "GET", "/professionals/quality/protected-reports", "", nil), 403, "")
	l := w.admin(judge, "GET", "/professionals/quality/protected-reports", nil)
	want(t, l, 200, "")
	x := l.Items()[0].(map[string]any)
	if x["receipt_hash"] != nil {
		t.Fatal("receipt hash shown")
	}
	d := ruling("PROTECTED_REPORT", x, "UNDER_REVIEW", "protected-1")
	d["message"] = "We asked the registry."
	want(t, w.admin(judge, "POST", "/professionals/quality/decisions", d), 201, "")
	want(t, w.admin(judge, "POST", "/professionals/quality/decisions", d), 409, "")
	f := w.public("POST", "/protected-reports/follow", obj{"receipt": receipt}).Data()
	if f["state"] != "UNDER_REVIEW" || len(f["messages"].([]any)) != 2 {
		t.Fatalf("followed %v", f)
	}
	for range 200 {
		if res = w.public("POST", "/protected-reports", in); res.Status == 429 {
			break
		}
	}
	want(t, res, 429, "")
	for _, table := range []string{"quality_decisions", "protected_messages", "report_signatures"} {
		if _, err := w.RT.Pool.Exec(context.Background(), `DELETE FROM `+table); err == nil {
			t.Fatalf("%s can be erased", table)
		}
	}
}

// meet is a CF Meet double: it only knows opaque references and principals.
type meet struct {
	mu      sync.Mutex
	members map[string]bool
	bodies  string
	ref     ids.ID
	down    bool
}

func (m *meet) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.down {
		rw.WriteHeader(503)
		return
	}
	var b map[string]any
	_ = json.NewDecoder(r.Body).Decode(&b)
	raw, _ := json.Marshal(b)
	m.bodies += string(raw)
	rw.Header().Set("Content-Type", "application/json")
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case r.Method == "DELETE":
		delete(m.members, parts[4])
		rw.WriteHeader(204)
	case len(parts) == 4:
		id := b["principalId"].(string)
		if m.members[id] {
			rw.WriteHeader(409)
			return
		}
		m.members[id] = true
		_ = json.NewEncoder(rw).Encode(obj{"principalId": id, "state": "ACTIVE"})
	default:
		_ = json.NewEncoder(rw).Encode(obj{"conversationId": m.ref, "lifecycleState": "ACTIVE"})
	}
}

// PS-J42: consent, masked contact, revocation and notices.
func TestPS18ContextConsentAndNotifications(t *testing.T) {
	room := &meet{members: map[string]bool{}, ref: ids.New()}
	srv := httptest.NewServer(room)
	t.Cleanup(srv.Close)
	status := "SENT"
	w := newWorld(t, func(w *world, env map[string]string) {
		env["APP_ENV"], env["PROFESSIONAL_CFMEET_API_BASE_URL"], env["PROFESSIONAL_CFMEET_API_CREDENTIAL"], env["PROFESSIONAL_CFMEET_ACTING_PRINCIPAL_ID"], env["PROFESSIONAL_CFMEET_PRINCIPALS"] = "test", srv.URL, "test-meet", ids.New().String(), "{}"
		w.mail.Reply = func(c domaintest.Call) (int, any) {
			if c.Method == "GET" {
				return 200, obj{"deliveries": []obj{{"channel": "PUSH", "status": status}}}
			}
			return 201, obj{"notification_id": ids.New()}
		}
	})
	p, u, m := w.solo("architect", "ARCHITECT", "ARCHITECTURAL_DESIGN")
	stranger := w.customer(platform.MarketplaceService)
	matter := func(k obj) obj {
		b := obj{"subject_type": "MANDATE", "subject_id": m}
		for a, v := range k {
			b[a] = v
		}
		return b
	}
	stranger.refused(404, "", "POST", "/conversations", matter(nil))
	a := p.ok("POST", "/conversations", matter(obj{"messages": true, "voice": true}))
	b := u.ok("POST", "/conversations", matter(obj{"messages": true}))
	path := "/conversations/" + a["id"].(string)
	if a["id"] != b["id"] || b["join"].(map[string]any)["available"] != false || b["join"].(map[string]any)["contact_mode"] != "MASKED" {
		t.Fatalf("conversation %v", b)
	}
	stranger.refused(404, "CONVERSATION_NOT_FOUND", "GET", path, nil)

	// Principals come from CF Meet's own provisioning, never from here.
	one, two := ids.New(), ids.New()
	people, _ := json.Marshal(map[string]ids.ID{"professional-services:" + p.id.String(): one, "marketplace:" + u.id.String(): two})
	w.env["PROFESSIONAL_CFMEET_PRINCIPALS"] = string(people)
	worker, err := Configure(w.RT)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(worker.Close)
	pass := func() {
		t.Helper()
		w.scan(`WITH x AS (UPDATE conversation_members SET version=version+1,next_attempt=now()-interval '1 second' WHERE state<>'REVOKED' RETURNING 1) SELECT count(*)::text FROM x`)
		if err := worker.Sweep(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	room.down = true
	pass()
	if j := u.ok("GET", path, nil)["join"].(map[string]any); j["available"] != false || j["reason"] != "WAITING_FOR_CF_MEET" {
		t.Fatalf("join while CF Meet is down: %v", j)
	}
	room.down = false
	pass()
	j := u.ok("GET", path, nil)["join"].(map[string]any)
	if j["available"] != true || j["conversation_ref"] != room.ref.String() || len(j["modes"].([]any)) != 1 || len(room.members) != 2 {
		t.Fatalf("join %v members %v", j, room.members)
	}
	if strings.Contains(room.bodies, m) || strings.Contains(room.bodies, u.id.String()) || strings.Contains(room.bodies, p.email) {
		t.Fatalf("CF Meet learned private references: %s", room.bodies)
	}
	if j = u.ok("POST", path+"/consent", obj{"messages": true, "voice": true, "video": true})["join"].(map[string]any); len(j["modes"].([]any)) != 2 {
		t.Fatalf("modes %v", j)
	}

	// Ending the mandate ends access at once here, and then in CF Meet.
	u.ok("POST", "/mandates/"+m+"/terminate", obj{"reason": "The project stopped."})
	u.refused(404, "CONVERSATION_NOT_FOUND", "GET", path, nil)
	p.refused(404, "CONVERSATION_NOT_FOUND", "GET", path, nil)
	room.down = true
	pass()
	if n := w.scan(`SELECT count(*)::text FROM conversation_members WHERE state='REVOKING'`); n != "2" {
		t.Fatalf("revoking %s", n)
	}
	room.down = false
	pass()
	if n := w.scan(`SELECT count(*)::text FROM conversation_members WHERE state='REVOKED'`); n != "2" || len(room.members) != 0 {
		t.Fatalf("revoked %s, members %v", n, room.members)
	}
	u.refused(404, "", "POST", "/conversations", matter(obj{"messages": true}))

	// An appointment and a complaint have conversations of their own.
	p, u, m = w.solo("second", "ARCHITECT", "ARCHITECTURAL_DESIGN")
	visit := p.ok("POST", "/bookings", obj{"mandate_id": m, "kind": "CONSULTATION", "mode": "REMOTE", "title": "First meeting", "local_start": w.RT.Now().Add(48 * time.Hour).UTC().Format("2006-01-02T15:04"), "timezone": "UTC", "minutes": 30})
	trouble := u.ok("POST", "/mandates/"+m+"/complaints", obj{"kind": "DELAY", "statement": "The first sketch is two weeks late.", "wanted": "A new date"})
	for kind, id := range map[string]any{"BOOKING": visit["id"], "COMPLAINT": trouble["id"]} {
		x := obj{"subject_type": kind, "subject_id": id, "messages": true}
		stranger.refused(404, "", "POST", "/conversations", x)
		if one, two := p.ok("POST", "/conversations", x), u.ok("POST", "/conversations", x); one["id"] != two["id"] || one["id"] == a["id"] || one["subject_type"] != kind {
			t.Fatalf("%s conversation %v %v", kind, one, two)
		}
	}

	// Preferences are the person's own; safety and licence notices always go.
	set := obj{"version": 0, "preferred_name": "Ada", "phone": "+2348000000000", "screen_reader": true, "muted": []string{"ENGAGEMENT"}, "push": true, "email": false, "whatsapp_consent": true}
	p.refused(422, "NOTICE_MANDATORY", "POST", "/me/preferences", obj{"version": 0, "muted": []string{"SAFETY"}, "push": true})
	p.refused(422, "INVALID_PERIOD", "POST", "/me/preferences", obj{"version": 0, "quiet_from": "22:00"})
	saved := p.ok("POST", "/me/preferences", set)
	if saved["channels"].(map[string]any)["WHATSAPP"] != "NOT_ACTIVATED" || saved["messaging_consent_at"] == nil {
		t.Fatalf("settings %v", saved)
	}
	p.refused(409, "", "POST", "/me/preferences", set)
	stage := func(kind, key string) {
		c := core.NewSystem(context.Background(), core.NewEnv(w.RT), nil)
		if err := c.InTx(func() error {
			for range 2 { // the same reason twice is one notice
				if err := c.Notify(core.Notice{Kind: kind, Account: p.id, Title: "A thing happened", Message: "Open the app to see it.", Dedupe: key}); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	stage("ENGAGEMENT", "n1")
	stage("SAFETY", "n2")
	w.sweep()
	state := func(key string) string {
		return w.scan(`SELECT string_agg(state||'/'||delivery,',') FROM notices WHERE dedupe_key LIKE '%'||$1`, key)
	}
	if state("n1") != "MUTED/" || state("n2") != "ACCEPTED/DELIVERED" {
		t.Fatalf("notices %s %s", state("n1"), state("n2"))
	}
	status = "FAILED_FINAL"
	stage("SAFETY", "n3")
	w.sweep()
	var kinds []string
	for _, x := range items(p.ok("GET", "/notices?unread=1", nil)) {
		kinds = append(kinds, x.(map[string]any)["state"].(string)+"/"+x.(map[string]any)["delivery"].(string))
	}
	if !slices.Contains(kinds, "ACCEPTED/FAILED") || !slices.Contains(kinds, "MUTED/") {
		t.Fatalf("inbox %v", kinds)
	}
	p.ok("POST", "/notices/read", obj{})
	if n := len(items(p.ok("GET", "/notices?unread=1", nil))); n != 0 {
		t.Fatalf("%d unread", n)
	}
	// Quiet hours delay ordinary notices only.
	now := time.Now().UTC()
	zone := w.scan(`SELECT timezone FROM domain_accounts WHERE id=$1`, p.id)
	if loc, err := time.LoadLocation(zone); err == nil {
		now = now.In(loc)
	}
	p.ok("POST", "/me/preferences", obj{"version": saved["version"], "push": true, "email": true, "quiet_from": now.Add(-time.Hour).Format("15:04"), "quiet_to": now.Add(2 * time.Hour).Format("15:04")})
	stage("TASK", "n4")
	stage("SAFETY", "n5")
	w.sweep()
	if state("n4") != "PENDING/" || !strings.HasPrefix(state("n5"), "ACCEPTED") {
		t.Fatalf("quiet hours %s %s", state("n4"), state("n5"))
	}
}

// Every state machine in Go must be the one that the database enforces.
func TestPSStateMachinesMatchTriggers(t *testing.T) {
	w := newWorld(t)
	rows, err := w.RT.Pool.Query(context.Background(), `SELECT c.relname::text,encode(t.tgargs,'escape') FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid JOIN pg_proc p ON p.oid=t.tgfoid WHERE p.proname='domain_state_guard' AND NOT t.tgisinternal`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	db := map[string][]string{}
	for rows.Next() {
		var table, args string
		if err = rows.Scan(&table, &args); err != nil {
			t.Fatal(err)
		}
		db[table] = strings.Split(strings.TrimSuffix(args, `\000`), ",")
	}
	for table, edges := range core.Machines {
		a, b := strings.Split(edges, ","), db[table]
		slices.Sort(a)
		slices.Sort(b)
		if !slices.Equal(a, b) {
			t.Errorf("%s\n go %v\n db %v", table, a, b)
		}
	}
}
