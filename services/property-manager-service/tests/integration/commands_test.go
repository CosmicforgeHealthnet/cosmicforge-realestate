package integration

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/commands"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// sourceDouble scripts a source's answers to delegated commands by action
// and keeps receipts like a real source (readback by command id).
type sourceDouble struct {
	mu       sync.Mutex
	answer   map[string]func(domaintest.Call) (int, any)
	receipts map[string]map[string]any
}

func newSourceDouble() *sourceDouble {
	return &sourceDouble{answer: map[string]func(domaintest.Call) (int, any){}, receipts: map[string]map[string]any{}}
}

func (s *sourceDouble) reply(c domaintest.Call) (int, any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case c.Method == "POST" && strings.HasSuffix(c.Path, "/delegated-commands"):
		if fn := s.answer[c.Body["action"].(string)]; fn != nil {
			status, data := fn(c)
			if status < 300 {
				s.receipts[c.Body["command_id"].(string)] = data.(map[string]any)
			}
			return status, data
		}
		return 422, map[string]any{"code": "ACTION_NOT_SUPPORTED_BY_SOURCE", "message": "not implemented"}
	case c.Method == "GET" && strings.Contains(c.Path, "/delegated-commands/"):
		id := c.Path[strings.LastIndex(c.Path, "/")+1:]
		if r, ok := s.receipts[id]; ok {
			return 200, r
		}
		return 404, map[string]any{"code": "COMMAND_NOT_FOUND", "message": "unknown"}
	case c.Method == "POST" && strings.HasSuffix(c.Path, "/manager-approval-requests"):
		return 201, map[string]any{"id": c.Body["approval_request_id"], "state": "PENDING"}
	case c.Method == "POST" && strings.HasSuffix(c.Path, "/withdraw"):
		if _, extra := c.Body["account_id"]; extra {
			return 400, map[string]any{"code": "INVALID_JSON", "message": "unknown field account_id"}
		}
		return 200, map[string]any{"id": strings.TrimSuffix(c.Path[strings.LastIndex(c.Path[:len(c.Path)-len("/withdraw")], "/")+1:], "/withdraw"), "state": "WITHDRAWN"}
	case c.Method == "GET" && strings.Contains(c.Path, "/manager-approval-requests/"):
		return 200, map[string]any{"id": c.Path[strings.LastIndex(c.Path, "/")+1:], "state": "APPROVED"}
	case c.Method == "GET" && strings.Contains(c.Path, "/manager-authorizations/"):
		return 200, map[string]any{"allowed": strings.Contains(c.Query, "maintenance.request"), "assignment_id": c.Path[strings.LastIndex(c.Path, "/")+1:], "query": c.Query, "state": "ACTIVE"}
	}
	return 404, map[string]any{"code": "NOT_FOUND", "message": "unknown route"}
}

func committed(result map[string]any) func(domaintest.Call) (int, any) {
	return func(c domaintest.Call) (int, any) {
		return 201, map[string]any{"command_id": c.Body["command_id"], "state": "COMMITTED", "result": result}
	}
}

// TestDelegatedCommandsAgainstOwnerSource covers the PM side of PM-05 on an
// Individual Owner mandate: the typed registry, PM-side checks (category,
// capability, required fields, live mandate, approval digest), the signed
// digest-bound envelope naming the manager as delegated actor, idempotency
// on the command key, source decisions kept as they are (denied with the
// source code, conflict), unknown outcomes read back by command id (a source
// that never received the command gets it again), live owner authorization,
// and firm staff acting only within their effective scope.
func TestDelegatedCommandsAgainstOwnerSource(t *testing.T) {
	t.Setenv("PM_VISITOR_KEYS", security.RandomToken(32))
	k, fake := firmKit(t)
	src := newSourceDouble()
	k.Owner.Reply = src.reply
	admin, firm := activeFirm(t, k, fake, "ada@firm.test", "RC901")
	k.stepUp(admin, "ada@firm.test")
	assignment, property := ids.New(), ids.New()
	ends := time.Now().UTC().Add(90 * 24 * time.Hour)
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment, assignmentPayload(assignment, property, admin, "ACTIVE", 1, ends))); err != nil {
		t.Fatal(err)
	}
	mandate := k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, assignment).(string)
	cmd := func(actor ids.ID, key, action string, payload map[string]any, approval string) domaintest.Response {
		body := map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "action": action, "payload": payload}
		if approval != "" {
			body["approval_request_id"] = approval
		}
		return k.Actor(actor, "POST", "/delegated-commands", key, body)
	}

	if n := len(k.Actor(admin, "GET", "/delegated-actions", "", nil).Items()); n < 55 {
		t.Fatalf("registry %d actions", n)
	}
	controlPath := "/property-controls?mandate_source=OWNER&mandate_id=" + mandate + "&control="
	for _, tc := range []struct {
		path   string
		status int
	}{
		{controlPath + "REQUEST", 403}, {controlPath + "OTHER", 400},
		{strings.Replace(controlPath, "OWNER", "BUSINESS", 1) + "REQUEST", 400},
		{strings.Replace(controlPath, mandate, "bad", 1) + "REQUEST", 400},
		{strings.Replace(controlPath, mandate, ids.New().String(), 1) + "REQUEST", 404},
	} {
		if r := k.Actor(admin, "GET", tc.path, "", nil); r.Status != tc.status {
			t.Fatalf("control %s: %d want %d", tc.path, r.Status, tc.status)
		}
	}
	if _, err := k.RT.Pool.Exec(context.Background(), "UPDATE owner_mandates SET capabilities=array_append(capabilities,'access.grant'),version=version+1 WHERE id=$1", mandate); err != nil {
		t.Fatal(err)
	}
	k.Owner.Reply = func(c domaintest.Call) (int, any) {
		if c.Actor != admin || c.Query != "control=REQUEST" || !strings.HasSuffix(c.Path, "/managed/properties/"+property.String()+"/controls") {
			t.Error("wrong control scope")
		}
		return 200, []map[string]any{{"kind": "DEVICE", "id": ids.New(), "label": "North gate", "state": "ACTIVE", "private_key": "never-forward"}}
	}
	if r := k.Actor(admin, "GET", controlPath+"REQUEST", "", nil); r.Status != 200 || len(r.Items()) != 1 || strings.Contains(string(r.Raw), "never-forward") {
		t.Fatalf("control choices %s", r.Raw)
	}
	k.Owner.Reply = src.reply
	offerPath := "/sales?mandate_source=OWNER&mandate_id=" + mandate + "&section="
	if r := k.Actor(admin, "GET", offerPath+"OFFERS", "", nil); r.Status != 403 {
		t.Fatalf("offers without authority %s", r.Raw)
	}
	if r := k.Actor(admin, "GET", offerPath+"FOREIGN", "", nil); r.Status != 400 {
		t.Fatalf("unknown section %s", r.Raw)
	}
	if _, err := k.RT.Pool.Exec(context.Background(), "UPDATE owner_mandates SET capabilities=array_append(capabilities,'offers.manage'),version=version+1 WHERE id=$1", mandate); err != nil {
		t.Fatal(err)
	}
	k.Owner.Reply = func(c domaintest.Call) (int, any) {
		if c.Actor != admin || !strings.Contains(c.Query, "section=OFFERS") || !strings.HasSuffix(c.Path, "/managed/properties/"+property.String()+"/sales") {
			t.Error("wrong sale scope")
		}
		return 200, []map[string]any{{"record": "OFFER", "id": ids.New(), "status": "SUBMITTED"}}
	}
	if r := k.Actor(admin, "GET", offerPath+"OFFERS", "", nil); r.Status != 200 || len(r.Items()) != 1 {
		t.Fatalf("sale choices %s", r.Raw)
	}
	k.Owner.Reply = src.reply
	budgetPath := "/commercial?mandate_source=OWNER&mandate_id=" + mandate + "&section="
	if r := k.Actor(admin, "GET", budgetPath+"BUDGETS", "", nil); r.Status != 403 {
		t.Fatalf("no charge authority %d", r.Status)
	}
	if r := k.Actor(admin, "GET", budgetPath+"OTHER", "", nil); r.Status != 400 {
		t.Fatalf("invalid commercial view %d", r.Status)
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE owner_mandates SET capabilities=array_append(capabilities,'service_charges.manage') WHERE id=$1`, mandate); err != nil {
		t.Fatal(err)
	}
	k.Owner.Reply = func(c domaintest.Call) (int, any) {
		if c.Actor != admin || !strings.Contains(c.Query, "section=BUDGETS") || !strings.HasSuffix(c.Path, "/managed/properties/"+property.String()+"/commercial") {
			t.Error("wrong budget scope")
		}
		return 200, []map[string]any{{"record": "SERVICE_CHARGE_BUDGET", "status": "APPROVED"}}
	}
	if r := k.Actor(admin, "GET", budgetPath+"BUDGETS", "", nil); r.Status != 200 || len(r.Items()) != 1 {
		t.Fatalf("budget read %d %s", r.Status, r.Raw)
	}
	k.Owner.Reply = src.reply
	scope := "/delegated-actions?mandate_source=OWNER&mandate_id=" + mandate
	readID := ids.New()
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", readID, assignmentPayload(readID, ids.New(), admin, "ACTIVE", 1, ends))); err != nil {
		t.Fatal(err)
	}
	readOnly := k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, readID).(string)
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE owner_mandates SET capabilities=ARRAY['rent.view'] WHERE id=$1`, readOnly); err != nil {
		t.Fatal(err)
	}
	if only := k.Actor(admin, "GET", strings.Replace(scope, mandate, readOnly, 1), "", nil); only.Status != 200 || len(only.Items()) != 0 || !strings.Contains(string(only.Raw), `"record_views":["rent-obligations","deposit-obligations"]`) {
		t.Fatalf("read-only rent scope must not grant editing: %s", only.Raw)
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE owner_mandates SET capabilities=array_append(capabilities,'rent.view') WHERE id=$1`, mandate); err != nil {
		t.Fatal(err)
	}
	reads := k.Actor(admin, "GET", scope, "", nil)
	if reads.Status != 200 || !strings.Contains(string(reads.Raw), `"rent-obligations"`) || !strings.Contains(string(reads.Raw), `"deposit-obligations"`) || strings.Contains(string(reads.Raw), `"housekeeping-tasks"`) {
		t.Fatalf("incorrect delegated record views %s", reads.Raw)
	}
	if r := k.Actor(admin, "GET", scope, "", nil); r.Status != 200 || len(r.Items()) == 0 {
		t.Fatalf("missing scoped actions %s", r.Raw)
	}
	for _, test := range []struct {
		path   string
		status int
	}{{"/delegated-actions?mandate_source=OTHER&mandate_id=" + mandate, 400}, {"/delegated-actions?mandate_source=OWNER&mandate_id=bad", 400}, {"/delegated-actions?mandate_source=BUSINESS&mandate_id=" + mandate, 404}} {
		if r := k.Actor(admin, "GET", test.path, "", nil); r.Status != test.status {
			t.Fatalf("scope %s %d", test.path, r.Status)
		}
	}
	if r := k.Actor(k.Account("other-scope@pm.test"), "GET", scope, "", nil); r.Status != 404 {
		t.Fatalf("other manager got %d", r.Status)
	}
	src.answer["MAINTENANCE_CREATE"] = committed(map[string]any{"request_id": ids.New().String(), "version": 1})
	leak := map[string]any{"title": "Kitchen leak", "property_id": property.String()}
	r := cmd(admin, "c-1", "MAINTENANCE_CREATE", leak, "")
	if r.Status != 201 || r.Data()["state"] != "COMMITTED" || r.Data()["result"].(map[string]any)["request_id"] == nil {
		t.Fatalf("committed %d %s", r.Status, r.Raw)
	}
	calls := k.Owner.Calls()
	sent := calls[len(calls)-1]
	if sent.Actor != admin || sent.Path != "/internal/v1/owner/delegated-commands" || sent.Body["digest"] != commands.Digest("MAINTENANCE_CREATE", assignment, leak) ||
		sent.Body["assignment_id"] != assignment.String() || sent.Body["permission_version"].(float64) != 1 || sent.Key != "pm-command:"+r.Data()["id"].(string) {
		t.Fatalf("envelope %+v", sent)
	}
	if receipt := k.Actor(admin, "GET", "/delegated-commands?command_key=c-1", "", nil); len(receipt.Items()) != 1 {
		t.Fatal("command key recovery failed")
	}
	for _, tc := range []struct {
		q             string
		status, count int
	}{
		{"mandate_source=OWNER&mandate_id=" + mandate, 200, 1},
		{"workspace=PERSONAL&action=MAINTENANCE_CREATE&outcome=COMMITTED", 200, 1},
		{"workspace=PERSONAL&firm_id=" + firm, 400, 0}, {"firm_id=" + firm, 200, 0},
		{"view=RAW", 400, 0}, {"action=OTHER", 400, 0}, {"outcome=OTHER", 400, 0},
		{"limit=201", 400, 0}, {"limit=2&limit=1", 400, 0}, {"offset=-1", 400, 0},
		{"mandate_source=BUSINESS&mandate_id=" + mandate, 200, 0},
		{"mandate_source=OWNER&mandate_id=" + ids.New().String(), 200, 0},
		{"mandate_source=OWNER", 400, 0}, {"mandate_id=" + mandate, 400, 0},
		{"mandate_source=OTHER&mandate_id=" + mandate, 400, 0},
	} {
		history := k.Actor(admin, "GET", "/delegated-commands?"+tc.q, "", nil)
		if history.Status != tc.status || tc.status == 200 && len(history.Items()) != tc.count {
			t.Fatalf("history isolation %s: %d", tc.q, history.Status)
		}
	}
	if again := cmd(admin, "c-1", "MAINTENANCE_CREATE", leak, ""); again.Status != 200 || again.Data()["id"] != r.Data()["id"] {
		t.Fatalf("replay %d %s", again.Status, again.Raw)
	}
	if again := cmd(admin, "c-1", "MAINTENANCE_CREATE", map[string]any{"title": "Another"}, ""); again.Status != 409 || errCode(again) != "IDEMPOTENCY_KEY_REUSED" {
		t.Fatalf("key reuse %d", again.Status)
	}
	for _, c := range []struct {
		key, action string
		payload     map[string]any
		status      int
		code        string
	}{
		{"c-hotel", "HOTEL_ROOM_ASSIGN", map[string]any{"reservation_id": ids.New(), "room_id": ids.New(), "reservation_room_id": ids.New(), "reservation_version": 1, "room_status_version": 1}, 422, "ACTION_NOT_SUPPORTED_BY_SOURCE"},
		{"c-report", "REPORT_SUBMIT", map[string]any{"period": "2026-11", "summary": "Monthly"}, 422, "REPORT_SUBMIT_USES_REPORTS_API"},
		{"c-cap", "LISTING_PAUSE", map[string]any{"listing_id": ids.New(), "reason": "Repairs"}, 403, ""},
		{"c-field", "MAINTENANCE_CREATE", map[string]any{}, 400, ""},
		{"c-unknown", "SELL_THE_HOUSE", map[string]any{}, 400, ""},
	} {
		if got := cmd(admin, c.key, c.action, c.payload, ""); got.Status != c.status || c.code != "" && errCode(got) != c.code {
			t.Fatalf("%s: %d %s", c.action, got.Status, got.Raw)
		}
	}

	// Source decisions are recorded as they are.
	if d := cmd(admin, "c-quote", "MAINTENANCE_QUOTE_REQUEST", map[string]any{"request_id": ids.New()}, ""); d.Status != 201 || d.Data()["state"] != "DENIED" || d.Data()["reason_code"] != "ACTION_NOT_SUPPORTED_BY_SOURCE" {
		t.Fatalf("source cannot do it yet: %d %s", d.Status, d.Raw)
	}
	src.answer["MAINTENANCE_COMPLETE"] = func(domaintest.Call) (int, any) {
		return 409, map[string]any{"code": "PERMISSION_VERSION_CHANGED", "message": "The mandate changed."}
	}
	if d := cmd(admin, "c-stale", "MAINTENANCE_COMPLETE", map[string]any{"request_id": ids.New()}, ""); d.Data()["state"] != "CONFLICT" || d.Data()["reason_code"] != "PERMISSION_VERSION_CHANGED" {
		t.Fatalf("conflict %s", d.Raw)
	}

	// A duplicate that meets the original request in flight has no final decision yet.
	src.answer["MAINTENANCE_COMPLETE"] = func(domaintest.Call) (int, any) {
		return 409, map[string]any{"code": "IDEMPOTENCY_IN_PROGRESS", "message": "Still processing."}
	}
	pending := cmd(admin, "c-in-progress", "MAINTENANCE_COMPLETE", map[string]any{"request_id": ids.New()}, "")
	if pending.Status != 201 || pending.Data()["state"] != "UNKNOWN_PENDING_READBACK" || pending.Data()["reason_code"] != "IDEMPOTENCY_IN_PROGRESS" {
		t.Fatalf("in-flight command lost %s", pending.Raw)
	}
	pendingID := pending.Data()["id"].(string)
	recent := k.Actor(admin, "GET", "/delegated-commands?workspace=PERSONAL&limit=1&view=SUMMARY", "", nil)
	if recent.Status != 200 || recent.Data()["has_more"] != true || len(recent.Items()) != 1 || recent.Items()[0].(map[string]any)["payload"] != nil || recent.Items()[0].(map[string]any)["details_withheld"] != true {
		t.Fatalf("history page %s", recent.Raw)
	}
	older := k.Actor(admin, "GET", "/delegated-commands?workspace=PERSONAL&limit=1&offset=1&view=SUMMARY", "", nil)
	if len(older.Items()) != 1 || older.Items()[0].(map[string]any)["id"] == recent.Items()[0].(map[string]any)["id"] {
		t.Fatalf("second page %s", older.Raw)
	}
	if open := k.Actor(admin, "GET", "/delegated-commands?outcome=UNCERTAIN", "", nil); len(open.Items()) != 1 || open.Items()[0].(map[string]any)["id"] != pendingID || open.Items()[0].(map[string]any)["payload"] == nil {
		t.Fatalf("unresolved commands %s", open.Raw)
	}

	src.mu.Lock()
	src.receipts[pendingID] = map[string]any{"command_id": pendingID, "state": "COMMITTED", "result": map[string]any{"work": "complete"}}
	src.mu.Unlock()
	if g := k.Actor(admin, "GET", "/delegated-commands/"+pendingID, "", nil); g.Data()["state"] != "COMMITTED" {
		t.Fatalf("source completion missing %s", g.Raw)
	}

	// A worker can win a race against the unconfirmed POST. Its final
	// receipt and side effects must survive a later timeout.
	if _, err := k.RT.Pool.Exec(context.Background(), "UPDATE owner_mandates SET capabilities=array_append(capabilities,'viewings.manage'),version=version+1 WHERE id=$1", mandate); err != nil {
		t.Fatal(err)
	}
	visitor := map[string]any{"viewing_id": ids.New().String(), "access_code": "000901"}
	k.Owner.Reply = func(call domaintest.Call) (int, any) {
		if call.Method == "GET" && strings.Contains(call.Path, "/delegated-commands/") {
			return 200, map[string]any{"command_id": strings.Split(call.Path, "/delegated-commands/")[1], "state": "COMMITTED", "result": map[string]any{"status": "CHECKED_IN"}}
		}
		if call.Method == "POST" && call.Body["action"] == "VIEWING_ATTEND" {
			if call.Body["payload"].(map[string]any)["access_code"] != visitor["access_code"] || call.Body["digest"] != commands.Digest("VIEWING_ATTEND", assignment, visitor) {
				t.Error("wrong source terms")
			}
			id := call.Body["command_id"].(string)
			if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE delegated_commands SET next_readback_at=now() WHERE id=$1 AND payload->>'access_code'<>$2 AND payload ? 'visitor_key_id'`, id, visitor["access_code"]); err != nil {
				t.Error(err)
			}
			if err := commands.New(k.RT, nil).Sweep(context.Background()); err != nil {
				t.Error(err)
			}
			return 503, map[string]any{"code": "UNAVAILABLE", "message": "Delayed response"}
		}
		return src.reply(call)
	}
	late := cmd(admin, "delayed-arrival", "VIEWING_ATTEND", visitor, "")
	if late.Status != 201 || late.Data()["state"] != "COMMITTED" || strings.Contains(string(late.Raw), "access_code") || strings.Contains(string(late.Raw), "visitor_key_id") {
		t.Fatal("delayed reply changed the receipt", late.Status, late.Data()["state"])
	}
	if k.scalar(`SELECT count(*) FROM delegated_commands WHERE id=$1 AND attempts=1 AND settled_at IS NOT NULL AND NOT (payload ? 'access_code')`, late.Data()["id"]).(int64) != 1 {
		t.Fatal("late timeout reopened or retained the code")
	}
	if retry := cmd(admin, "delayed-arrival", "VIEWING_ATTEND", visitor, ""); retry.Status != 200 || retry.Data()["id"] != late.Data()["id"] {
		t.Fatal("same-key replay failed")
	}
	visitor["access_code"] = "000902"
	if different := cmd(admin, "delayed-arrival", "VIEWING_ATTEND", visitor, ""); different.Status != 409 {
		t.Fatal("changed code reused original key")
	}
	k.Owner.Reply = src.reply
	src.answer["VIEWING_ATTEND"] = func(domaintest.Call) (int, any) { return 503, map[string]any{"code": "UNAVAILABLE", "message": "down"} }
	pendingVisit := cmd(admin, "legacy-arrival", "VIEWING_ATTEND", visitor, "")
	if pendingVisit.Status != 201 || pendingVisit.Data()["state"] != "UNKNOWN_PENDING_READBACK" {
		t.Fatal("unconfirmed arrival missing")
	}
	visitID := pendingVisit.Data()["id"].(string)
	legacyDigest := commands.Digest("VIEWING_ATTEND", assignment, visitor)
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE delegated_commands SET payload=$2,digest=$3 WHERE id=$1`, visitID, visitor, legacyDigest); err != nil {
		t.Fatal(err)
	}
	if got := k.Actor(admin, "GET", "/delegated-commands/"+visitID, "", nil); got.Data()["state"] != "UNKNOWN_PENDING_READBACK" || strings.Contains(string(got.Raw), "access_code") {
		t.Fatal("legacy recovery disclosed a visitor code")
	}
	if k.scalar(`SELECT count(*) FROM delegated_commands WHERE id=$1 AND payload ? 'visitor_key_id' AND payload->>'access_code'<>$2 AND digest<>$3`, visitID, visitor["access_code"], legacyDigest).(int64) != 1 {
		t.Fatal("plaintext retained")
	}
	src.answer["VIEWING_ATTEND"] = func(call domaintest.Call) (int, any) {
		if call.Body["payload"].(map[string]any)["access_code"] != visitor["access_code"] || call.Body["digest"] != legacyDigest || call.Key != "pm-command:"+visitID {
			t.Error("wrong resend")
		}
		return committed(map[string]any{"status": "CHECKED_IN"})(call)
	}
	if got := k.Actor(admin, "GET", "/delegated-commands/"+visitID, "", nil); got.Data()["state"] != "COMMITTED" {
		t.Fatal("sealed resend failed")
	}
	// Unknown outcome: read back by command id, never assumed.
	src.answer["MAINTENANCE_REWORK"] = func(domaintest.Call) (int, any) { return 503, map[string]any{"code": "UNAVAILABLE", "message": "down"} }
	u := cmd(admin, "c-unknown-1", "MAINTENANCE_REWORK", map[string]any{"request_id": ids.New(), "reason": "Still leaking"}, "")
	if u.Status != 201 || u.Data()["state"] != "UNKNOWN_PENDING_READBACK" {
		t.Fatalf("unknown %d %s", u.Status, u.Raw)
	}
	uid := u.Data()["id"].(string)
	src.answer["MAINTENANCE_REWORK"] = committed(map[string]any{"request_id": ids.New().String()})
	// The source never received it: the readback gets 404 and resends.
	if g := k.Actor(admin, "GET", "/delegated-commands/"+uid, "", nil); g.Data()["state"] != "COMMITTED" {
		t.Fatalf("read back %s", g.Raw)
	}
	posts := 0
	for _, c := range k.Owner.Calls() {
		if c.Method == "POST" && c.Key == "pm-command:"+uid {
			posts++
		}
	}
	if posts < 2 {
		t.Fatalf("resent with the same key: %d", posts)
	}
	src.answer["MAINTENANCE_REWORK"] = func(domaintest.Call) (int, any) { return 503, map[string]any{"code": "UNAVAILABLE", "message": "down"} }
	u2 := cmd(admin, "c-unknown-2", "MAINTENANCE_REWORK", map[string]any{"request_id": ids.New(), "reason": "Again"}, "").Data()["id"].(string)
	src.mu.Lock()
	src.receipts[u2] = map[string]any{"command_id": u2, "state": "COMMITTED", "result": map[string]any{"request_id": "x"}}
	src.mu.Unlock()
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE delegated_commands SET next_readback_at=now() WHERE id=$1`, u2); err != nil {
		t.Fatal(err)
	}
	if err := commands.New(k.RT, nil).Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := k.scalar(`SELECT state FROM delegated_commands WHERE id=$1`, u2); s != "COMMITTED" {
		t.Fatalf("sweep readback %v", s)
	}
	if n := k.scalar(`SELECT count(*) FROM command_attempts WHERE command_id=$1`, u2).(int64); n != 2 {
		t.Fatalf("attempts %d", n)
	}

	// Approval-gated actions cite a source approval for the exact digest.
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE owner_mandates SET capabilities=array_append(capabilities,'notices.issue'),version=version+1 WHERE id=$1`, mandate); err != nil {
		t.Fatal(err)
	}
	notice := map[string]any{"tenancy_id": ids.New().String(), "notice_type": "RENT_ARREARS"}
	if d := cmd(admin, "c-notice-0", "TENANCY_NOTICE", notice, ""); d.Status != 409 || errCode(d) != "APPROVAL_REQUIRED" {
		t.Fatalf("approval required %d %s", d.Status, d.Raw)
	}
	ap := k.Actor(admin, "POST", "/approval-requests", "ap-1", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "action": "TENANCY_NOTICE", "payload": notice, "summary": "Serve arrears notice"})
	if ap.Status != 201 || ap.Data()["state"] != "PENDING" {
		t.Fatalf("approval request %d %s", ap.Status, ap.Raw)
	}
	approval := ap.Data()["id"].(string)
	// A second request withdrawn by the manager: the owner records it first.
	spare := k.Actor(admin, "POST", "/approval-requests", "ap-spare", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "action": "TENANCY_NOTICE",
		"payload": map[string]any{"tenancy_id": ids.New().String(), "notice_type": "RENT_ARREARS"}, "summary": "A notice no longer needed"})
	sid := spare.Data()["id"].(string)
	if c := k.Actor(admin, "POST", "/approval-requests/"+sid+"/cancel", "ap-cancel", map[string]any{"reason": "Tenant paid"}); c.Status != 200 || c.Data()["state"] != "WITHDRAWN" {
		t.Fatalf("withdrawal %d %s", c.Status, c.Raw)
	}
	if last := k.Owner.Calls()[len(k.Owner.Calls())-1]; !strings.HasSuffix(last.Path, "/manager-approval-requests/"+sid+"/withdraw") || last.Actor != admin {
		t.Fatalf("the owner withdraws it for the manager: %+v", last)
	}
	if c := k.Actor(k.Account("other-ap@pm.test"), "POST", "/approval-requests/"+sid+"/cancel", "ap-cancel-x", map[string]any{}); c.Status != 404 {
		t.Fatalf("another account's request: %d", c.Status)
	}
	if c := k.Actor(admin, "POST", "/approval-requests/"+sid+"/cancel", "ap-cancel-2", map[string]any{}); c.Status != 200 || c.Data()["state"] != "WITHDRAWN" {
		t.Fatalf("idempotent withdrawal %d %s", c.Status, c.Raw)
	}
	if l := k.Actor(admin, "GET", "/approval-requests?state=WITHDRAWN", "", nil).Items(); len(l) != 1 {
		t.Fatalf("withdrawn list %v", l)
	}
	if l := k.Actor(admin, "GET", "/approval-requests?mandate_id="+mandate+"&state=PENDING", "", nil).Items(); len(l) != 1 || l[0].(map[string]any)["id"] != approval {
		t.Fatalf("approval list %v", l)
	}
	if l := k.Actor(admin, "GET", "/approval-requests?state=APPROVED", "", nil).Items(); len(l) != 0 {
		t.Fatalf("filtered by the last known state %v", l)
	}
	if g := k.Actor(admin, "GET", "/approval-requests/"+approval, "", nil); g.Data()["state"] != "APPROVED" {
		t.Fatalf("approval readback %s", g.Raw)
	}
	if d := cmd(admin, "c-notice-1", "TENANCY_NOTICE", map[string]any{"tenancy_id": ids.New().String(), "notice_type": "RENT_ARREARS"}, approval); d.Status != 409 || errCode(d) != "APPROVAL_DIGEST_MISMATCH" {
		t.Fatalf("approval for another payload %d %s", d.Status, d.Raw)
	}
	src.answer["TENANCY_NOTICE"] = committed(map[string]any{"notice_id": ids.New().String()})
	if d := cmd(admin, "c-notice-2", "TENANCY_NOTICE", notice, approval); d.Data()["state"] != "COMMITTED" {
		t.Fatalf("approved notice %s", d.Raw)
	}
	calls = k.Owner.Calls()
	if calls[len(calls)-1].Body["approval_request_id"] != approval {
		t.Fatal("the source receives the approval to verify")
	}
	if list := k.Actor(admin, "GET", "/approval-requests?state=USED", "", nil).Items(); len(list) != 1 || list[0].(map[string]any)["id"] != approval {
		t.Fatal("committed approval still actionable")
	}
	usedApproval := approval
	// Exercise outages and stale readbacks on a separate approved request
	// that has not already been consumed by a signed command receipt.
	other := k.Actor(admin, "POST", "/approval-requests", "ap-separate", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "action": "TENANCY_NOTICE", "payload": notice, "summary": "Read a separate decision"})
	approval = other.Data()["id"].(string)
	if g := k.Actor(admin, "GET", "/approval-requests/"+approval, "", nil); g.Data()["state"] != "APPROVED" {
		t.Fatalf("approval readback %s", g.Raw)
	}
	// A stale local approval cannot stand in for source readback.
	for _, tc := range []struct {
		status          int
		id, state, want string
	}{
		{503, approval, "APPROVED", "UNKNOWN_PENDING_READBACK"}, {200, ids.New().String(), "APPROVED", "UNKNOWN_PENDING_READBACK"}, {200, approval, "USED", "USED"}, {200, approval, "APPROVED", "USED"},
	} {
		k.Owner.Reply = func(c domaintest.Call) (int, any) {
			return tc.status, map[string]any{"id": tc.id, "state": tc.state, "code": "UNAVAILABLE", "message": "unavailable"}
		}
		g := k.Actor(admin, "GET", "/approval-requests/"+approval, "", nil)
		if g.Status != 200 || g.Data()["state"] != tc.want {
			t.Fatalf("expected %s, got %d %s", tc.want, g.Status, g.Raw)
		}
	}
	var first domaintest.Call
	var recovered bool
	k.Owner.Reply = func(c domaintest.Call) (int, any) {
		if c.Method == "GET" {
			return 404, map[string]any{"code": "NOT_FOUND", "message": "unknown"}
		}
		if first.Key == "" {
			first = c
		}
		if c.Key != first.Key || !reflect.DeepEqual(c.Body, first.Body) {
			t.Error("approval recovery changed source request or key")
		}
		if !recovered {
			return 503, map[string]any{"code": "UNAVAILABLE", "message": "connection lost"}
		}
		return src.reply(c)
	}
	lost := k.Actor(admin, "POST", "/approval-requests", "ap-recover", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "action": "TENANCY_NOTICE", "payload": notice, "summary": "Recover the same approval"})
	if lost.Status != 201 || lost.Data()["state"] != "UNKNOWN_PENDING_READBACK" {
		t.Fatalf("ambiguous create %d %s", lost.Status, lost.Raw)
	}
	recovered = true
	resumed := k.Actor(admin, "GET", "/approval-requests/"+lost.Data()["id"].(string), "", nil)
	if resumed.Status != 200 || resumed.Data()["state"] != "PENDING" {
		t.Fatalf("failed recovery %d %s", resumed.Status, resumed.Raw)
	}
	k.Owner.Reply = src.reply

	// Live owner authorization readback.
	if a := k.Actor(admin, "GET", "/owner-mandates/"+mandate+"/authorization?capability=maintenance.request", "", nil); a.Status != 200 || a.Data()["allowed"] != true {
		t.Fatalf("owner authorization %d %s", a.Status, a.Raw)
	}

	// Firm staff act only within their effective scope.
	invID, token := invite(t, k, admin, firm, "tolu@staff.test", roleID(t, k, admin, firm, "FIELD_INSPECTOR"), "inv-tolu")
	tolu := k.accountAs("tolu@staff.test", identity.TypeStaff, map[string]any{"invitation_token": token})
	membership := k.Actor(tolu, "POST", "/staff-invitations/"+invID+"/accept", "acc-tolu", map[string]any{"token": token}).Data()["membership_id"].(string)
	report := map[string]any{"requested_action": "MAINTENANCE_APPROVE", "summary": "Plumber quote within limit"}
	if d := cmd(tolu, "s-0", "OWNER_APPROVAL_REQUEST", report, ""); d.Status != 404 {
		t.Fatalf("a mandate not held by the firm is hidden: %d", d.Status)
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE owner_mandates SET firm_id=$1,version=version+1 WHERE id=$2`, firm, mandate); err != nil {
		t.Fatal(err)
	}
	if d := cmd(tolu, "s-1", "OWNER_APPROVAL_REQUEST", report, ""); d.Status != 403 {
		t.Fatalf("no scope grant yet: %d %s", d.Status, d.Raw)
	}
	toluGrant := k.Actor(admin, "POST", "/firms/"+firm+"/scope-grants", "g-tolu", map[string]any{"membership_id": membership, "mandate_source": "OWNER", "mandate_id": mandate, "capabilities": []string{"report.submit"}})
	if view := k.Actor(tolu, "GET", scope, "", nil); view.Status != 200 || strings.Contains(string(view.Raw), `"rent-obligations"`) || strings.Contains(string(view.Raw), `"deposit-obligations"`) {
		t.Fatalf("report-only staff inherited financial read permissions: %s", view.Raw)
	}
	if r := k.Actor(tolu, "GET", controlPath+"REQUEST", "", nil); r.Status != 403 {
		t.Fatalf("report scope cannot read controls: %d", r.Status)
	}
	src.answer["OWNER_APPROVAL_REQUEST"] = committed(map[string]any{"approval_request_id": ids.New().String()})
	d := cmd(tolu, "s-2", "OWNER_APPROVAL_REQUEST", report, "")
	calls = k.Owner.Calls()
	last := calls[len(calls)-1]
	if d.Data()["state"] != "COMMITTED" || last.Actor != admin || last.Body["performed_by"] != tolu.String() || last.Body["firm_id"] != firm || last.Body["membership_version"] == nil {
		t.Fatalf("staff command %s / %+v", d.Raw, last.Body)
	}
	if g := k.Actor(admin, "GET", "/delegated-commands/"+d.Data()["id"].(string), "", nil); g.Status != 404 {
		t.Fatalf("commands are the actor's own: %d", g.Status)
	}

	staffReceipt := d.Data()["id"].(string)
	if list := k.Actor(tolu, "GET", "/delegated-commands?firm_id="+firm, "", nil); len(list.Items()) != 1 || list.Items()[0].(map[string]any)["payload"] == nil {
		t.Fatalf("granted history %s", list.Raw)
	}
	if revoked := k.Actor(admin, "POST", "/scope-grants/"+toluGrant.Data()["id"].(string)+"/revoke", "stop-tolu", nil); revoked.Status != 200 {
		t.Fatal("failed to revoke staff grant")
	}
	for _, read := range []domaintest.Response{
		k.Actor(tolu, "GET", "/delegated-commands/"+staffReceipt, "", nil),
		cmd(tolu, "s-2", "OWNER_APPROVAL_REQUEST", report, ""),
	} {
		if read.Status != 200 || read.Data()["state"] != "COMMITTED" || read.Data()["details_withheld"] != true || read.Data()["payload"] != nil || read.Data()["result"] != nil {
			t.Fatalf("former staff receipt %s", read.Raw)
		}
	}
	if list := k.Actor(tolu, "GET", "/delegated-commands?command_key=s-2", "", nil); len(list.Items()) != 1 || list.Items()[0].(map[string]any)["payload"] != nil || list.Items()[0].(map[string]any)["result"] != nil {
		t.Fatalf("former staff history %s", list.Raw)
	}

	// Approval does not itself hand over the key. A transfer requires the exact
	// current-version receipt and cannot be reused for a second key.
	inv, tok := invite(t, k, admin, firm, "femi@staff.test", roleID(t, k, admin, firm, "FIELD_INSPECTOR"), "inv-femi")
	femi := k.accountAs("femi@staff.test", identity.TypeStaff, map[string]any{"invitation_token": tok})
	mem := k.Actor(femi, "POST", "/staff-invitations/"+inv+"/accept", "accept-femi", map[string]any{"token": tok}).Data()["membership_id"]
	if r := k.Actor(admin, "POST", "/firms/"+firm+"/scope-grants", "g-femi", map[string]any{"membership_id": mem, "mandate_source": "OWNER", "mandate_id": mandate, "assignment_type": "BACKUP", "capabilities": []string{"inspection.perform"}}); r.Status != 201 {
		t.Fatalf("recipient scope %s", r.Raw)
	}
	receive := func(label string) string {
		r := k.Actor(admin, "POST", "/keys", "key-"+label, map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "kind": "PHYSICAL_KEY", "label": label})
		if r.Status != 201 {
			t.Fatalf("receive %s", r.Raw)
		}
		return r.Data()["id"].(string)
	}
	gateKey, second := receive("Gate"), receive("Garage")
	transfer := func(id, key string) domaintest.Response {
		return k.Actor(admin, "POST", "/keys/"+id+"/transfer", key, map[string]any{"version": 1, "to_account_id": femi})
	}
	if r := transfer(gateKey, "attempt"); errCode(r) != "APPROVAL_REQUIRED" {
		t.Fatalf("missing approval %s", r.Raw)
	}
	terms := map[string]any{"key_id": gateKey, "to": femi.String(), "version": 1}
	propose := func(key string) domaintest.Response {
		return k.Actor(admin, "POST", "/approval-requests", key, map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "action": "ACCESS_KEY_TRANSFER", "payload": terms, "summary": "Delegate gate key to field inspector"})
	}
	terms["version"] = 2
	if r := propose("old-key"); errCode(r) != "KEY_NOT_IN_CUSTODY" {
		t.Fatalf("stale key %s", r.Raw)
	}
	terms["version"] = 1
	rk := propose("gate-key")
	if rk.Status != 201 {
		t.Fatalf("propose key %s", rk.Raw)
	}
	src.answer["ACCESS_KEY_TRANSFER"] = committed(map[string]any{"state": "APPROVED_BY_OWNER", "key_id": gateKey, "to": femi.String()})
	ck := cmd(admin, "confirm-gate", "ACCESS_KEY_TRANSFER", terms, rk.Data()["id"].(string))
	if ck.Data()["state"] != "COMMITTED" {
		t.Fatalf("verify key %s", ck.Raw)
	}
	if r := k.Actor(admin, "GET", "/delegated-commands?mandate_id="+mandate+"&mandate_source=OWNER&key_id="+gateKey, "", nil); r.Status != 200 || len(r.Items()) != 1 {
		t.Fatalf("key history %s", r.Raw)
	}
	if r := transfer(second, "other-gate"); errCode(r) != "APPROVAL_REQUIRED" {
		t.Fatalf("different key %s", r.Raw)
	}
	if r := transfer(gateKey, "hand-gate"); r.Status != 200 || r.Data()["custodian_id"] != femi.String() {
		t.Fatalf("transfer %s", r.Raw)
	}
	if r := transfer(gateKey, "again-gate"); errCode(r) != "VERSION_CONFLICT" {
		t.Fatalf("replayed gate %s", r.Raw)
	}
	if r := k.Actor(femi, "GET", "/keys", "", nil); r.Status != 200 || len(r.Items()) != 1 {
		t.Fatalf("current custodian %s", r.Raw)
	}
	k.scalar(`UPDATE key_references SET created_by=$1 WHERE id=$2 RETURNING id::text`, tolu, gateKey)
	if r := k.Actor(tolu, "GET", "/keys", "", nil); r.Status != 200 || len(r.Items()) != 0 {
		t.Fatalf("former recorder without inspection scope %s", r.Raw)
	}
	// A revoked mandate stops commands at once.
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.revoked.v1", assignment, assignmentPayload(assignment, property, admin, "REVOKED", 2, ends))); err != nil {
		t.Fatal(err)
	}
	if r := k.Actor(admin, "GET", scope, "", nil); r.Status != 200 || len(r.Items()) > 0 || !strings.Contains(string(r.Raw), `"record_views":[]`) {
		t.Fatalf("revoked actions %d", r.Status)
	}
	if r := k.Actor(admin, "GET", "/approval-requests?mandate_id="+mandate, "", nil); r.Status != 200 || len(r.Items()) != 0 {
		t.Fatal("approval history escaped a revoked mandate")
	}
	if r := k.Actor(admin, "GET", "/approval-requests/"+usedApproval, "", nil); r.Status != 403 && r.Status != 404 {
		t.Fatal("former manager read a consumed approval")
	}
	if d := cmd(admin, "c-after", "MAINTENANCE_CREATE", leak, ""); d.Status != 403 {
		t.Fatalf("revoked mandate: %d %s", d.Status, d.Raw)
	}
}

// TestDelegatedCommandsAgainstBusinessSource sends a typed command on a
// Business mandate through the signed partner channel with the organisation
// delegation and the manager account named in the body.
func TestDelegatedCommandsAgainstBusinessSource(t *testing.T) {
	k, _ := firmKit(t)
	src := newSourceDouble()
	k.Business.Reply = src.reply
	mgr := k.Account("biz-manager@pm.test")
	org, assignment, property := ids.New(), ids.New(), ids.New()
	ends := time.Now().UTC().Add(100 * 24 * time.Hour)
	deliver(t, k.Kit, domainkit.BusinessEvent{OrganisationID: org, TargetID: assignment, PropertyID: &property, Operation: "TRANSITIONED", State: "ACTIVE", Version: 2,
		Snapshot: domainkit.BusinessDetail{Domain: "manager_assignment", Kind: "PROPERTY_MANAGER", Title: "Managed letting", CounterpartyReference: k.RT.PartnerReference(mgr), EndsAt: &ends,
			Attributes: map[string]any{"capabilities": []any{"maintenance:write"}}}})
	mandate := k.scalar(`SELECT id::text FROM mandates WHERE business_assignment_id=$1`, assignment).(string)
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE mandates SET state='ACTIVE',version=version+1 WHERE id=$1`, mandate); err != nil {
		t.Fatal(err)
	}
	src.answer["MAINTENANCE_CREATE"] = committed(map[string]any{"record_id": ids.New().String()})
	r := k.Actor(mgr, "POST", "/delegated-commands", "b-1", map[string]any{"mandate_source": "BUSINESS", "mandate_id": mandate, "action": "MAINTENANCE_CREATE", "payload": map[string]any{"title": "Lift fault", "kind": "REACTIVE"}})
	if r.Status != 201 || r.Data()["state"] != "COMMITTED" {
		t.Fatalf("business command %d %s", r.Status, r.Raw)
	}
	calls := k.Business.Calls()
	last := calls[len(calls)-1]
	if last.Org != org || last.Path != domainkit.BusinessPrefix+"/delegated-commands" || last.Body["account_id"] != mgr.String() || last.Body["capability"] != "maintenance:write" {
		t.Fatalf("business envelope %+v", last)
	}
	work := ids.New()
	scope := "?mandate_source=BUSINESS&mandate_id=" + mandate
	wrong, cycle := false, false
	k.Business.Reply = func(c domaintest.Call) (int, any) {
		if !strings.Contains(c.Path, "/manager-records/") {
			return src.reply(c)
		}
		pid := property
		if wrong {
			pid = ids.New()
		}
		var rows []map[string]any
		switch {
		case strings.Contains(c.Query, "kind=assignment-options") && strings.Contains(c.Query, "reservation_id="+work.String()):
			rows = []map[string]any{{"record": "ASSIGNMENT_OPTION", "reservation_id": work}}
		case strings.Contains(c.Query, "kind=physical-rooms"):
			rows = []map[string]any{{"record": "PHYSICAL_ROOM", "room_id": work}}
		case strings.Contains(c.Query, "kind=work-orders") && strings.Contains(c.Query, "limit=1") && strings.Contains(c.Query, "cursor=next"):
			return 200, map[string]any{"property_id": pid, "delegation_id": assignment, "items": []map[string]any{{"id": work, "state": "DRAFT"}}, "page": map[string]any{"has_more": true, "next_cursor": "last"}}
		case strings.Contains(c.Query, "kind=work-orders"):
			rows = []map[string]any{{"id": work, "state": "DRAFT"}}
		case strings.Contains(c.Query, "kind=vendor-quotes") && strings.Contains(c.Query, "work_order_id="+work.String()):
			if !strings.Contains(c.Query, "cursor=next") || cycle {
				rows = []map[string]any{{"id": ids.New(), "parent_id": work, "state": "RECEIVED", "currency": "NGN", "amount_minor": 900, "starts_at": "2031-06-02T03:00:00-03:00"}}
				return 200, map[string]any{"property_id": pid, "delegation_id": assignment, "items": rows, "page": map[string]any{"has_more": true, "next_cursor": "next"}}
			}
			rows = []map[string]any{{"id": ids.New(), "parent_id": work, "state": "RECEIVED", "currency": "NGN", "amount_minor": 850, "starts_at": "2031-06-02T05:30:00Z"},
				{"id": ids.New(), "parent_id": work, "state": "RECEIVED", "currency": "NGN", "amount_minor": 850, "starts_at": "invalid"},
				{"id": ids.New(), "parent_id": ids.New(), "state": "RECEIVED"}}
		default:
			t.Errorf("unexpected Business records query %s", c.Query)
		}
		return 200, map[string]any{"property_id": pid, "delegation_id": assignment, "items": rows}
	}
	if x := k.Actor(mgr, "GET", "/maintenance"+scope+"&record_kind=WORK_ORDER", "", nil); x.Status != 200 || len(x.Data()["items"].([]any)) != 1 {
		t.Fatalf("work order read %d %s", x.Status, x.Raw)
	}
	if x := k.Actor(mgr, "GET", "/maintenance"+scope+"&record_kind=WORK_ORDER&cursor=next&limit=1", "", nil); x.Status != 200 || x.Data()["page"].(map[string]any)["next_cursor"] != "last" {
		t.Fatalf("cursor lost %d %s", x.Status, x.Raw)
	}
	for _, bad := range []string{"limit=0", "limit=101", "limit=1&limit=5", "cursor=", "cursor=a&cursor=b", "limit=text"} {
		if x := k.Actor(mgr, "GET", "/maintenance"+scope+"&record_kind=WORK_ORDER&"+bad, "", nil); x.Status != 400 {
			t.Fatalf("invalid record page accepted %s %d", bad, x.Status)
		}
	}
	if x := k.Actor(mgr, "GET", "/maintenance"+scope+"&record_kind=other", "", nil); x.Status != 400 {
		t.Fatalf("unknown kind %d", x.Status)
	}
	if x := k.Actor(mgr, "GET", "/maintenance"+strings.Replace(scope, "BUSINESS", "OWNER", 1)+"&record_kind=WORK_ORDER", "", nil); x.Status != 400 {
		t.Fatalf("wrong source %d", x.Status)
	}
	if r := k.Actor(mgr, "GET", "/reservations"+scope+"&room_view=ROOMS", "", nil); r.Status != 403 {
		t.Fatalf("unscoped rooms %d", r.Status)
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE mandates SET capabilities=capabilities||ARRAY['pms:write','housekeeping:write'],version=version+1 WHERE id=$1`, mandate); err != nil {
		t.Fatal(err)
	}
	for suffix, want := range map[string]int{"&room_view=OPTIONS": 400, "&room_view=ROOMS&reservation_id=" + work.String(): 400, "&room_view=UNKNOWN": 400, "&room_view=ROOMS": 200, "&room_view=OPTIONS&reservation_id=" + work.String(): 200} {
		x := k.Actor(mgr, "GET", "/reservations"+scope+suffix, "", nil)
		if x.Status != want || want == 200 && len(x.Items()) != 1 {
			t.Fatalf("room scope %s %d", suffix, x.Status)
		}
	}
	quotePath := "/maintenance-quotes" + scope + "&request_id=" + work.String()
	xq := k.Actor(mgr, "GET", quotePath, "", nil)
	if xq.Status != 200 || len(xq.Data()["quotes"].([]any)) != 3 {
		t.Fatalf("quote comparison %d %s", xq.Status, xq.Raw)
	}
	for i, raw := range xq.Data()["quotes"].([]any) {
		flags := raw.(map[string]any)["flags"].([]any)
		if i == 0 && len(flags) != 0 || i == 1 && (len(flags) != 2 || flags[0] != "CHEAPEST" || flags[1] != "EARLIEST_START") || i == 2 && (len(flags) != 1 || flags[0] != "CHEAPEST") {
			t.Fatalf("quote %d: unexpected comparison %v", i, flags)
		}
	}
	cycle = true
	if x := k.Actor(mgr, "GET", quotePath, "", nil); x.Status != 503 {
		t.Fatal("partial quote comparison after cyclic cursor", x.Status)
	}
	cycle = false
	wrong = true
	if x := k.Actor(mgr, "GET", quotePath, "", nil); x.Status != 503 {
		t.Fatalf("wrong property %d", x.Status)
	}
	k.Business.Reply = src.reply
	// High-risk actions need a recent step-up before anything is sent.
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE mandates SET capabilities=array_append(capabilities,'residential:write'),version=version+1 WHERE id=$1`, mandate); err != nil {
		t.Fatal(err)
	}
	if d := k.Actor(mgr, "POST", "/delegated-commands", "b-mfa", map[string]any{"mandate_source": "BUSINESS", "mandate_id": mandate, "action": "AGREEMENT_SIGN", "payload": map[string]any{"agreement_id": ids.New()}}); d.Status != 403 || errCode(d) != "STEP_UP_REQUIRED" {
		t.Fatalf("step-up for a high-risk action: %d %s", d.Status, d.Raw)
	}
	if d := k.Actor(mgr, "POST", "/delegated-commands", "b-2", map[string]any{"mandate_source": "BUSINESS", "mandate_id": mandate, "action": "LAND_INSPECT", "payload": map[string]any{"observations": "Fence down"}}); d.Status != 422 || errCode(d) != "ACTION_NOT_SUPPORTED_BY_SOURCE" {
		t.Fatalf("business cannot delegate land: %d %s", d.Status, d.Raw)
	}
	if d := k.Actor(k.Account("stranger@pm.test"), "POST", "/delegated-commands", "x-1", map[string]any{"mandate_source": "BUSINESS", "mandate_id": mandate, "action": "MAINTENANCE_CREATE", "payload": map[string]any{"title": "x"}}); d.Status != 404 {
		t.Fatalf("another manager's mandate: %d", d.Status)
	}
}
