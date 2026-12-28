package service

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/totp"
)

const password = "correct horse battery"

// world runs the composed service. Notification, Verification and the other
// counterparts are signed recording doubles here: these tests prove this
// service's own rules. Cross-service journeys run real processes in
// tests/e2e.
type world struct {
	*domaintest.Kit
	mu           sync.Mutex
	mail         *domaintest.FakeBusiness
	verification *domaintest.FakeBusiness
	cases        map[string]*vcase
	env          map[string]string
	seq          int
	now          time.Duration
	media        map[string]map[string]any
}

// vcase is a case at the Verification double.
type vcase struct {
	body    map[string]any
	status  string
	expires time.Time
}

func newWorld(t *testing.T, more ...func(*world, map[string]string)) *world {
	t.Helper()
	w := &world{cases: map[string]*vcase{}, media: map[string]map[string]any{}}
	w.Kit = domaintest.New(t, platform.ProfessionalServicesService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		app, err := Configure(rt)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(app.Close)
		return app
	}, func(k *domaintest.Kit) {
		w.Kit = k
		env := map[string]string{"PROFESSIONAL_MFA_ENCRYPTION_KEY": base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))}
		w.mail, env["NOTIFICATION_SERVICE_URL"] = k.NewRecorder(platform.NotificationService, func(domaintest.Call) (int, any) {
			return 201, map[string]any{"notification_id": ids.New()}
		})
		w.verification, env["VERIFICATION_SERVICE_URL"] = k.NewRecorder(platform.VerificationService, w.verify)
		for _, f := range more {
			f(w, env)
		}
		w.env = env
		k.RT.Cfg.Loader = config.FromMap(env)
		base := k.RT.Now
		k.RT.Now = func() time.Time { return base().Add(w.now) }
	})
	return w
}

func (w *world) verify(c domaintest.Call) (int, any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	parts := strings.Split(strings.TrimPrefix(c.Path, "/internal/v1/verifications"), "/")
	if len(parts) < 2 {
		for id, v := range w.cases { // idempotent create
			if v.body["caller_reference"] == c.Body["caller_reference"] && v.status == "DRAFT" {
				return 201, map[string]any{"verification_id": id}
			}
		}
		id := ids.New().String()
		w.cases[id] = &vcase{body: c.Body, status: "DRAFT"}
		return 201, map[string]any{"verification_id": id}
	}
	v := w.cases[parts[1]]
	if v == nil {
		return 404, nil
	}
	if len(parts) == 3 && parts[2] == "submit" {
		v.status = "PROCESSING"
	}
	out := map[string]any{"verification_id": parts[1], "verification_type": v.body["verification_type"], "caller_reference": v.body["caller_reference"], "subject": v.body["subject"], "status": v.status}
	if !v.expires.IsZero() {
		out["expires_at"] = v.expires
	}
	return 200, out
}

// decide settles every open case like the Verification Service would.
func (w *world) decide(status string, valid time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, v := range w.cases {
		if v.status == "PROCESSING" {
			v.status, v.expires = status, w.RT.Now().Add(valid)
		}
	}
}

// person is a signed-in professional.
type person struct {
	w              *world
	id, session    ids.ID
	email          string
	secret         []byte
	refresh, token string
	step           int64
}

func (w *world) public(method, path string, body any) domaintest.Response {
	return w.Actor(ids.Nil, method, path, "", body)
}

// code waits for the emailed code.
func (w *world) code(email string) string {
	w.T.Helper()
	for range 200 {
		if c := domaintest.LastCode(w.mail.Calls(), email); c != "" {
			return c
		}
		time.Sleep(10 * time.Millisecond)
	}
	w.T.Fatalf("no code for %s", email)
	return ""
}

// signUp registers and confirms through the public API.
func (w *world) signUp(name string) *person {
	w.T.Helper()
	p := &person{w: w, email: name + "@pro.test"}
	res := w.public("POST", "/auth/register", map[string]any{"email": p.email, "password": password, "display_name": "Pro " + name})
	want(w.T, res, 201, "")
	res = w.public("POST", "/auth/verify-email", map[string]any{"email": p.email, "password": password, "code": w.code(p.email)})
	want(w.T, res, 200, "")
	p.adopt(res)
	return p
}

func (p *person) adopt(r domaintest.Response) {
	d := r.Data()
	p.id, p.session = ids.MustParse(d["account_id"].(string)), ids.MustParse(d["session_id"].(string))
	p.refresh, p.token = d["refresh_token"].(string), d["access_token"].(string)
}

func (p *person) do(method, path string, body any) domaintest.Response {
	p.w.T.Helper()
	p.w.mu.Lock()
	p.w.seq++
	key := fmt.Sprintf("key-%06d", p.w.seq)
	p.w.mu.Unlock()
	return p.w.ActorSession(p.id, p.session, method, path, key, body)
}

// ok performs a request that must succeed and returns data.
func (p *person) ok(method, path string, body any) map[string]any {
	p.w.T.Helper()
	res := p.do(method, path, body)
	if res.Status >= 300 {
		p.w.T.Fatalf("%s %s: %d %s", method, path, res.Status, res.Raw)
	}
	return res.Data()
}

// refused performs a request that must fail with code.
func (p *person) refused(status int, code, method, path string, body any) {
	p.w.T.Helper()
	want(p.w.T, p.do(method, path, body), status, code)
}

func (p *person) stepUp() {
	p.w.T.Helper()
	if p.secret == nil {
		p.ok("POST", "/auth/step-up", map[string]any{"password": password})
		return
	}
	p.ok("POST", "/auth/step-up", map[string]any{"code": p.totp()})
}

// totp returns a code that was not used before; the kit clock moves on
// because a code is accepted once.
func (p *person) totp() string {
	step := totp.Step(p.w.RT.Now())
	if step <= p.step {
		p.w.now += time.Duration(p.step-step+1) * 30 * time.Second
		step = totp.Step(p.w.RT.Now())
	}
	p.step = step
	return totp.Code(p.secret, step)
}

func (p *person) enrol() []any {
	p.w.T.Helper()
	p.stepUp()
	d := p.ok("POST", "/auth/mfa/enrol", nil)
	secret, err := base32Decode(d["secret"].(string))
	if err != nil {
		p.w.T.Fatal(err)
	}
	p.secret = secret
	return p.ok("POST", "/auth/mfa/confirm", map[string]any{"code": p.totp()})["recovery_codes"].([]any)
}

func want(t *testing.T, r domaintest.Response, status int, code string) {
	t.Helper()
	e, _ := r.Body["error"].(map[string]any)
	if r.Status != status || code != "" && e["code"] != code {
		t.Fatalf("want %d %s, got %d %s", status, code, r.Status, r.Raw)
	}
}

// qualify gives p a verified credential through the public API and the
// Verification double.
func (p *person) qualify(profession, jurisdiction string) string {
	p.w.T.Helper()
	id := p.draftCredential(profession, jurisdiction)
	p.submitCredential(id)
	p.w.decide("VERIFIED", 200*24*time.Hour)
	if s := p.ok("POST", "/credentials/"+id+"/refresh", nil)["state"]; s != "VERIFIED" {
		p.w.T.Fatalf("credential is %v", s)
	}
	return id
}

func (p *person) draftCredential(profession, jurisdiction string) string {
	p.w.T.Helper()
	return p.ok("POST", "/credentials", map[string]any{"profession": profession, "licence_number": "LIC-" + ids.New().String()[24:], "issuing_body": "Professional Council", "jurisdiction": jurisdiction, "practice_address": "1 Broad Street"})["id"].(string)
}

func (p *person) submitCredential(id string) {
	p.w.T.Helper()
	p.stepUp()
	v := p.ok("GET", "/credentials/"+id, nil)["version"]
	p.ok("POST", "/credentials/"+id+"/submit", map[string]any{"version": v, "evidence": []any{map[string]any{"media_id": ids.New(), "kind": "PROFESSIONAL_LICENSE"}}})
}

// firm registers and verifies a firm and leaves p in its workspace.
func (p *person) firm(name string) (firmID, workspaceID string) {
	p.w.T.Helper()
	firmID = p.ok("POST", "/firms", map[string]any{"kind": "CONSULTANCY", "legal_name": name, "registration_number": "RC-" + ids.New().String()[24:], "registration_country": "NG", "registered_address": "2 Marina Road"})["id"].(string)
	workspaceID = p.workspace(name)
	p.use(workspaceID)
	p.stepUp()
	p.ok("POST", "/firm/verification", map[string]any{"registration_media_id": ids.New(), "signatory_media_id": ids.New()})
	p.w.decide("VERIFIED", 300*24*time.Hour)
	if s := p.ok("POST", "/firm/verification/refresh", nil)["state"]; s != "VERIFIED" {
		p.w.T.Fatalf("firm is %v", s)
	}
	return firmID, workspaceID
}

func (p *person) workspace(name string) string {
	p.w.T.Helper()
	for _, x := range p.ok("GET", "/workspaces", nil)["items"].([]any) {
		if v := x.(map[string]any); v["name"] == name || name == "" && v["kind"] == "PERSONAL" {
			return v["id"].(string)
		}
	}
	p.w.T.Fatalf("no workspace %q", name)
	return ""
}

func (p *person) use(workspace string) {
	p.w.T.Helper()
	p.ok("POST", "/workspaces/"+workspace+"/select", nil)
}

// join invites q into p's current firm and accepts.
func (p *person) join(q *person, workspace string, roles ...string) string {
	p.w.T.Helper()
	id := p.ok("POST", "/firm/invitations", map[string]any{"email": q.email, "roles": roles})["id"].(string)
	m := q.ok("POST", "/invitations/"+id+"/accept", nil)["id"].(string)
	q.use(workspace)
	return m
}

func (w *world) sweep() {
	w.T.Helper()
	if err := w.App.Sweep(context.Background()); err != nil {
		w.T.Fatal(err)
	}
}

func (w *world) scan(sql string, args ...any) string {
	w.T.Helper()
	var s string
	if err := w.RT.Pool.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		w.T.Fatalf("%s: %v", sql, err)
	}
	return s
}

var fixed = map[int]ids.ID{}

func number2(n int) ids.ID {
	if fixed[n].IsZero() {
		fixed[n] = ids.New()
	}
	return fixed[n]
}

func foreignMedia(c domaintest.Call) (int, any) {
	_, v := domaintest.MediaOwnedBy(platform.DomainProfessionalServices)(c)
	v.(map[string]any)["owner_id"] = ids.New()
	return 200, v
}

func scanningMedia(c domaintest.Call) (int, any) {
	_, v := domaintest.MediaOwnedBy(platform.DomainProfessionalServices)(c)
	v.(map[string]any)["status"] = "SCANNING"
	return 200, v
}

func (p *person) refusedEligibility(service, region string) {
	p.w.T.Helper()
	if v := p.ok("GET", "/eligibility?service="+service+"&jurisdiction="+region, nil); v["eligible"] != false {
		p.w.T.Fatalf("eligible for %s: %v", service, v)
	}
}

// session signs p in again after the kit clock moved past the token life.
func (w *world) session(p *person) {
	w.T.Helper()
	res := w.public("POST", "/auth/login", map[string]any{"email": p.email, "password": password})
	want(w.T, res, 200, "")
	if res.Data()["mfa_required"] == true {
		res = w.public("POST", "/auth/mfa/verify", map[string]any{"mfa_token": res.Data()["mfa_token"], "code": p.totp()})
		want(w.T, res, 200, "")
	}
	p.adopt(res)
}
