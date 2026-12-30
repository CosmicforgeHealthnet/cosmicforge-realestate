package integration

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/migrations"
	business "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/migrations"
	owner "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/totp"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// professionalDouble stands in for Professional Services. It only records
// what the origins would send; the process journey uses the real service.
type professionalDouble struct {
	sync.Mutex
	path, query string
	body        map[string]any
	calls       int
	domain, org string
}

func (d *professionalDouble) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	d.Lock()
	d.calls++
	d.path, d.query, d.body = r.URL.Path, r.URL.RawQuery, nil
	_ = json.Unmarshal(raw, &d.body)
	var claims map[string]any
	if parts := strings.Split(r.Header.Get("Authorization"), "."); len(parts) == 3 {
		raw, _ = base64.RawURLEncoding.DecodeString(parts[1])
		_ = json.Unmarshal(raw, &claims)
	}
	d.domain, _ = claims["actor_domain"].(string)
	d.org, _ = claims["organization_id"].(string)
	d.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"data":{"id":"recorded"}}`))
}

func (d *professionalDouble) last() (string, string, map[string]any, int) {
	d.Lock()
	defer d.Unlock()
	return d.path, d.query, d.body, d.calls
}

// mailbox stands in for Notification Service and keeps the codes it was asked
// to send.
type mailbox struct {
	sync.Mutex
	codes map[string][]string
}

func (m *mailbox) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Destinations struct{ Email, Phone string }
		Variables    map[string]any
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	if code, _ := in.Variables["code"].(string); code != "" {
		m.Lock()
		to := in.Destinations.Email + in.Destinations.Phone
		m.codes[to] = append(m.codes[to], code)
		m.Unlock()
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_, _ = w.Write([]byte(`{"data":{"notification_id":"` + ids.New().String() + `"}}`))
}

func (m *mailbox) count(to string) int {
	m.Lock()
	defer m.Unlock()
	return len(m.codes[to])
}

// code waits for the next code after the first had codes.
func (f *fixture) code(to string, had int) string {
	f.t.Helper()
	for range 200 {
		if f.inbox.count(to) > had {
			f.inbox.Lock()
			defer f.inbox.Unlock()
			return f.inbox.codes[to][len(f.inbox.codes[to])-1]
		}
		time.Sleep(25 * time.Millisecond)
	}
	f.t.Fatalf("no code for %s", to)
	return ""
}

// hostedDatabase has the one name that the origins accept as their host. It
// never replaces an existing database: another suite may be using it.
func hostedDatabase(t *testing.T) *testkit.Database {
	t.Helper()
	target, err := url.Parse(testkit.PostgresAdminURL(t))
	if err != nil {
		t.Fatal("invalid test database URL")
	}
	run := func(sql string) error {
		c, err := pgx.Connect(context.Background(), testkit.PostgresAdminURL(t))
		if err != nil {
			return err
		}
		defer c.Close(context.Background())
		_, err = c.Exec(context.Background(), sql)
		return err
	}
	if err := run("CREATE DATABASE " + platform.PropertyOperationsDatabase); err != nil {
		t.Fatalf("this test needs a cluster without a Property Operations database: %v", err)
	}
	t.Cleanup(func() {
		if err := run("DROP DATABASE " + platform.PropertyOperationsDatabase + " WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	target.Path = "/" + platform.PropertyOperationsDatabase
	m, err := migrate.Open(target.String())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := migrate.Up(t.Context(), m, migrations.FS); err != nil {
		t.Fatal(err)
	}
	return &testkit.Database{Name: platform.PropertyOperationsDatabase, URL: target.String()}
}

// canonicalFixture runs the canonical API with both real origins inside it.
func canonicalFixture(t *testing.T, peers ...string) (*fixture, *professionalDouble) {
	t.Helper()
	double := &professionalDouble{}
	inbox := &mailbox{codes: map[string][]string{}}
	mail := httptest.NewServer(inbox)
	t.Cleanup(mail.Close)
	peer := httptest.NewServer(double)
	t.Cleanup(peer.Close)
	f := newFixtureOn(t, hostedDatabase(t), func(rt *domainkit.Runtime) domainkit.App {
		for schema, chain := range map[string]fs.FS{"po_owner": owner.FS, "po_business": business.FS} {
			if _, err := rt.Pool.Exec(t.Context(), "CREATE SCHEMA "+schema); err != nil {
				t.Fatal(err)
			}
			c, err := pgx.ParseConfig(rt.Cfg.DatabaseURL.Reveal())
			if err != nil {
				t.Fatal(err)
			}
			c.RuntimeParams["search_path"] = schema
			db := stdlib.OpenDB(*c)
			err = migrate.Up(t.Context(), db, chain)
			db.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
		gateway := testkit.SigningKey(t, string(platform.APIGateway)+"-service")
		trusted, _ := json.Marshal([]map[string]any{{"service": platform.APIGateway, "keys": []map[string]string{{"kid": gateway.KID, "public_key": security.EncodeEd25519PublicKey(gateway.PublicKey())}}}})
		var issuers []map[string]any
		set := func(origin string, service platform.Service, extra func(kid, private string) map[string]string) {
			key, users := testkit.SigningKey(t, origin+"-service"), testkit.SigningKey(t, origin+"-users")
			domain, _ := platform.DomainForService(service)
			issuers = append(issuers, map[string]any{"issuer": service, "domain": domain, "keys": []map[string]string{{"kid": users.KID, "public_key": security.EncodeEd25519PublicKey(users.PrivateKey.Public().(ed25519.PublicKey))}}})
			env := extra(users.KID, security.EncodeEd25519Seed(users.PrivateKey))
			for k, v := range map[string]string{"SERVICE_AUTH_KEY_ID": key.KID, "SERVICE_AUTH_PRIVATE_KEY": security.EncodeEd25519Seed(key.PrivateKey), "SERVICE_AUTH_TRUSTED_KEYS": string(trusted),
				"NOTIFICATION_SERVICE_URL": mail.URL, "VERIFICATION_SERVICE_URL": "http://127.0.0.1:1", "PROFESSIONAL_SERVICES_SERVICE_URL": peer.URL} {
				env[k] = v
			}
			for k, v := range env {
				t.Setenv("PROPERTY_OPERATIONS_"+origin+"_"+k, v)
			}
		}
		seal := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
		set("OWNER", platform.IndividualOwnerService, func(kid, private string) map[string]string {
			return map[string]string{"OWNER_ACCESS_TOKEN_KEY_ID": kid, "OWNER_ACCESS_TOKEN_PRIVATE_KEY": private, "OWNER_CODE_PEPPER": strings.Repeat("x", 40), "OWNER_MFA_ENCRYPTION_KEY_ID": "fixture", "OWNER_MFA_ENCRYPTION_KEY": seal}
		})
		set("BUSINESS", platform.BusinessOperationsService, func(kid, private string) map[string]string {
			return map[string]string{"BUSINESS_ACCESS_KEY_ID": kid, "BUSINESS_ACCESS_PRIVATE_KEY": private, "BUSINESS_CODE_PEPPER": strings.Repeat("y", 40), "BUSINESS_MFA_KEY_ID": "fixture", "BUSINESS_MFA_KEY": seal}
		})
		trust, _ := json.Marshal(issuers)
		env := map[string]string{"PROPERTY_OPERATIONS_RUN_ORIGINS": "true", "PROPERTY_OPERATIONS_ORIGIN_TRUSTED_ISSUERS": string(trust)}
		if len(peers) == 1 {
			env["PROFESSIONAL_SERVICES_SERVICE_URL"], env["VENDOR_ARTISAN_SERVICE_URL"] = peers[0], peers[0]
		}
		rt.Cfg.Loader = config.FromMap(env)
		a, err := app.Configure(rt)
		if err != nil {
			t.Fatal(err)
		}
		return a
	})
	f.inbox = inbox
	return f, double
}

type call struct {
	status int
	data   map[string]any
	code   string
	raw    string
	header http.Header
}

func (f *fixture) call(actor serviceauth.Delegation, method, path string, body any) call {
	f.t.Helper()
	return f.keyed(actor, ids.New().String(), method, path, body)
}

func (f *fixture) keyed(actor serviceauth.Delegation, key, method, path string, body any) call {
	f.t.Helper()
	var raw []byte
	if s, ok := body.(string); ok {
		raw = []byte(s)
	} else if body != nil {
		raw, _ = json.Marshal(body)
	}
	req, err := http.NewRequestWithContext(f.t.Context(), method, f.server.URL+app.Prefix+path, bytes.NewReader(raw))
	if err != nil {
		f.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	token, err := f.gateway.TokenFor(string(platform.PropertyOperationsService), actor)
	if err != nil {
		f.t.Fatal(err)
	}
	req.Header.Set(serviceauth.HeaderServiceAuthorization, "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ = io.ReadAll(res.Body)
	var out struct {
		Data  map[string]any
		Error struct{ Code string }
	}
	_ = json.Unmarshal(raw, &out)
	return call{res.StatusCode, out.Data, out.Error.Code, string(raw), res.Header}
}

func (f *fixture) must(status int, actor serviceauth.Delegation, method, path string, body any) call {
	f.t.Helper()
	c := f.call(actor, method, path, body)
	if c.status != status {
		f.t.Fatalf("%s %s: %d %s, want %d", method, path, c.status, c.raw, status)
	}
	return c
}

type person struct {
	email, phone string
	codes        []string
	next         int
}

func (p *person) code() string { p.next++; return p.codes[p.next-1] }

var nobody = serviceauth.Delegation{}

// prove asks for a sign-in code with one contact and uses it.
func (f *fixture) prove(path string, in map[string]any) call {
	f.t.Helper()
	to, _ := in["email"].(string)
	if to == "" {
		to = in["phone"].(string)
	}
	had := f.inbox.count(to)
	r := f.must(202, nobody, "POST", path, in)
	return f.must(200, nobody, "POST", "/auth/otp/verify", map[string]any{"challenge_id": r.data["challenge_id"], "code": f.code(to, had)})
}

// factor completes the second-factor step of set-up.
func (f *fixture) factor(p *person, r call) (setup string, next call) {
	f.t.Helper()
	if r.data["status"] != "SETUP_REQUIRED" || r.data["required"].([]any)[0] != "MFA_ENROLMENT" || strings.Contains(r.raw, "access_token") || strings.Contains(r.raw, "refresh_token") {
		f.t.Fatalf("set-up %s", r.raw)
	}
	setup = r.data["setup_token"].(string)
	if r := f.must(200, nobody, "POST", "/auth/setup/complete", map[string]any{"setup_token": setup}); r.data["status"] != "SETUP_REQUIRED" {
		f.t.Fatalf("a session without a second factor was accepted: %s", r.raw)
	}
	start := f.must(201, nobody, "POST", "/auth/setup/mfa/start", map[string]any{"setup_token": setup})
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(start.data["secret"].(string))
	if err != nil {
		f.t.Fatal(err)
	}
	next = f.must(200, nobody, "POST", "/auth/setup/mfa/confirm", map[string]any{"setup_token": setup, "code": totp.Code(secret, totp.Step(time.Now()))})
	for _, c := range next.data["recovery_codes"].([]any) {
		p.codes = append(p.codes, c.(string))
	}
	return setup, next
}

// join registers one person and signs them in.
func (f *fixture) join(p *person) serviceauth.Delegation {
	f.t.Helper()
	setup, _ := f.factor(p, f.prove("/auth/register", map[string]any{"email": p.email, "phone": p.phone, "display_name": "Ada Person"}))
	return f.actorOf(f.must(200, nobody, "POST", "/auth/setup/complete", map[string]any{"setup_token": setup}))
}

func (f *fixture) secondFactor(p *person, r call) call {
	f.t.Helper()
	if r.data["status"] != "MFA_REQUIRED" {
		f.t.Fatalf("login %s", r.raw)
	}
	return f.must(200, nobody, "POST", "/auth/mfa/verify", map[string]any{"mfa_token": r.data["mfa_token"], "method": "RECOVERY_CODE", "code": p.code()})
}

func (f *fixture) signIn(p *person) call {
	f.t.Helper()
	return f.secondFactor(p, f.prove("/auth/login", map[string]any{"email": p.email}))
}

// earlierCompany records a company sign-in as it was before people had one
// identity: an account of its own, with a second factor of its own.
func (f *fixture) earlierCompany(p *person) (account ids.ID) {
	f.t.Helper()
	account = ids.New()
	org, role, method := ids.New(), ids.New(), ids.New()
	f.company("INSERT INTO po_business.business_accounts(id,email,display_name) VALUES($1,$2,'Earlier Person')", account, p.email)
	f.company("INSERT INTO po_business.organisations(id,representative_account_id,name) VALUES($1,$2,'Earlier Homes')", org, account)
	f.company("INSERT INTO po_business.role_templates(id,organisation_id,role_key,name,version) VALUES($1,$2,$3,'Owner',1)", role, org, ids.New())
	f.company("INSERT INTO po_business.permissions(code,description) VALUES('approvals:read','x'),('approvals:create','x') ON CONFLICT DO NOTHING")
	f.company("INSERT INTO po_business.role_permissions(role_id,permission) SELECT $1,code FROM po_business.permissions", role)
	member := ids.New()
	f.company(`INSERT INTO po_business.staff_memberships(id,organisation_id,account_id,role_id,kind,status,effective_at,scope_id) VALUES($1,$2,$3,$4,'OWNER','ACTIVE',now(),$2)`, member, org, account, role)
	f.company(`INSERT INTO po_business.staff_scope_grants(id,organisation_id,membership_id,capability,scope_kind,scope_id,inherit,deny,effective_at)
 SELECT overlay(gen_random_uuid()::text placing '7' from 15 for 1)::uuid,$1,$2,code,'COMPANY',$1,true,false,now()-interval '1 minute' FROM po_business.permissions`, org, member)
	f.company("INSERT INTO po_business.business_mfa_methods(id,account_id,kind,status,key_id,encrypted_secret,confirmed_at) VALUES($1,$2,'TOTP','ACTIVE','fixture','x',now())", method, account)
	for i := range 6 {
		code := fmt.Sprintf("earlier%d", i)
		p.codes = append(p.codes, code)
		f.company("INSERT INTO po_business.business_mfa_recovery_codes(id,method_id,code_hash) VALUES($1,$2,$3)", ids.New(), method,
			security.HMACSHA256Hex([]byte(strings.Repeat("y", 40)), []byte("recovery:"+method.String()+"\x00"+code)))
	}
	return account
}

func (f *fixture) actorOf(c call) serviceauth.Delegation {
	f.t.Helper()
	if c.data["status"] != "AUTHENTICATED" {
		f.t.Fatalf("not signed in: %s", c.raw)
	}
	tokens := c.data["tokens"].(map[string]any)
	return serviceauth.Delegation{ActorDomain: platform.DomainPropertyOperations, ActorID: ids.MustParse(tokens["account_id"].(string)), ActorSessionID: ids.MustParse(tokens["session_id"].(string))}
}

// company runs one statement under the origin's own search path, which its
// triggers rely on.
func (f *fixture) company(sql string, args ...any) {
	f.t.Helper()
	err := pgx.BeginFunc(f.t.Context(), f.rt.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(f.t.Context(), "SET LOCAL search_path=po_business")
		if err == nil {
			_, err = tx.Exec(f.t.Context(), sql, args...)
		}
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) count(sql string, args ...any) (n int) {
	f.t.Helper()
	if err := f.rt.Pool.QueryRow(f.t.Context(), sql, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// verified records what Verification decided, so that the workspaces and
// properties can be imported. The process journey takes the public path.
func (f *fixture) verifiedCompany(email string) (org, account, branch ids.ID) {
	f.t.Helper()
	if err := f.rt.Pool.QueryRow(f.t.Context(), `SELECT o.id,a.id FROM po_business.organisations o JOIN po_business.business_accounts a ON a.id=o.representative_account_id WHERE a.email=$1`, email).Scan(&org, &account); err != nil {
		f.t.Fatal(err)
	}
	f.company("UPDATE po_business.organisations SET state='ACTIVE' WHERE id=$1", org)
	f.company(`INSERT INTO po_business.verification_links(id,organisation_id,case_id,purpose,provider_status,expires_at) VALUES($1,$2,$3,'KYB','VERIFIED',now()+interval '1 day')`, ids.New(), org, ids.New())
	branch = ids.New()
	f.company(`INSERT INTO po_business.branches(id,organisation_id,name,timezone,currency) VALUES($1,$2,'Main','UTC','NGN')`, branch, org)
	return org, account, branch
}

func (f *fixture) companyProperty(id, org, account, branch ids.ID, verified bool) {
	f.t.Helper()
	f.company(`INSERT INTO po_business.inventory_nodes(id,organisation_id,branch_id,kind,code,name,state,timezone,currency,created_by,updated_by)
 VALUES($1,$2,$3,'PROPERTY',$4,'Company hotel','ACTIVE','UTC','NGN',$5,$5)`, id, org, branch, id.String(), account)
	if verified {
		f.company(`INSERT INTO po_business.inventory_verification_links(id,organisation_id,node_id,case_id,provider_status,node_version,provider_updated_at,expires_at)
 VALUES($1,$2,$3,$4,'VERIFIED',1,now(),now()+interval '1 day')`, ids.New(), org, id, ids.New())
	}
}

func (f *fixture) ownerProperty(id, account ids.ID) {
	f.t.Helper()
	title, proof := ids.New(), ids.New()
	f.exec(`INSERT INTO po_owner.properties(id,owner_account_id,status,category,property_type,title,timezone,created_at,updated_at) VALUES($1,$2,'ACTIVE','RESIDENTIAL','HOUSE','Family house','UTC',now(),now())`, id, account)
	f.exec(`INSERT INTO po_owner.ownership_records(id,property_id,claimant_account_id,claim_type,status,is_primary,verification_id,verified_at,created_at,updated_at) VALUES($1,$2,$3,'SOLE','VERIFIED',true,$4,now(),now(),now())`, title, id, account, proof)
	f.exec(`INSERT INTO po_owner.verification_links(id,verification_id,verification_type,subject_type,subject_id,account_id,property_id,ownership_record_id,status,decided_at,expires_at,last_synced_at,created_at)
 VALUES($1,$2,'PROPERTY_AUTHORITY','PROPERTY',$3,$4,$3,$5,'VERIFIED',now(),now()+interval '1 day',now(),now())`, ids.New(), proof, id, account, title)
}

func (f *fixture) adopt(actor serviceauth.Delegation, origin authority.Origin, properties ...ids.ID) (serviceauth.Delegation, []ids.ID) {
	f.t.Helper()
	s := authority.New(f.rt.Pool)
	session := authority.Session{AccountID: actor.ActorID, SessionID: actor.ActorSessionID}
	expiry := time.Now().Add(20 * time.Hour)
	c, err := s.WorkspaceCandidate(f.t.Context(), session, origin)
	if err != nil {
		f.t.Fatal(err)
	}
	w, err := s.ImportWorkspace(f.t.Context(), session, c, &expiry)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []ids.ID
	for _, p := range properties {
		c, err := s.PropertyCandidate(f.t.Context(), session, w.ID, p, origin)
		if err != nil {
			f.t.Fatal(err)
		}
		x, err := s.ImportProperty(f.t.Context(), session, w.ID, c, &expiry)
		if err != nil {
			f.t.Fatal(err)
		}
		out = append(out, x.ID)
	}
	f.must(200, actor, "POST", "/workspaces/"+w.ID.String()+"/switch", nil)
	actor.OrganizationID = w.ID
	return actor, out
}

// PS-J11: one canonical sign-in covers the person's own and their company's
// professional work; property, company, session and approval limits remain.
func TestPSJ11CanonicalSignInAndProfessionalWork(t *testing.T) {
	f, double := canonicalFixture(t)
	ada := &person{email: "ada@fixture.invalid", phone: "+2348030000001"}
	firm := &person{email: "ada@company.invalid"}

	// One identity: a code proves the address, then a second factor is set up.
	r := f.prove("/auth/register", map[string]any{"email": ada.email, "phone": ada.phone, "display_name": "Ada Person"})
	setup, _ := f.factor(ada, r)
	me := f.actorOf(f.must(200, nobody, "POST", "/auth/setup/complete", map[string]any{"setup_token": setup}))
	f.must(401, nobody, "POST", "/auth/setup/complete", map[string]any{"setup_token": setup}) // used up
	f.must(401, nobody, "POST", "/auth/setup/mfa/start", map[string]any{"setup_token": setup})
	f.must(422, nobody, "POST", "/auth/mfa/verify", map[string]any{"mfa_token": "forged", "method": "RECOVERY_CODE", "code": "x"})
	for _, path := range []string{"/auth/password/forgot", "/auth/password/reset", "/auth/password/change"} {
		if r := f.must(410, nobody, "POST", path, map[string]any{}); r.code != "PASSWORDS_NOT_USED" {
			t.Fatal(r.raw)
		}
	}
	f.must(400, nobody, "POST", "/auth/register", map[string]any{"email": "x@fixture.invalid", "display_name": "No Phone"})
	f.must(400, nobody, "POST", "/auth/login", map[string]any{"email": ada.email, "password": "correct horse battery"})

	// An earlier company sign-in is attached by proving it: a code to its own
	// address and the second factor that it had.
	companyAccount := f.earlierCompany(firm)
	f.must(401, nobody, "POST", "/auth/identities/login", map[string]any{"email": firm.email})
	link := func(consent bool, status int) {
		t.Helper()
		had := f.inbox.count(firm.email)
		r := f.must(202, me, "POST", "/auth/identities/login", map[string]any{"email": firm.email})
		r = f.call(me, "POST", "/auth/identities/verify", map[string]any{"challenge_id": r.data["challenge_id"], "code": f.code(firm.email, had), "consent": consent})
		if !consent {
			if r.status != status {
				t.Fatalf("without consent: %d %s", r.status, r.raw)
			}
			return
		}
		if r.status != 200 || r.data["status"] != "MFA_REQUIRED" {
			t.Fatalf("the earlier second factor was not asked for: %d %s", r.status, r.raw)
		}
		f.must(status, me, "POST", "/auth/identities/verify", map[string]any{"mfa_token": r.data["mfa_token"], "method": "RECOVERY_CODE", "code": firm.code(), "consent": true})
	}
	link(false, 400)
	// Whether an address has a company sign-in is not disclosed.
	unknown := f.must(202, me, "POST", "/auth/identities/login", map[string]any{"email": "nobody@company.invalid"})
	if unknown.data["challenge_id"] == nil || f.inbox.count("nobody@company.invalid") != 0 {
		t.Fatalf("unknown company address: %s", unknown.raw)
	}
	org, _, branch := f.verifiedCompany(firm.email)
	f.exec("UPDATE po_owner.auth_sessions SET authenticated_at=now()-interval '20 minutes',step_up_at=NULL,step_up_method=NULL WHERE revoked_at IS NULL")
	link(true, 403) // the person's second factor is too old
	f.must(200, me, "POST", "/auth/step-up", map[string]any{"method": "RECOVERY_CODE", "code": ada.code()})
	link(true, 200)
	if n := f.count("SELECT count(*) FROM po_business.business_mfa_methods WHERE account_id=$1 AND status<>'REMOVED'", companyAccount); n != 0 {
		t.Fatal("the company kept a second factor of its own")
	}
	if n := f.count("SELECT count(*) FROM po_business.business_accounts WHERE id=$1 AND email=$2", companyAccount, ada.email); n != 1 {
		t.Fatal("company notices do not go to the person's address")
	}
	if n := f.count(`SELECT count(*) FROM property_operations.origin_session_bindings WHERE managed AND source_workspace_id=$1`, org); n != 1 {
		t.Fatalf("%d company sessions", n)
	}

	var ownerAccount ids.ID
	if err := f.rt.Pool.QueryRow(t.Context(), "SELECT account_id FROM po_owner.owner_accounts WHERE email=$1", ada.email).Scan(&ownerAccount); err != nil {
		t.Fatal(err)
	}
	f.exec(`INSERT INTO po_owner.verification_links(id,verification_id,verification_type,subject_type,subject_id,account_id,status,decided_at,expires_at,last_synced_at,created_at)
 VALUES($1,$2,'IDENTITY','USER',$3,$3,'VERIFIED',now(),now()+interval '1 day',now(),now())`, ids.New(), ids.New(), ownerAccount)
	// The same UUID names one property at each origin.
	same, unverified := ids.New(), ids.New()
	f.ownerProperty(same, ownerAccount)
	f.companyProperty(same, org, companyAccount, branch, true)
	f.companyProperty(unverified, org, companyAccount, branch, false)
	home, homes := f.adopt(me, authority.Owner, same)
	work, hotels := f.adopt(me, authority.Business, same)
	house, hotel := homes[0], hotels[0]
	if house == hotel {
		t.Fatal("identical source IDs joined two legal contexts")
	}

	sources := f.must(200, work, "GET", "/workspaces/"+work.OrganizationID.String()+"/properties/origins", nil)
	if items := sources.data["items"].([]any); len(items) != 1 || items[0].(map[string]any)["property_id"] != hotel.String() || strings.Contains(sources.raw, unverified.String()) {
		t.Fatalf("company property references %s", sources.raw)
	}
	f.must(403, work, "GET", "/workspaces/"+home.OrganizationID.String()+"/properties/origins", nil)
	if r := f.must(200, me, "GET", "/workspaces/origins", nil); len(r.data["items"].([]any)) != 2 {
		t.Fatalf("legal contexts %s", r.raw)
	}

	const ps = "/professional-services"
	request := func(property ids.ID) map[string]any {
		return map[string]any{"offering_id": ids.New(), "property_ref": property, "party_role": "OWNER"}
	}
	arrives := func(actor serviceauth.Delegation, view string, property ids.ID) {
		t.Helper()
		r := f.must(200, actor, "POST", view+ps+"/requests", request(property))
		path, _, body, _ := double.last()
		if path != "/internal/v1/professionals/requests" || body["property_ref"] != same.String() || r.header.Get("X-Canonical-Property-ID") != property.String() {
			t.Fatalf("professional request %s %v %v", path, body, r.header)
		}
	}
	as := func(domain platform.Domain, org string) {
		t.Helper()
		if double.domain != string(domain) || double.org != org {
			t.Fatalf("professionals see %q of company %q", double.domain, double.org)
		}
	}
	arrives(home, "/personal", house)
	as(platform.DomainIndividualOwner, "")
	arrives(work, "/business", hotel)
	as(platform.DomainBusinessOperations, org.String())
	f.must(200, home, "GET", "/personal"+ps+"/timeline?property_ref="+house.String(), nil)
	if _, query, _, _ := double.last(); query != "property_ref="+same.String() {
		t.Fatalf("timeline query %s", query)
	}

	t.Run("wrong context reaches nothing", func(t *testing.T) {
		f.t = t
		_, _, _, before := double.last()
		stranger := home
		stranger.ActorID = ids.New()
		f.must(401, stranger, "GET", "/personal"+ps+"/requests/"+ids.New().String(), nil)
		for _, tc := range []struct {
			actor  serviceauth.Delegation
			path   string
			body   any
			status int
		}{
			{me, "/personal" + ps + "/requests", request(house), 404},              // no workspace selected
			{work, "/personal" + ps + "/requests", request(house), 404},            // company workspace, personal route
			{home, "/business" + ps + "/requests", request(hotel), 404},            // personal workspace, company route
			{home, "/personal" + ps + "/requests", request(hotel), 404},            // property of the other context
			{work, "/business" + ps + "/requests", request(house), 404},            //
			{home, "/personal" + ps + "/requests", request(same), 404},             // the origin's own ID is not a canonical one
			{work, "/business" + ps + "/requests", request(unverified), 404},       //
			{home, "/personal" + ps + "/requests", request(ids.New()), 404},        //
			{home, "/personal" + ps + "/requests", `{"Property_Ref":"x"}`, 400},    // another spelling cannot slip past
			{home, "/personal" + ps + "/requests", `{"property_ref":["x"]}`, 400},  //
			{home, "/personal" + ps + "/requests", `{"property_ref":"x"} {}`, 400}, //
			{work, "/business" + ps + "/tenders", map[string]any{"sale_ref": ids.New()}, 404},
			{work, "/business" + ps + "/tenders", map[string]any{"project_ref": ids.New()}, 404},
			{home, "/personal/professional-appointments", map[string]any{"property_id": hotel}, 404},
			{work, "/business/professional-appointments", map[string]any{"scope_id": house}, 404},
			{work, "/business/approvals", map[string]any{"scope_kind": "PROPERTY", "scope_id": house}, 404},
			{work, "/business/approvals", map[string]any{"scope_kind": "ROOM", "scope_id": ids.New()}, 400},
			{work, "/business/due-diligence", map[string]any{"scope_id": same}, 404},
			{home, "/personal/project-authorizations", map[string]any{"property_id": same}, 404},
		} {
			if r := f.call(tc.actor, "POST", tc.path, tc.body); r.status != tc.status || strings.Contains(r.raw, same.String()) {
				t.Errorf("POST %s %v: %d %s, want %d", tc.path, tc.body, r.status, r.raw, tc.status)
			}
		}
		f.must(400, home, "GET", "/personal"+ps+"/timeline?property_ref="+house.String()+"&property_ref="+house.String(), nil)
		f.must(400, home, "GET", "/personal"+ps+"/timeline?PROPERTY_REF="+same.String(), nil)
		if _, _, _, after := double.last(); after != before {
			t.Fatalf("%d refused requests reached Professional Services", after-before)
		}
	})
	f.t = t

	t.Run("one recent second factor serves every workspace", func(t *testing.T) {
		f.t = t
		of := map[string]serviceauth.Delegation{"/personal": home, "/business": work}
		for view, actor := range of {
			accept := view + ps + "/quotes/" + ids.New().String() + "/accept"
			f.exec("UPDATE po_owner.auth_sessions SET authenticated_at=now()-interval '20 minutes',step_up_at=NULL,step_up_method=NULL WHERE revoked_at IS NULL")
			f.company("UPDATE po_business.business_sessions SET mfa_at=now()-interval '20 minutes' WHERE revoked_at IS NULL")
			if r := f.call(actor, "POST", accept, map[string]any{"digest": "d"}); r.status != 403 {
				t.Fatalf("%s commitment on an old second factor: %d %s", view, r.status, r.raw)
			}
			f.must(422, actor, "POST", "/auth/step-up", map[string]any{"method": "RECOVERY_CODE", "code": "WRONG-CODE"})
			f.must(200, actor, "POST", "/auth/step-up", map[string]any{"method": "RECOVERY_CODE", "code": ada.code()})
			for view, actor := range of {
				f.must(200, actor, "POST", view+ps+"/quotes/"+ids.New().String()+"/accept", map[string]any{"digest": "d"})
			}
		}
	})
	f.t = t

	t.Run("appointments and approvals of each origin", func(t *testing.T) {
		f.t = t
		if r := f.must(200, home, "GET", "/personal/professional-appointments?property_id="+house.String(), nil); r.header.Get("X-Canonical-Property-ID") != house.String() {
			t.Fatal("canonical property is not named")
		}
		f.must(404, home, "GET", "/personal/professional-appointments?property_id="+hotel.String(), nil)
		f.must(404, home, "GET", "/personal/professional-appointments/"+ids.New().String(), nil)
		f.must(200, work, "GET", "/business/professional-appointments?scope_id="+hotel.String(), nil)
		// Either name of the scope must be a property of this workspace.
		f.must(404, work, "GET", "/business/professional-appointments?scope_id="+hotel.String()+"&property_id="+unverified.String(), nil)
		f.must(200, work, "GET", "/business/due-diligence?scope_id="+hotel.String(), nil)
		f.must(200, work, "GET", "/business/approvals", nil)
		f.must(404, home, "GET", "/business/approvals", nil)
		f.must(403, work, "GET", "/business/staff", nil) // not professional work
	})
	f.t = t

	t.Run("a revoked company session stays revoked", func(t *testing.T) {
		f.t = t
		f.company("UPDATE po_business.business_sessions SET revoked_at=now() WHERE organisation_id=$1", org)
		f.must(404, work, "GET", "/business"+ps+"/requests/"+ids.New().String(), nil)
		f.must(404, me, "POST", "/workspaces/"+work.OrganizationID.String()+"/switch", nil)
		arrives(home, "/personal", house)
		// Only signing in again opens the company once more.
		f.must(204, me, "POST", "/auth/logout", nil)
		me = f.actorOf(f.signIn(ada))
		home.ActorSessionID, work.ActorSessionID = me.ActorSessionID, me.ActorSessionID
		f.must(200, me, "POST", "/workspaces/"+home.OrganizationID.String()+"/switch", nil)
		arrives(home, "/personal", house)
		at := me
		at.OrganizationID = home.OrganizationID
		f.must(200, at, "POST", "/workspaces/"+work.OrganizationID.String()+"/switch", nil)
		arrives(work, "/business", hotel)
	})
	f.t = t

	t.Run("ended membership, grant and session", func(t *testing.T) {
		f.t = t
		f.exec("UPDATE property_operations.property_workspace_grants SET state='REVOKED' WHERE property_id=$1", hotel)
		f.must(404, work, "POST", "/business"+ps+"/requests", request(hotel))
		f.company("UPDATE po_business.staff_memberships SET status='SUSPENDED' WHERE organisation_id=$1", org)
		f.must(404, work, "GET", "/business"+ps+"/requests/"+ids.New().String(), nil)
		f.must(204, home, "POST", "/auth/logout", nil)
		f.must(401, home, "GET", "/personal"+ps+"/requests/"+ids.New().String(), nil)
		if n := f.count(`SELECT (SELECT count(*) FROM po_business.business_sessions s JOIN property_operations.origin_session_bindings b ON b.source_session_id=s.id WHERE s.revoked_at IS NULL AND b.managed)
 +(SELECT count(*) FROM po_owner.auth_sessions s JOIN property_operations.sessions c ON c.source_session_id=s.id WHERE s.revoked_at IS NULL)`); n != 0 {
			t.Fatalf("%d source sessions outlived the sign-out", n)
		}
	})
	f.t = t

	// Later either contact signs the same person in, with both workspaces. The
	// company sign-in is gone: its address is no identity any more.
	f.company("UPDATE po_business.staff_memberships SET status='ACTIVE' WHERE organisation_id=$1", org)
	again := f.actorOf(f.signIn(ada))
	had := f.inbox.count(ada.phone)
	sent := f.must(202, again, "POST", "/auth/phone/start", map[string]any{"phone": ada.phone})
	f.must(200, again, "POST", "/auth/phone/confirm", map[string]any{"challenge_id": sent.data["challenge_id"], "code": f.code(ada.phone, had)})
	again = f.actorOf(f.secondFactor(ada, f.prove("/auth/login", map[string]any{"phone": ada.phone})))
	if again.ActorID != me.ActorID {
		t.Fatal("the two contacts opened two accounts")
	}
	had = f.inbox.count(firm.email)
	f.must(202, nobody, "POST", "/auth/login", map[string]any{"email": firm.email})
	if r := f.must(200, again, "GET", "/workspaces", nil); len(r.data["items"].([]any)) != 2 {
		t.Fatalf("workspaces %s", r.raw)
	}
	home.ActorSessionID = again.ActorSessionID
	f.must(200, again, "POST", "/workspaces/"+home.OrganizationID.String()+"/switch", nil)
	arrives(home, "/personal", house)
	if f.inbox.count(firm.email) != had {
		t.Fatal("the attached company address still signs in")
	}

	// These sessions cannot be lost by going back to the earlier schema.
	h, err := migrate.Open(f.rt.Pool.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if err := migrate.DownTo(t.Context(), h, migrations.FS, 8); err == nil || !strings.Contains(err.Error(), "retain canonical sign-in records") {
		t.Fatalf("downgrade: %v", err)
	}
	arrives(home, "/personal", house)
}

// PS-J11: a colleague works on a property that the representative imported,
// within their own permissions.
func TestPSJ11ColleagueWorksWithinCompanyPermissions(t *testing.T) {
	f, double := canonicalFixture(t)
	boss := &person{email: "boss@company.invalid", phone: "+2348030000002"}
	rep := f.join(boss)
	f.must(201, rep, "POST", "/companies", map[string]any{"name": "Boss Homes"})
	org, account, branch := f.verifiedCompany(boss.email)
	hotel, annex := ids.New(), ids.New()
	f.companyProperty(hotel, org, account, branch, true)
	f.companyProperty(annex, org, account, branch, true)
	_, canonical := f.adopt(rep, authority.Business, hotel, annex)

	staff := &person{email: "staff@company.invalid", phone: "+2348030000003"}
	colleague := f.join(staff)
	f.must(201, colleague, "POST", "/companies", map[string]any{"name": "Staff Homes"})
	role, member := ids.New(), ids.New()
	f.company(`INSERT INTO po_business.role_templates(id,organisation_id,role_key,name,version) VALUES($1,$2,$3,'Projects',1)`, role, org, ids.New())
	f.company(`INSERT INTO po_business.role_permissions(role_id,permission) VALUES($1,'professional:read'),($1,'professional:write')`, role)
	f.company(`INSERT INTO po_business.staff_memberships(id,organisation_id,account_id,role_id,kind,status,effective_at,scope_id)
 SELECT $1,$2,id,$3,'EMPLOYEE','ACTIVE',now(),$2 FROM po_business.business_accounts WHERE email=$4`, member, org, role, staff.email)
	grant := func(capability, kind string, scope ids.ID) {
		f.company(`INSERT INTO po_business.staff_scope_grants(id,organisation_id,membership_id,capability,scope_kind,scope_id,inherit,deny,effective_at) VALUES($1,$2,$3,$4,$5,$6,true,false,now()-interval '1 minute')`, ids.New(), org, member, capability, kind, scope)
	}
	grant("professional:read", "COMPANY", org)
	grant("professional:write", "PROPERTY", hotel)
	colleague = f.actorOf(f.signIn(staff))
	s := authority.New(f.rt.Pool)
	session := authority.Session{AccountID: colleague.ActorID, SessionID: colleague.ActorSessionID}
	// They belong to their own company and to this one, so they must choose.
	f.verifiedCompany(staff.email)
	if _, err := s.WorkspaceCandidate(t.Context(), session, authority.Business); err != authority.ErrChooseCompany {
		t.Fatalf("ambiguous company: %v", err)
	}
	c, err := s.WorkspaceCandidate(t.Context(), session, authority.Business, org)
	if err != nil || c.Role != "STAFF" {
		t.Fatalf("staff candidate %+v %v", c, err)
	}
	expiry := time.Now().Add(time.Hour)
	w, err := s.ImportWorkspace(t.Context(), session, c, &expiry)
	if err != nil {
		t.Fatal(err)
	}
	colleague.OrganizationID = w.ID
	refs := f.must(200, colleague, "GET", "/workspaces/"+w.ID.String()+"/properties/origins", nil)
	if len(refs.data["items"].([]any)) != 2 || strings.Contains(refs.raw, "Company hotel") {
		t.Fatalf("colleague's references %s", refs.raw)
	}
	about := func(property ids.ID) map[string]any { return map[string]any{"property_ref": property} }
	const requests = "/business/professional-services/requests"
	// Professional work is commissioned under a company-wide permission.
	if r := f.call(colleague, "POST", requests, about(canonical[0])); r.status != 403 {
		t.Fatalf("a property grant became a company permission: %d %s", r.status, r.raw)
	}
	grant("professional:write", "COMPANY", org)
	f.must(200, colleague, "POST", requests, about(canonical[0]))
	if _, _, body, _ := double.last(); body["property_ref"] != hotel.String() {
		t.Fatalf("property %v", body)
	}
	f.company(`UPDATE po_business.staff_scope_grants SET revoked_at=now() WHERE membership_id=$1 AND capability='professional:write'`, member)
	f.must(403, colleague, "POST", requests, about(canonical[0]))
	f.must(403, colleague, "POST", "/business/professional-services/charges/"+ids.New().String()+"/pay", map[string]any{})
}
