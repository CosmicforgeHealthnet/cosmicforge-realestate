package integration

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/centraladmin"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// headquarters is a test double of Centralized Admin: it signs requests the
// way the reference implementation does (its own vectors are checked in
// internal/centraladmin). No real Centralized Admin is involved.
type headquarters struct {
	*office
	c        *centraladmin.Config
	services []byte
	people   []byte
}

func newHeadquarters(t *testing.T, commands ...string) *headquarters {
	hq := &headquarters{services: bytes.Repeat([]byte("s"), 32), people: bytes.Repeat([]byte("d"), 32)}
	seed := sha256.Sum256([]byte("test signer"))
	end := time.Now().Add(24 * time.Hour)
	hq.c = &centraladmin.Config{InstanceID: "realestate-admin-test-1", Environment: "test", Market: "NG", Build: "0123456789abcdef", Revision: 1, SigningKeyID: "manifest-1", SigningKey: ed25519.NewKeyFromSeed(seed[:]),
		ServiceKeys: map[string]centraladmin.Key{"svc-1": {ServiceID: centraladmin.Caller, Secret: hq.services, NotAfter: end}}, Delegations: map[string]centraladmin.Key{"del-1": {Secret: hq.people, NotAfter: end}},
		Commands: commands, Collector: ids.New()}
	if err := hq.c.Check(); err != nil {
		t.Fatal(err)
	}
	hq.office = newOffice(t, hq.c)
	return hq
}

func sign(key []byte, message string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(message))
	return m.Sum(nil)
}

func hexSum(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

type reply struct {
	Status int
	Result map[string]any
	Code   string
	Reason string
	AsOf   *string `json:"as_of"`
	Cover  string
	Raw    []byte
}

func (hq *headquarters) request(method, path string, body []byte, person map[string]any) *http.Request {
	uri := centraladmin.BasePath + path
	r, _ := http.NewRequest(method, hq.Server.URL+uri, bytes.NewReader(body))
	stamp, nonce := strconv.FormatInt(hq.clk.Now().Unix(), 10), hex.EncodeToString(security.RandomBytes(16))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-CF-Service-Id", centraladmin.Caller)
	r.Header.Set("X-CF-Key-Id", "svc-1")
	r.Header.Set("X-CF-Timestamp", stamp)
	r.Header.Set("X-CF-Nonce", nonce)
	r.Header.Set("X-CF-Signature-Version", "cf-svc-v1")
	r.Header.Set("X-CF-Signature", hex.EncodeToString(sign(hq.services, strings.Join([]string{"cf-svc-v1", centraladmin.Caller, "svc-1", method, uri, stamp, nonce, hexSum(body)}, "\n"))))
	if person != nil {
		now := hq.clk.Now().Unix()
		claims := map[string]any{"iss": centraladmin.DelegationIssuer, "aud": centraladmin.ProductID + ":" + hq.c.InstanceID, "sub": "staff-42", "sid": "session-1", "iat": now, "exp": now + 30, "jti": ids.New().String(), "auth_time": now - 900, "mfa_at": now - 60,
			"bnd": hexSum([]byte(method + "\n" + uri + "\n" + hexSum(body))), "product_id": centraladmin.ProductID, "action": "operation.submit", "dataset_id": nil, "scope": map[string]any{}, "role": "OPERATOR", "grant_id": "grant-1"}
		for k, v := range person {
			claims[k] = v
		}
		payload, _ := json.Marshal(claims)
		part := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"cf-product-delegation+jwt","kid":"del-1"}`)) + "." + base64.RawURLEncoding.EncodeToString(payload)
		r.Header.Set("X-CF-Delegation", part+"."+base64.RawURLEncoding.EncodeToString(sign(hq.people, part)))
	}
	return r
}

func (hq *headquarters) send(r *http.Request) reply {
	hq.T.Helper()
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		hq.T.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var e struct {
		Result   map[string]any
		AsOf     *string `json:"as_of"`
		Coverage string
		Error    *struct{ Code, Reason string }
	}
	_ = json.Unmarshal(raw, &e)
	out := reply{Status: res.StatusCode, Result: e.Result, AsOf: e.AsOf, Cover: e.Coverage, Raw: raw}
	if e.Error != nil {
		out.Code, out.Reason = e.Error.Code, e.Error.Reason
	}
	return out
}

func (hq *headquarters) get(path string, status int) reply {
	hq.T.Helper()
	r := hq.send(hq.request("GET", path, nil, nil))
	if r.Status != status {
		hq.T.Fatalf("GET %s: %d, want %d: %s", path, r.Status, status, r.Raw)
	}
	return r
}

func (hq *headquarters) command(key, capability, kind, target string, params, person map[string]any, status int, reason string) reply {
	hq.T.Helper()
	if person == nil {
		person = map[string]any{}
	}
	body, _ := json.Marshal(map[string]any{"command_id": "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b", "idempotency_key": key, "capability_id": capability, "target": map[string]any{"type": kind, "id": target, "expected_version": nil}, "params": params, "reason_code": "FRAUD_REPORT", "case_reference": "case-9", "scope": map[string]any{}})
	r := hq.send(hq.request("POST", "/operations", body, person))
	if r.Status != status || reason != "" && r.Reason != reason {
		hq.T.Fatalf("%s: %d %s, want %d %s: %s", capability, r.Status, r.Reason, status, reason, r.Raw)
	}
	return r
}

// Without an enrolment there is no such interface at all.
func TestCentralizedAdminIsOff(t *testing.T) {
	hq := &headquarters{office: newOffice(t), c: &centraladmin.Config{InstanceID: "realestate-admin-test-1"}, services: make([]byte, 32)}
	for _, path := range []string{"/health/live", "/manifest", "/events", "/sync/status"} {
		if r := hq.send(hq.request("GET", path, nil, nil)); r.Status != 404 {
			t.Errorf("%s answers %d without an enrolment", path, r.Status)
		}
	}
	if err := hq.App.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	var kept int
	if err := hq.RT.Pool.QueryRow(t.Context(), "SELECT count(*) FROM central_events").Scan(&kept); err != nil || kept != 0 {
		t.Fatal(kept, err)
	}
}

func TestCentralizedAdminTotals(t *testing.T) {
	hq := newHeadquarters(t)
	hq.double.answer = func(a asked) (int, any) {
		if a.Service == "payment-service" && strings.Contains(a.Path, "/refunds/") {
			return 503, map[string]any{"error": map[string]any{"code": "SERVICE_UNAVAILABLE"}}
		}
		return 200, map[string]any{"data": map[string]any{"items": []any{map[string]any{"state": "A", "count": 3}, map[string]any{"state": "B", "count": 4}}}}
	}
	if r := hq.get("/health/ready", 200); !bytes.Contains(r.Raw, []byte("READY")) {
		t.Fatal(string(r.Raw))
	}
	// Who asks.
	if res, err := http.Get(hq.Server.URL + centraladmin.BasePath + "/manifest"); err != nil || res.StatusCode != 401 {
		t.Fatal("unsigned", res.StatusCode, err)
	}
	once := hq.request("GET", "/manifest", nil, nil)
	if r := hq.send(once); r.Status != 200 || r.Result["signature"] == nil {
		t.Fatal(r.Status, string(r.Raw))
	}
	if r := hq.send(once); r.Status != 401 {
		t.Fatal("a request was answered twice", r.Status)
	}
	hq.get("/capabilities", 200)
	hq.get("/datasets", 200)
	hq.get("/datasets/administration.nothing/snapshots", 404)
	hq.get("/datasets/administration.payments/snapshots?all=1", 400)

	// Nothing counted yet is not zero.
	if r := hq.get("/datasets/administration.payments/snapshots", 503); r.Reason != "NO_SOURCE_OBSERVATION" {
		t.Fatal(r.Reason)
	}
	page := "/events?dataset_id=administration.payments&partition_key=NG"
	hq.get(page, 503)
	if r := hq.get("/sync/status", 200); r.Cover != "NONE" || r.AsOf != nil {
		t.Fatal(string(r.Raw))
	}

	count := func() {
		t.Helper()
		if err := hq.App.Sweep(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	count()
	calls := hq.double.count()
	count() // once an hour is enough
	if hq.double.count() != calls || calls < len(catalogue.Views) {
		t.Fatal("counted", calls, hq.double.count())
	}
	r := hq.get(page+"&limit=100", 200)
	events := r.Result["events"].([]any)
	if r.Cover != "PARTIAL" || r.AsOf == nil || float64(len(events)) != r.Result["head_sequence"] {
		t.Fatal(string(r.Raw))
	}
	missing := 0
	for i, e := range events {
		p := e.(map[string]any)["payload"].(map[string]any)
		if e.(map[string]any)["sequence"] != float64(i+1) {
			t.Fatal("the stream has a gap")
		}
		if p["metric_id"] == "payment-service.refunds" {
			missing++
			if p["value"] != nil || p["value_state"] != "UNAVAILABLE" {
				t.Fatal("a total that was not observed is given as", p["value"])
			}
		} else if p["value"] != float64(7) {
			t.Fatal(p)
		}
	}
	if missing != 1 {
		t.Fatal("missing", missing)
	}
	if path := os.Getenv("CF_CENTRAL_EVENTS"); path != "" { // for the reference validator
		if err := os.WriteFile(path, r.Raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if r = hq.get("/datasets/administration.owners/snapshots", 200); r.Cover != "COMPLETE" || r.Result["complete"] != true {
		t.Fatal(string(r.Raw))
	}
	hq.clk.now = hq.clk.now.Add(time.Hour)
	count()
	if r = hq.get(page+"&after_sequence="+strconv.Itoa(len(events)), 200); len(r.Result["events"].([]any)) != min(50, len(events)) || r.Result["head_sequence"] != float64(2*len(events)) {
		t.Fatal(string(r.Raw))
	}

	ack := func(sequence, status int) reply {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"dataset_id": "administration.payments", "partition_key": "NG", "sequence": sequence})
		r := hq.send(hq.request("POST", "/events/ack", body, nil))
		if r.Status != status {
			t.Fatalf("ack %d: %d %s", sequence, r.Status, r.Raw)
		}
		return r
	}
	ack(5, 200)
	if r = ack(2, 200); r.Result["acknowledged_sequence"] != float64(5) {
		t.Fatal("an acknowledgement was taken back", string(r.Raw))
	}
	ack(10_000, 409)
	var trail int
	if err := hq.RT.Pool.QueryRow(t.Context(), "SELECT count(*) FROM audit_events WHERE action='central.accessed'").Scan(&trail); err != nil || trail < 10 {
		t.Fatal(trail, err)
	}
}

func TestCentralizedAdminCommands(t *testing.T) {
	hq := newHeadquarters(t, "companies.decide")
	manager, analyst, clerk := hq.person("manager@admin.test", "PLATFORM_ADMIN"), hq.person("analyst@admin.test", "FRAUD_ANALYST"), hq.person("clerk@admin.test", "SUPPORT")
	company, params := ids.New().String(), map[string]any{"decision": "SUSPEND", "reason": "Forged company papers", "reference": "central-1"}
	link := func(who ids.ID, ref string, status int) {
		t.Helper()
		hq.do(manager, "POST", "/staff/"+who.String()+"/central-identity", map[string]any{"staff_ref": ref, "reason": "Works for headquarters"}, status)
	}
	send := func(key string, person map[string]any, status int, reason string) reply {
		t.Helper()
		return hq.command(key+"-0123456789abcdef", "companies.decide", "companies", company, params, person, status, reason)
	}
	// What is not activated is refused and remembered; what is not signed for
	// a person who proved a second factor just now is refused as well.
	hq.command("other-0123456789abcdef", "owners.account.suspend", "owners", company, params, nil, 403, "COMMAND_NOT_ACTIVATED")
	hq.command("none-0123456789abcdef", "owners.account.explode", "owners", company, params, nil, 404, "UNKNOWN_CAPABILITY")
	if r := hq.send(hq.request("POST", "/operations", []byte("{}"), nil)); r.Status != 403 || r.Reason != "DELEGATION_REQUIRED" {
		t.Fatal(string(r.Raw))
	}
	send("stale", map[string]any{"mfa_at": hq.clk.Now().Unix() - 600}, 403, "RECENT_MFA_REQUIRED")
	send("nofactor", map[string]any{"mfa_at": nil}, 403, "RECENT_MFA_REQUIRED")
	send("wrongaction", map[string]any{"action": "metric.read"}, 403, "ACTION_NOT_DELEGATED")
	send("wrongproduct", map[string]any{"product_id": "karryam"}, 403, "DELEGATION_INVALID")
	send("unlinked", nil, 403, "STAFF_NOT_LINKED")
	if hq.double.count() != 0 {
		t.Fatal("a refused command reached a service")
	}

	hq.do(clerk, "POST", "/staff/"+analyst.String()+"/central-identity", map[string]any{"staff_ref": "staff-42", "reason": "Not mine to do"}, 403)
	link(clerk, "staff-42", 200)
	link(analyst, "staff-42", 409)
	if r := send("clerk", nil, 200, ""); r.Result["state"] != "FAILED" || r.Result["outcome"] != "PERMISSION_DENIED" || hq.double.count() != 0 {
		t.Fatal("a command gave its sender a power they lack", string(r.Raw))
	}
	link(clerk, "", 200)
	link(analyst, "staff-42", 200)

	// Unknown outcome, then the same operation again: once at the owner's.
	fail := true
	hq.double.answer = func(asked) (int, any) {
		if fail {
			return 503, map[string]any{"error": map[string]any{"code": "SERVICE_UNAVAILABLE"}}
		}
		return 200, map[string]any{"data": map[string]any{"ok": true}}
	}
	send("suspend", nil, 503, "OUTCOME_UNKNOWN")
	first := hq.double.last(t)
	fail = false
	r := send("suspend", nil, 200, "")
	if r.Result["state"] != "SUCCEEDED" || r.Result["outcome"] != "DONE" {
		t.Fatal(string(r.Raw))
	}
	again := hq.double.last(t)
	if again.Key != first.Key || again.Body["decision"] != "SUSPEND" || !strings.Contains(again.Path, company) {
		t.Fatal(first, again)
	}
	calls := hq.double.count()
	if x := send("suspend", nil, 200, ""); x.Result["operation_id"] != r.Result["operation_id"] || hq.double.count() != calls {
		t.Fatal("a repeated command ran again")
	}
	params["decision"] = "RELEASE"
	send("suspend", nil, 409, "IDEMPOTENCY_KEY_REUSED")

	id := r.Result["operation_id"].(string)
	if x := hq.get("/operations/"+id, 200); x.Result["state"] != "SUCCEEDED" {
		t.Fatal(string(x.Raw))
	}
	if x := hq.get("/audit/"+id, 200); x.Result["staff_ref"] != "staff-42" || x.Result["reason_code"] != "FRAUD_REPORT" {
		t.Fatal(string(x.Raw))
	}
	hq.get("/operations/"+ids.New().String(), 404)
	// The person's own history here shows it, like any other action.
	var acted, rejected int
	if err := hq.RT.Pool.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM audit_events WHERE action='administration.acted' AND actor_id=$1),(SELECT count(*) FROM central_operations WHERE state='REJECTED')", analyst).Scan(&acted, &rejected); err != nil || acted != 1 || rejected != 6 {
		t.Fatal("acted", acted, "rejected", rejected, err)
	}
	// Suspended here means no power there.
	hq.do(manager, "POST", "/staff/"+analyst.String()+"/suspend", map[string]any{"reason": "Left the company"}, 200)
	send("after", nil, 403, "STAFF_NOT_LINKED")
	if _, err := hq.RT.Pool.Exec(t.Context(), "DELETE FROM central_operations"); err == nil {
		t.Fatal("the history of commands can be erased")
	}
}
