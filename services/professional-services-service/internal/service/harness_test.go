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
	t.Parallel()
	return aloneWorld(t, more...)
}

// aloneWorld is a world whose test does not share the machine.
func aloneWorld(t *testing.T, more ...func(*world, map[string]string)) *world {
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
		env := map[string]string{"PROFESSIONAL_MFA_ENCRYPTION_KEY": base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))),
			"PROFESSIONAL_REPORT_SIGNING_KEY": base64.StdEncoding.EncodeToString([]byte(strings.Repeat("s", 32))), "PROFESSIONAL_REPORT_SIGNING_KEY_ID": "test-1"}
		k.Media.Reply = w.mediaReply
		w.mail, env["NOTIFICATION_SERVICE_URL"] = k.NewRecorder(platform.NotificationService, func(c domaintest.Call) (int, any) {
			// The rule of notification-service about whom this service may tell.
			if c.Method == "POST" {
				to, _ := c.Body["recipient"].(map[string]any)
				template, _ := c.Body["template_key"].(string)
				if to["recipient_domain"] != string(platform.DomainProfessionalServices) && !strings.HasPrefix(template, "professional.") {
					t.Errorf("a notice that notification-service refuses: %v", c.Body)
				}
			}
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
	if strings.HasSuffix(c.Path, "/financial-attestations") {
		v := w.cases[c.Body["verification_id"].(string)]
		if v == nil || v.status != "VERIFIED" {
			return 409, nil
		}
		out := map[string]any{"state": "ATTESTED", "expires_at": v.expires}
		if c.Body["beneficiary_ref"] != nil {
			out["payout_account_id"] = ids.New()
		}
		return 200, out
	}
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

// code is the latest code sent to an address or number.
func (w *world) code(destination string) string {
	w.T.Helper()
	return w.Kit.Code(destination)
}

func phoneOf(email string) string { return domaintest.Phone(email) }

// rested forgets the codes sent to p before, as if some time had passed.
func (w *world) rested(p *person) {
	w.T.Helper()
	if _, err := w.RT.Pool.Exec(w.T.Context(), `DELETE FROM sign_in_codes WHERE destination=$1`, p.email); err != nil {
		w.T.Fatal(err)
	}
}

// signUp registers and confirms through the public API.
func (w *world) signUp(name string) *person {
	w.T.Helper()
	p := &person{w: w, email: strings.ToLower(name) + "@pro.test"}
	res := w.public("POST", "/auth/register", map[string]any{"email": p.email, "phone": phoneOf(p.email), "display_name": "Pro " + name})
	want(w.T, res, 202, "")
	res = w.answer(res, w.code(p.email))
	want(w.T, res, 200, "")
	p.adopt(res)
	return p
}

// answer returns the code of a challenge.
func (w *world) answer(challenge domaintest.Response, code string) domaintest.Response {
	w.T.Helper()
	return w.public("POST", "/auth/otp/verify", map[string]any{"challenge_id": challenge.Data()["challenge_id"], "code": code})
}

// session2 is a second session of p on the same device.
func (w *world) session2(p *person) *person {
	w.T.Helper()
	q := &person{w: w, email: p.email, secret: p.secret}
	q.adopt(w.signIn(p))
	return q
}

// signIn asks for a code and returns it.
func (w *world) signIn(p *person) domaintest.Response {
	w.T.Helper()
	w.rested(p)
	res := w.public("POST", "/auth/login", map[string]any{"email": p.email})
	want(w.T, res, 202, "")
	res = w.answer(res, w.code(p.email))
	want(w.T, res, 200, "")
	return res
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
		p.w.rested(p)
		id := p.ok("POST", "/auth/step-up/request", nil)["challenge_id"]
		p.ok("POST", "/auth/step-up", map[string]any{"challenge_id": id, "code": p.w.code(p.email)})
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
	res := w.signIn(p)
	if res.Data()["mfa_required"] == true {
		res = w.public("POST", "/auth/mfa/verify", map[string]any{"mfa_token": res.Data()["mfa_token"], "code": p.totp()})
		want(w.T, res, 200, "")
	}
	p.adopt(res)
}

// mediaReply stands in for Media & Document. Files belong to the calling
// account unless w.media says otherwise.
func (w *world) mediaReply(c domaintest.Call) (int, any) {
	parts := strings.Split(strings.TrimPrefix(c.Path, "/internal/v1/media/"), "/")
	w.mu.Lock()
	defer w.mu.Unlock()
	if parts[0] == "uploads" {
		id := ids.New().String()
		w.media[id] = map[string]any{"owner_id": c.Body["owner"].(map[string]any)["owner_id"], "checksum_sha256": c.Body["checksum_sha256"], "mime_type": c.Body["mime_type"], "request": c.Body}
		if c.Body["resumable"] == true {
			return 201, map[string]any{"media": map[string]any{"media_id": id}, "parts": map[string]any{"part_size_bytes": 8 << 20, "part_count": 3, "received": []int{}, "next": []any{}, "expires_at": w.RT.Now().Add(time.Hour)}}
		}
		return 201, map[string]any{"media": map[string]any{"media_id": id}, "upload": map[string]any{"url": "https://media.test/put/" + id, "method": "PUT"}}
	}
	if len(parts) == 2 {
		if parts[1] == "upload-parts" {
			return 200, map[string]any{"part_size_bytes": 8 << 20, "part_count": 3, "received": []int{1, 3}, "next": []any{map[string]any{"number": 2, "size_bytes": 8 << 20, "url": "https://media.test/part/2", "method": "PUT", "expires_at": w.RT.Now().Add(time.Hour)}}, "expires_at": w.RT.Now().Add(time.Hour)}
		}
		if parts[1] == "download-url" {
			return 200, map[string]any{"url": "https://media.test/get/" + parts[0], "method": "GET", "expires_at": w.RT.Now().Add(5 * time.Minute)}
		}
		return 200, map[string]any{}
	}
	if w.media[parts[0]]["missing"] == true {
		return 404, nil
	}
	_, v := domaintest.MediaOwnedBy(platform.DomainProfessionalServices)(c)
	for k, x := range w.media[parts[0]] {
		v.(map[string]any)[k] = x
	}
	return 200, v
}

func (w *world) setMedia(id ids.ID, kv map[string]any) ids.ID {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.media[id.String()] == nil {
		w.media[id.String()] = map[string]any{}
	}
	for k, v := range kv {
		w.media[id.String()][k] = v
	}
	return id
}

// file adds a scanned file of p to a mandate.
func (p *person) file(mandate, category string, more map[string]any) string {
	p.w.T.Helper()
	m := map[string]any{"category": category, "label": category + " file", "confidentiality": "STANDARD", "media_id": ids.New(), "provenance": "Taken on site"}
	for k, v := range more {
		m[k] = v
	}
	return p.ok("POST", "/mandates/"+mandate+"/evidence", m)["id"].(string)
}

func reportBody(more map[string]any) map[string]any {
	m := map[string]any{"summary": "The professional examined the matter.", "plain_summary": "It is mostly fine.", "methodology": "Visit and document review.", "assumptions": []string{"Papers are complete."}, "conclusion": "Proceed after the listed repairs.", "limitations": "Visible parts only.", "reliance": "Only the named client may rely on it.",
		"findings": []any{map[string]any{"title": "Roof", "detail": "Two tiles are missing.", "severity": "MEDIUM", "recommendation": "Replace them."}}}
	for k, v := range more {
		m[k] = v
	}
	return m
}

// final drafts, freezes and reviews a report; it still needs signatures.
func (p *person) final(mandate, kind string, more map[string]any) map[string]any {
	p.w.T.Helper()
	m := map[string]any{"kind": kind, "title": "Report on the property", "language": "en", "body": reportBody(nil)}
	for k, v := range more {
		m[k] = v
	}
	id := p.ok("POST", "/mandates/"+mandate+"/reports", m)["id"].(string)
	d := p.ok("POST", "/reports/"+id+"/submit", nil)
	return p.ok("POST", "/reports/"+id+"/review", map[string]any{"outcome": "APPROVED", "notes": "Read in full.", "manifest_digest": d["manifest_digest"]})
}

// sign signs r with a second factor.
func (p *person) sign(r map[string]any, discipline string) map[string]any {
	p.w.T.Helper()
	if p.secret == nil {
		p.enrol()
	}
	p.stepUp()
	return p.ok("POST", "/reports/"+r["id"].(string)+"/sign", map[string]any{"manifest_digest": r["manifest_digest"], "discipline": discipline})
}

// issue goes from draft to a delivered signed report.
func (p *person) issue(mandate, kind, discipline string, more map[string]any) map[string]any {
	p.w.T.Helper()
	r := p.sign(p.final(mandate, kind, more), discipline)
	if r["state"] != "SIGNED" {
		p.w.T.Fatalf("report %v", r["state"])
	}
	return p.ok("POST", "/reports/"+r["id"].(string)+"/deliver", nil)
}
