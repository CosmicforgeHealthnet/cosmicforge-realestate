package domaintest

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

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/jwt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Links checks linked accounts of one application against recording doubles of
// the registry and of Notification. The two sides are proved together with
// real processes in tests/e2e.
type Links struct {
	T       *testing.T
	Service *domainkit.AccountLinks
	Self    platform.Service
	Key     jwt.SigningKey
	// Call acts as a signed-in person.
	Call func(who domainkit.LinkActor, method, path, key string, body any) Response
	// Who is signed in; Email and Phone are their contact points.
	Who          domainkit.LinkActor
	Email, Phone string
	// Suspend makes the account inactive.
	Suspend func()

	mu       sync.Mutex
	calls    []Call
	alerts   []map[string]any
	outcomes []map[string]any
	reply    map[string]any
	assigned string
}

// AccountLinks checks linked accounts of a service that uses domain_accounts.
// call replaces how the signed-in person is named, where a service reads more
// than the gateway's delegation.
func AccountLinks(k *Kit, who domainkit.LinkActor, email, phone string, call ...func(who domainkit.LinkActor, method, path, key string, body any) Response) {
	k.T.Helper()
	l := &Links{T: k.T, Service: k.RT.Links, Self: k.RT.Cfg.Service, Key: testkit.SigningKey(k.T, string(k.RT.Cfg.Service)+"-test"), Who: who, Email: email, Phone: phone,
		Call: func(who domainkit.LinkActor, method, path, key string, body any) Response {
			return k.ActorSession(who.Account, who.Session, method, path, key, body)
		},
		Suspend: func() {
			if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE domain_accounts SET status='SUSPENDED' WHERE id=$1`, who.Account); err != nil {
				k.T.Fatal(err)
			}
		}}
	if len(call) == 1 {
		l.Call = call[0]
	}
	l.Run()
}

func (l *Links) connect(peer platform.Service, reply func(Call) (int, any)) *httpx.Client {
	l.T.Helper()
	registry := serviceauth.NewRegistry()
	if err := registry.Add(l.Self, l.Key.KID, l.Key.PublicKey()); err != nil {
		l.T.Fatal(err)
	}
	signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: l.Self, Key: l.Key})
	if err != nil {
		l.T.Fatal(err)
	}
	f := &FakeBusiness{t: l.T, verifier: verifierFor(l.T, registry, peer), Reply: reply}
	f.server = httptest.NewServer(f)
	l.T.Cleanup(f.server.Close)
	c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: f.server.URL, Audience: string(peer), Tokens: signer, Timeout: 5 * time.Second, MaxAttempts: 1})
	if err != nil {
		l.T.Fatal(err)
	}
	return c
}

func (l *Links) registry(c Call) (int, any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, c)
	path := strings.TrimPrefix(c.Path, "/internal/v1/ownesto")
	now := time.Now().UTC()
	request := map[string]any{"id": ids.New(), "direction": "OUTGOING", "state": "PENDING", "product": c.Body["target_product"], "lookup_kind": c.Body["lookup_kind"], "purpose": "p", "scopes": []string{"profile.basic"}, "consent_hash": "h", "version": 1, "created_at": now, "expires_at": now}
	switch {
	case c.Method == http.MethodPut:
		return 200, map[string]any{"ownesto_id": l.assigned}
	case path == "/alerts/claim":
		out := l.alerts
		l.alerts = nil
		return 200, out
	case strings.HasSuffix(path, "/outcome"):
		l.outcomes = append(l.outcomes, c.Body)
		return 204, nil
	case path == "/link-requests":
		return 202, request
	case strings.HasSuffix(path, "/approve"), strings.HasPrefix(path, "/links/"):
		return 200, map[string]any{"id": ids.New(), "product": "property-operations", "ownesto_id": "ABCDEFGH23", "scopes": []string{"profile.basic"}, "state": "ACTIVE", "sharing": "OPEN", "version": 1, "approved_at": now}
	case c.Method == http.MethodPost:
		return 200, request
	}
	return 200, []any{}
}

func (l *Links) notices(Call) (int, any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return 200, l.reply
}

func (l *Links) last(method, path string) Call {
	l.T.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range slices.Backward(l.calls) {
		if c.Method == method && strings.HasSuffix(c.Path, path) {
			return c
		}
	}
	l.T.Fatalf("the registry was not asked: %s %s", method, path)
	return Call{}
}

func (l *Links) want(status int, code string, method, path string, body any) Response {
	l.T.Helper()
	res := l.Call(l.Who, method, path, ids.New().String(), body)
	got, _ := res.Body["error"].(map[string]any)
	if res.Status != status || code != "" && got["code"] != code {
		l.T.Fatalf("%s %s: got %d %s, want %d %s", method, path, res.Status, res.Raw, status, code)
	}
	return res
}

func (l *Links) sweep() {
	l.T.Helper()
	if err := l.Service.Sweep(context.Background()); err != nil {
		l.T.Fatal(err)
	}
}

// Run checks everything that this side answers for.
func (l *Links) Run() {
	t, s, ctx := l.T, l.Service, context.Background()
	t.Helper()
	l.assigned = "K7M2X9Q4BR"
	real := s.Now
	codes := &Codes{}
	s.Registry, s.Notices, s.Codes = nil, nil, codes

	// The registry is away: the person is signed in all the same.
	if v := l.want(200, "", "GET", "/me/ownesto-id", nil).Data(); v["status"] != "PENDING" || v["can_link"] != false || v["ownesto_id"] != "" {
		t.Fatalf("without the registry: %v", v)
	}
	ask := map[string]any{"target_product": "admin", "ownesto_id": "ABCDEFGH23", "purpose": "See my purchases", "scopes": []string{"profile.basic"}}
	for _, p := range []platform.Domain{"marketplace", "property-operations"} {
		if p != s.Domain {
			ask["target_product"] = p
		}
	}
	l.want(503, "", "POST", "/link-requests", ask)

	s.Registry, s.Notices = l.connect(platform.VerificationService, l.registry), l.connect(platform.NotificationService, l.notices)
	l.sweep()
	if v := l.want(200, "", "GET", "/me/ownesto-id", nil).Data(); v["status"] != "ASSIGNED" || v["ownesto_id"] != l.assigned || v["can_link"] != true {
		t.Fatalf("after the first report: %v", v)
	}
	report := l.last("PUT", "/accounts/"+l.Who.Account.String()).Body
	if report["state"] != "ACTIVE" || report["email"] != l.Email || report["display_name"] == "" {
		t.Fatalf("report: %v", report)
	}
	if report["phone"] != nil && report["phone"] != l.Phone {
		t.Fatalf("an unconfirmed number was reported: %v", report)
	}
	first := report["revision"].(float64)
	if _, err := s.Pool.Exec(ctx, `UPDATE ownesto_profiles SET ownesto_id='ZZZZZZZZ22' WHERE account_id=$1`, l.Who.Account); err == nil {
		t.Fatal("an Ownesto ID was changed")
	}

	// Asking: by identifier, by the person's own address, by another one only
	// after a code sent there.
	res := l.want(202, "", "POST", "/link-requests", ask)
	sent := l.last("POST", "/link-requests")
	proof, _ := sent.Body["proof"].(map[string]any)
	if sent.Body["subject_id"] != l.Who.Account.String() || sent.Actor != l.Who.Account || sent.Body["lookup_kind"] != "OWNESTO_ID" || proof["reference"] == "" || strings.Contains(string(res.Raw), "proof") {
		t.Fatalf("request: %+v", sent)
	}
	delete(ask, "ownesto_id")
	l.want(400, "INVALID_REQUEST", "POST", "/link-requests", ask)
	ask["email"] = strings.ToUpper(l.Email)
	l.want(202, "", "POST", "/link-requests", ask)
	other := "other.address@linked.test"
	ask["email"] = other
	l.want(403, "CONTACT_NOT_CONFIRMED", "POST", "/link-requests", ask)
	c := l.want(202, "", "POST", "/link-requests/contact-codes", map[string]any{"email": other}).Data()["challenge_id"]
	l.want(429, "CODE_RECENTLY_SENT", "POST", "/link-requests/contact-codes", map[string]any{"email": other})
	s.Drain()
	messages := codes.Sent(other)
	if len(messages) != 1 || messages[0].Template != "account.link_code" || messages[0].Account == l.Who.Account {
		t.Fatalf("code: %+v", messages)
	}
	ask["contact_challenge_id"] = c
	l.want(403, "CONTACT_NOT_CONFIRMED", "POST", "/link-requests", ask)
	l.want(400, "INVALID_OR_EXPIRED_CODE", "POST", "/link-requests/contact-codes/verify", map[string]any{"challenge_id": c, "code": "x"})
	l.want(200, "", "POST", "/link-requests/contact-codes/verify", map[string]any{"challenge_id": c, "code": messages[0].Variables["code"]})
	l.want(202, "", "POST", "/link-requests", ask)
	ask["email"] = "third.address@linked.test"
	l.want(403, "CONTACT_NOT_CONFIRMED", "POST", "/link-requests", ask)

	// Approving needs a confirmation from moments ago; ending a link does not.
	id := ids.New().String()
	answer := map[string]any{"version": 1, "consent_hash": strings.Repeat("a", 64)}
	l.want(200, "", "POST", "/link-requests/"+id+"/approve", answer)
	if b := l.last("POST", "/approve").Body; b["proof"] == nil || b["consent_hash"] != answer["consent_hash"] {
		t.Fatalf("approval: %v", b)
	}
	s.Now = func() time.Time { return real().Add(time.Hour) }
	l.want(403, "STEP_UP_REQUIRED", "POST", "/link-requests/"+id+"/approve", answer)
	l.want(403, "STEP_UP_REQUIRED", "POST", "/link-requests/contact-codes", map[string]any{"email": other})
	l.want(200, "", "POST", "/link-requests/"+id+"/reject", map[string]any{"version": 1})
	l.want(200, "", "POST", "/account-links/"+id+"/revoke", map[string]any{"version": 1})
	if r := l.Call(l.Who, "POST", "/account-links/nothing/revoke", "k", map[string]any{"version": 1}); r.Status != 404 && r.Status != 400 {
		t.Fatalf("a link without an identifier: %d %s", r.Status, r.Raw)
	}
	s.Now = real
	if r := l.Call(l.Who, "POST", "/account-links/"+id+"/report", "", map[string]any{"version": 1}); r.Status != 400 {
		t.Fatalf("a command without a key: %d %s", r.Status, r.Raw)
	}
	for _, path := range []string{"/account-links", "/account-links/history", "/account-links/notices", "/link-requests?direction=incoming"} {
		l.want(200, "", "GET", path, nil)
	}
	if r := l.Call(domainkit.LinkActor{}, "GET", "/account-links", "", nil); r.Status != 401 && r.Status != 403 {
		t.Fatalf("nobody in particular read links: %d", r.Status)
	}

	// Messages go to today's contact point and never claim more than is known.
	n := ids.New()
	alert := func(channel string, sent *ids.ID) map[string]any {
		return map[string]any{"id": ids.New(), "subject_id": l.Who.Account, "ownesto_id": l.assigned, "channel": channel, "state": "QUEUED", "action": "APPROVED", "request_id": ids.New(), "link_id": ids.New(), "other_product": "property-operations", "other_ownesto_id": "ABCDEFGH23", "occurred_at": real(), "attempts": 0, "notification_id": sent}
	}
	delivery := func(status, receipt string) map[string]any {
		return map[string]any{"notification_id": n, "deliveries": []any{map[string]any{"channel": "EMAIL", "status": status, "receipt_status": receipt}}, "suppressed": []any{}}
	}
	for _, try := range []struct {
		channel string
		sent    *ids.ID
		reply   map[string]any
		state   string
		reason  string
	}{
		{"EMAIL", nil, delivery("QUEUED", "NONE"), "QUEUED", ""},
		{"EMAIL", &n, delivery("SENT", "NONE"), "SENT", ""},
		{"EMAIL", &n, delivery("SENT", "DELIVERED"), "DELIVERED", ""},
		{"EMAIL", &n, delivery("SENT", "BOUNCED"), "FAILED", "BOUNCED"},
		{"EMAIL", &n, delivery("FAILED_FINAL", "NONE"), "FAILED", "PROVIDER_REFUSED"},
		{"EMAIL", nil, map[string]any{"notification_id": n, "deliveries": []any{}, "suppressed": []any{map[string]any{"channel": "EMAIL", "reason": "NOT_CONFIGURED"}}}, "UNAVAILABLE", "NOT_CONFIGURED"},
	} {
		l.mu.Lock()
		l.alerts, l.reply, l.outcomes = []map[string]any{alert(try.channel, try.sent)}, try.reply, nil
		l.mu.Unlock()
		l.sweep()
		if len(l.outcomes) != 1 || l.outcomes[0]["state"] != try.state || try.reason != "" && l.outcomes[0]["reason"] != try.reason {
			raw, _ := json.Marshal(l.outcomes)
			t.Fatalf("%s %s: %s", try.state, try.reason, raw)
		}
	}

	// A suspension reaches the registry with the next sweep.
	l.Suspend()
	l.sweep()
	if report = l.last("PUT", "/accounts/"+l.Who.Account.String()).Body; report["state"] != "SUSPENDED" || report["revision"].(float64) <= first {
		t.Fatalf("suspension: %v", report)
	}
	var found int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM ownesto_contact_codes x WHERE x::text ILIKE '%linked.test%'`).Scan(&found); err != nil || found != 0 {
		t.Fatalf("a contact point was kept: %d %v", found, err)
	}
}
