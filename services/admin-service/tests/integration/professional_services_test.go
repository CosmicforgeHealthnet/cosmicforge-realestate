package integration

import (
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/totp"
)

// practice is a double of professional-services-service. It keeps the calls
// and one payout that waits for a withdrawal approval.
type practice struct {
	mu     sync.Mutex
	calls  []map[string]any
	payout map[string]any
}

func (p *practice) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body := map[string]any{}
	_ = json.NewDecoder(r.Body).Decode(&body)
	claims := map[string]any{}
	if parts := strings.Split(r.Header.Get("Authorization"), "."); len(parts) == 3 {
		raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
		_ = json.Unmarshal(raw, &claims)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, map[string]any{"method": r.Method, "path": r.URL.Path, "query": r.URL.RawQuery, "body": body, "claims": claims, "key": r.Header.Get("Idempotency-Key")})
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/internal/v1/professionals/institutions/"+ids.Nil.String()+"/decision" || body["reason"] == "refuse this" {
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "STALE_VERSION", "message": "The record changed."}})
		return
	}
	data := map[string]any{"ok": true}
	if r.Method == "GET" && strings.Contains(r.URL.Path, "/payouts/") {
		data = p.payout
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}

func (p *practice) last() map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.calls) == 0 {
		return map[string]any{}
	}
	return p.calls[len(p.calls)-1]
}

func (p *practice) count() int { p.mu.Lock(); defer p.mu.Unlock(); return len(p.calls) }

// TestProfessionalServicesOversight: a named administrator with the right
// role and a fresh second factor decides; the owning service gets the
// person's signed identity; a payout approval binds the exact facts.
func TestProfessionalServicesOversight(t *testing.T) {
	line, wallet, account, payout := ids.New(), ids.New(), ids.New(), ids.New()
	ps := &practice{payout: map[string]any{"id": payout, "state": "APPROVED", "amount_minor": 900000, "currency": "NGN", "line_id": line, "wallet_id": wallet, "payout_account_id": account, "approval_chain_ref": "professional-payout:" + payout.String(), "branch_project_ref": "professional-charge:x", "work_mandate_ref": "m-1"}}
	pay := &accountOwner{}
	psSrv, paySrv := httptest.NewServer(ps), httptest.NewServer(pay)
	t.Cleanup(psSrv.Close)
	t.Cleanup(paySrv.Close)
	sealer, _ := totp.NewSealer("mfa-test", []byte("0123456789abcdef0123456789abcdef"))
	clk := &clock{now: time.Now().UTC()}
	k := domaintest.New(t, platform.AdminService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Now = clk.Now
		client := func(url string, aud platform.Service) *httpx.Client {
			c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: url, Audience: string(aud), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
			if err != nil {
				t.Fatal(err)
			}
			return c
		}
		return usecases.NewWith(rt, usecases.Deps{Sealer: sealer, Payment: client(paySrv.URL, platform.PaymentService), Subjects: map[platform.Service]*httpx.Client{platform.ProfessionalServicesService: client(psSrv.URL, platform.ProfessionalServicesService)}})
	})
	sup, rev, nobody := k.Account("supervisor@admin.test"), k.Account("reviewer@admin.test"), k.Account("nobody@admin.test")
	en := k.Actor(sup, "POST", "/mfa/enrol", "", nil)
	secret, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(en.Data()["secret"].(string))
	k.Actor(sup, "POST", "/mfa/confirm", "", map[string]any{"code": clk.code(secret)})
	stepUp := func(path, key string, body any) domaintest.Response {
		return k.ActorWithHeaders(sup, "POST", path, key, body, map[string]string{usecases.HeaderMFA: clk.code(secret)})
	}
	if r := stepUp("/accounts/"+rev.String()+"/roles", "g1", map[string]any{"roles": []string{"REVIEWER"}, "reason": "Onboard reviewer"}); r.Status != 200 {
		t.Fatalf("grant %d %s", r.Status, r.Raw)
	}
	status := func(what string, r domaintest.Response, want int) {
		t.Helper()
		if r.Status != want {
			t.Fatalf("%s: %d %s, want %d", what, r.Status, r.Raw, want)
		}
	}

	// Reading needs a role; nothing outside the declared routes is reachable.
	const base = "/professional-services"
	status("no role", k.Actor(nobody, "GET", base+"/quality/complaints", "", nil), 403)
	status("undeclared", k.Actor(rev, "GET", base+"/mandates", "", nil), 404)
	status("path trick", k.Actor(rev, "GET", base+"/payouts/..%2Foperations", "", nil), 400)
	status("read", k.Actor(rev, "GET", base+"/quality/complaints?cursor=abc", "", nil), 200)
	if l := ps.last(); l["path"] != "/internal/v1/professionals/quality/complaints" || l["query"] != "cursor=abc" || l["claims"].(map[string]any)["actor_id"] != rev.String() {
		t.Fatalf("read call %v", l)
	}

	// A decision needs a supervisor and a fresh code, and names the person.
	id := ids.New().String()
	verdict := map[string]any{"version": 1, "outcome": "APPROVED", "reason": "Licence was checked", "decision_reference": "ADM-1"}
	n := ps.count()
	status("reviewer decides", k.Actor(rev, "POST", base+"/institutions/"+id+"/decision", "d0", verdict), 403)
	status("no code", k.Actor(sup, "POST", base+"/institutions/"+id+"/decision", "d0", verdict), 403)
	if ps.count() != n {
		t.Fatal("an unauthorised decision reached the owner")
	}
	status("decide", stepUp(base+"/institutions/"+id+"/decision", "d1", verdict), 200)
	l := ps.last()
	claims := l["claims"].(map[string]any)
	if l["path"] != "/internal/v1/professionals/institutions/"+id+"/decision" || claims["actor_id"] != sup.String() || claims["actor_domain"] != "admin" || l["body"].(map[string]any)["decision_reference"] != "ADM-1" {
		t.Fatalf("decision call %v", l)
	}
	n = ps.count()
	status("replay", stepUp(base+"/institutions/"+id+"/decision", "d1", verdict), 200)
	if ps.count() != n {
		t.Fatal("a replayed decision was sent again")
	}
	status("owner refuses", stepUp(base+"/restrictions", "d2", map[string]any{"reason": "refuse this"}), 409)
	status("price without finance role", stepUp(base+"/commercial/plans", "d3", map[string]any{}), 403)

	// Payout: review, second person, Payment first, then the practice.
	c := k.Actor(rev, "POST", base+"/payouts/"+payout.String()+"/review", "p1", nil)
	status("open", c, 201)
	cid := c.Data()["id"].(string)
	status("claim", k.Actor(rev, "POST", "/cases/"+cid+"/claim", "p2", map[string]any{}), 200)
	status("propose", k.Actor(rev, "POST", "/cases/"+cid+"/propose", "p3", map[string]any{"outcome": "APPROVED", "rationale": "Facts match the ledger"}), 200)
	ps.payout["payout_account_id"] = ids.New()
	status("changed destination", stepUp("/cases/"+cid+"/decide", "p4", map[string]any{"rationale": "Checked against Payment"}), 409)
	if pay.last() != nil {
		t.Fatal("Payment approved a changed payout")
	}
	ps.payout["payout_account_id"] = account
	status("decide payout", stepUp("/cases/"+cid+"/decide", "p5", map[string]any{"rationale": "Checked against Payment"}), 200)
	a := pay.last()
	who, _ := a["approvers"].([]any)
	if a["approval_id"] != cid || a["line_id"] != line.String() || a["branch_project_ref"] != "professional-charge:x" || a["work_mandate_ref"] != "m-1" || len(who) != 2 || who[0] == who[1] {
		t.Fatalf("approval %v", a)
	}
	if l = ps.last(); l["path"] != "/internal/v1/professionals/payouts/"+payout.String()+"/approval" || l["body"].(map[string]any)["approval_id"] != cid || l["body"].(map[string]any)["approve"] != true {
		t.Fatalf("told the practice %v", l)
	}
}
