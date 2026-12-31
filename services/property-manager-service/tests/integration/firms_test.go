package integration

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/delegation"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/verification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// accountAs signs up email with accountType and registers its token.
func (k *kit) accountAs(email, accountType string, extra map[string]any) ids.ID {
	k.T.Helper()
	mailbox := strings.ToLower(email)
	n := len(k.Mail.Messages(mailbox, identity.TemplateVerificationCode))
	body := map[string]any{"email": email, "phone": domaintest.Phone(email), "display_name": "Firm Person", "account_type": accountType}
	for kk, v := range extra {
		body[kk] = v
	}
	r := k.Public("POST", "/auth/register", body, nil)
	if r.Status != 202 {
		k.T.Fatalf("register %s: %d %s", email, r.Status, r.Raw)
	}
	v := k.Public("POST", "/auth/otp/verify", map[string]any{"challenge_id": r.Data()["challenge_id"], "code": k.Mail.Code(k.T, mailbox, n+1)}, nil)
	if v.Status != 200 {
		k.T.Fatalf("verify %s: %d %s", email, v.Status, v.Raw)
	}
	id, _ := ids.Parse(v.Data()["account_id"].(string))
	k.Tokens[id] = v.Data()
	return id
}

// stepUp performs a real step-up on the account's current session.
func (k *kit) stepUp(account ids.ID, email string) {
	k.T.Helper()
	n := len(k.Mail.Messages(email, identity.TemplateVerificationCode))
	c := k.Actor(account, "POST", "/auth/step-up/challenge", "", nil)
	if c.Status != 202 {
		k.T.Fatalf("step-up challenge %d %s", c.Status, c.Raw)
	}
	if r := k.Actor(account, "POST", "/auth/step-up/verify", "", map[string]any{"challenge_id": c.Data()["challenge_id"], "code": k.Mail.Code(k.T, email, n+1)}); r.Status != 200 {
		k.T.Fatalf("step-up verify %d %s", r.Status, r.Raw)
	}
}

func roleID(t *testing.T, k *kit, admin ids.ID, firm, key string) string {
	t.Helper()
	for _, it := range k.Actor(admin, "GET", "/firms/"+firm+"/roles", "", nil).Items() {
		if r := it.(map[string]any); r["key"] == key {
			return r["id"].(string)
		}
	}
	t.Fatalf("role %s not found", key)
	return ""
}

// activeFirm creates a firm for a company representative and verifies its
// KYB through the verification-service double.
func activeFirm(t *testing.T, k *kit, fake *fakeVerification, email, reg string) (ids.ID, string) {
	t.Helper()
	admin := k.accountAs(email, identity.TypeCompanyRep, nil)
	f := k.Actor(admin, "POST", "/firms", "firm-"+reg, map[string]any{"legal_name": "Lagos Estates Ltd", "registration_number": reg, "country_code": "NG"})
	if f.Status != 201 || f.Data()["state"] != "DRAFT" || f.Data()["my_role"] != "FIRM_ADMIN" {
		t.Fatalf("create firm %d %s", f.Status, f.Raw)
	}
	firm := f.Data()["id"].(string)
	kyb := k.Actor(admin, "POST", "/verification-cases", "kyb-"+reg, map[string]any{"verification_type": "BUSINESS", "firm_id": firm})
	if kyb.Status != 201 {
		t.Fatalf("kyb %d %s", kyb.Status, kyb.Raw)
	}
	ref := kyb.Data()
	if r := k.Actor(admin, "POST", "/verification-cases/"+ref["id"].(string)+"/submit", "kyb-sub-"+reg, map[string]any{"version": ref["version"]}); r.Status != 200 {
		t.Fatalf("kyb submit %d %s", r.Status, r.Raw)
	}
	if s := k.Actor(admin, "GET", "/firms/"+firm, "", nil).Data()["state"]; s != "KYB_PENDING" {
		t.Fatalf("firm after KYB submission %v", s)
	}
	exp := time.Now().Add(365 * 24 * time.Hour)
	fake.decide(ref["verification_id"].(string), "VERIFIED", &exp)
	k.Actor(admin, "GET", "/verification-cases/"+ref["id"].(string), "", nil)
	if s := k.Actor(admin, "GET", "/firms/"+firm, "", nil).Data()["state"]; s != "ACTIVE" {
		t.Fatalf("firm after KYB verified %v", s)
	}
	return admin, firm
}

func firmKit(t *testing.T) (*kit, *fakeVerification) {
	fake, srv := newFakeVerification(t)
	k := newKitWithVerification(t, func(rt *domainkit.Runtime) verification.Client {
		c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: srv.URL, Audience: string(platform.VerificationService), Tokens: rt.Cfg.Identity.Signer, Timeout: 5 * time.Second, MaxAttempts: 1})
		if err != nil {
			t.Fatal(err)
		}
		return c
	})
	return k, fake
}

// invite sends an invitation and returns its id and the emailed token.
func invite(t *testing.T, k *kit, admin ids.ID, firm, email, role, key string) (string, string) {
	t.Helper()
	inv := k.Actor(admin, "POST", "/firms/"+firm+"/staff-invitations", key, map[string]any{"email": email, "role_id": role})
	if inv.Status != 201 {
		t.Fatalf("invite %s %d %s", email, inv.Status, inv.Raw)
	}
	if strings.Contains(string(inv.Raw), "token") {
		t.Fatal("the invitation token must never be returned by the API")
	}
	msgs := k.Mail.Messages(email, firms.TemplateStaffInvitation)
	if len(msgs) == 0 {
		t.Fatalf("no invitation email to %s", email)
	}
	u, err := url.Parse(msgs[len(msgs)-1].Variables["accept_url"])
	if err != nil || u.Query().Get("invitation_id") != inv.Data()["id"] {
		t.Fatalf("accept url %v", msgs[len(msgs)-1].Variables)
	}
	return inv.Data()["id"].(string), u.Query().Get("token")
}

// TestFirmKYBStaffInvitationAndNoSelfEscalation covers PM-02 firm creation,
// KYB gating, invitation-only staff accounts (S04-01, S04-17, S04-18,
// S09-01) and the no-self-escalation and last-admin rules.
func TestFirmKYBStaffInvitationAndNoSelfEscalation(t *testing.T) {
	k, fake := firmKit(t)
	indep := k.Account("solo@pm.test")
	if r := k.Actor(indep, "POST", "/firms", "f-solo", map[string]any{"legal_name": "Solo Ltd", "registration_number": "RC1", "country_code": "NG"}); r.Status != 403 {
		t.Fatalf("independent managers cannot create firms: %d", r.Status)
	}
	admin, firm := activeFirm(t, k, fake, "ada@firm.test", "RC12345")
	if n := len(k.Actor(admin, "GET", "/firms/"+firm+"/roles", "", nil).Items()); n != len(firms.SystemRoles) {
		t.Fatalf("system roles %d", n)
	}
	if r := k.Actor(indep, "GET", "/firms/"+firm, "", nil); r.Status != 404 {
		t.Fatalf("non-members cannot see the firm: %d", r.Status)
	}
	b := k.Actor(admin, "POST", "/firms/"+firm+"/branches", "br-1", map[string]any{"name": "Lekki", "region_code": "NG-LA", "city": "Lagos"})
	if b.Status != 201 {
		t.Fatalf("branch %d %s", b.Status, b.Raw)
	}
	if r := k.Actor(admin, "POST", "/firms/"+firm+"/branches", "br-2", map[string]any{"name": "lekki", "region_code": "NG-LA"}); r.Status != 409 {
		t.Fatalf("duplicate branch %d", r.Status)
	}
	if r := k.Actor(admin, "POST", "/firms/"+firm+"/teams", "tm-1", map[string]any{"name": "Field", "branch_id": b.Data()["id"]}); r.Status != 201 {
		t.Fatalf("team %d %s", r.Status, r.Raw)
	}

	inspectorRole := roleID(t, k, admin, firm, "FIELD_INSPECTOR")
	if r := k.Actor(admin, "POST", "/firms/"+firm+"/staff-invitations", "inv-nostep", map[string]any{"email": "ivy@staff.test", "role_id": inspectorRole}); r.Status != 403 {
		t.Fatalf("inviting needs a recent step-up: %d %s", r.Status, r.Raw)
	}
	k.stepUp(admin, "ada@firm.test")
	invID, token := invite(t, k, admin, firm, "ivy@staff.test", inspectorRole, "inv-1")

	// STAFF accounts exist only through an invitation for that address.
	if r := k.Public("POST", "/auth/register", map[string]any{"email": "ivy@staff.test", "phone": "+2348030000001", "display_name": "Ivy", "account_type": "STAFF"}, nil); r.Status != 400 {
		t.Fatalf("STAFF without invitation: %d", r.Status)
	}
	if r := k.Public("POST", "/auth/register", map[string]any{"email": "mallory@staff.test", "phone": "+2348030000002", "display_name": "Mallory", "account_type": "STAFF", "invitation_token": token}, nil); r.Status != 400 {
		t.Fatalf("invitation token for another address: %d", r.Status)
	}
	ivy := k.accountAs("ivy@staff.test", identity.TypeStaff, map[string]any{"invitation_token": token})
	if r := k.Actor(ivy, "POST", "/staff-invitations/"+invID+"/accept", "acc-bad", map[string]any{"token": "wrong"}); r.Status != 400 {
		t.Fatalf("wrong token: %d", r.Status)
	}
	if r := k.Actor(indep, "POST", "/staff-invitations/"+invID+"/accept", "acc-other", map[string]any{"token": token}); r.Status != 400 {
		t.Fatalf("another account cannot accept: %d", r.Status)
	}
	acc := k.Actor(ivy, "POST", "/staff-invitations/"+invID+"/accept", "acc-1", map[string]any{"token": token})
	if acc.Status != 200 {
		t.Fatalf("accept %d %s", acc.Status, acc.Raw)
	}
	if r := k.Actor(ivy, "POST", "/staff-invitations/"+invID+"/accept", "acc-2", map[string]any{"token": token}); r.Status != 400 {
		t.Fatalf("an accepted invitation is single-use: %d", r.Status)
	}
	if roles := k.Actor(ivy, "GET", "/memberships", "", nil).Items(); len(roles) != 1 || roles[0].(map[string]any)["role_key"] != "FIELD_INSPECTOR" {
		t.Fatalf("memberships %v", roles)
	}

	// A field inspector administers nothing.
	k.stepUp(ivy, "ivy@staff.test")
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"POST", "/firms/" + firm + "/staff-invitations", map[string]any{"email": "x@y.test", "role_id": inspectorRole}},
		{"POST", "/firms/" + firm + "/roles", map[string]any{"key": "X_ROLE", "name": "Xx", "capabilities": []string{"report.submit"}}},
		{"POST", "/firms/" + firm + "/branches", map[string]any{"name": "Ikeja", "region_code": "NG-LA"}},
		{"GET", "/firms/" + firm + "/staff-invitations", nil},
	} {
		if r := k.Actor(ivy, c.method, c.path, "ivy-"+c.path, c.body); r.Status != 403 {
			t.Fatalf("inspector %s %s: %d %s", c.method, c.path, r.Status, r.Raw)
		}
	}

	// A staff administrator cannot hand out what they do not hold.
	if r := k.Actor(admin, "POST", "/firms/"+firm+"/roles", "role-bad", map[string]any{"key": "BOGUS", "name": "Bogus", "capabilities": []string{"root.everything"}}); r.Status != 400 {
		t.Fatalf("unknown capability: %d", r.Status)
	}
	sr := k.Actor(admin, "POST", "/firms/"+firm+"/roles", "role-1", map[string]any{"key": "STAFF_ADMIN", "name": "Staff admin", "capabilities": []string{"staff.manage", "inspection.perform", "report.submit", "maintenance.coordinate"}})
	if sr.Status != 201 {
		t.Fatalf("custom role %d %s", sr.Status, sr.Raw)
	}
	members := k.Actor(admin, "GET", "/firms/"+firm+"/members", "", nil).Items()
	var ivyMember map[string]any
	for _, m := range members {
		if m.(map[string]any)["account_id"] == ivy.String() {
			ivyMember = m.(map[string]any)
		}
	}
	promote := k.Actor(admin, "PATCH", "/firms/"+firm+"/members/"+ivyMember["id"].(string), "promote-1", map[string]any{"role_id": sr.Data()["id"], "version": ivyMember["version"]})
	if promote.Status != 200 || promote.Data()["role_key"] != "STAFF_ADMIN" {
		t.Fatalf("promote %d %s", promote.Status, promote.Raw)
	}
	// ivy's step-up from above is still within its 10-minute window.
	if r := k.Actor(ivy, "POST", "/firms/"+firm+"/staff-invitations", "esc-1", map[string]any{"email": "fin@staff.test", "role_id": roleID(t, k, admin, firm, "FINANCE_VIEWER")}); r.Status != 403 {
		t.Fatalf("inviting into a role with capabilities the actor lacks: %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(ivy, "PATCH", "/firms/"+firm+"/members/"+ivyMember["id"].(string), "esc-2", map[string]any{"role_id": roleID(t, k, admin, firm, "FIRM_ADMIN"), "version": promote.Data()["version"]}); r.Status != 403 {
		t.Fatalf("self-promotion: %d %s", r.Status, r.Raw)
	}
	if _, tok := invite(t, k, ivy, firm, "fred@staff.test", inspectorRole, "inv-2"); tok == "" {
		t.Fatal("a staff admin may invite into roles within their own capabilities")
	}

	// The last administrator can be neither removed nor demoted.
	var adminMember map[string]any
	for _, m := range k.Actor(admin, "GET", "/firms/"+firm+"/members", "", nil).Items() {
		if m.(map[string]any)["account_id"] == admin.String() {
			adminMember = m.(map[string]any)
		}
	}
	if r := k.Actor(ivy, "POST", "/firms/"+firm+"/members/"+adminMember["id"].(string)+"/revoke", "rv-admin", map[string]any{"reason": "Takeover attempt"}); r.Status != 409 {
		t.Fatalf("last admin removal: %d %s", r.Status, r.Raw)
	}
	if n := k.scalar(`SELECT count(*) FROM staff_assignment_history WHERE firm_id=$1`, firm).(int64); n < 5 {
		t.Fatalf("history entries %d", n)
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `DELETE FROM staff_assignment_history`); err == nil {
		t.Fatal("staff history must be append-only")
	}
}

// TestStaffScopeGrantsAndImmediateRevocation covers S08-07 and S09-02: the
// effective scope intersection, per-mandate grants, the internal readback
// for sources and immediate loss of access when a member is removed.
func TestStaffScopeGrantsAndImmediateRevocation(t *testing.T) {
	k, fake := firmKit(t)
	admin, firm := activeFirm(t, k, fake, "bola@firm.test", "RC777")
	k.stepUp(admin, "bola@firm.test")
	invID, token := invite(t, k, admin, firm, "ike@staff.test", roleID(t, k, admin, firm, "FIELD_INSPECTOR"), "inv-ike")
	ike := k.accountAs("ike@staff.test", identity.TypeStaff, map[string]any{"invitation_token": token})
	membership := k.Actor(ike, "POST", "/staff-invitations/"+invID+"/accept", "acc-ike", map[string]any{"token": token}).Data()["membership_id"].(string)

	// A firm-held owner mandate (PM-04 sets firm_id from the agreement).
	h := k.Kit
	assignment, property := ids.New(), ids.New()
	ends := time.Now().UTC().Add(60 * 24 * time.Hour)
	if err := h.Deliver(delegationConsumer(), delegationHandler(h), ownerEvent(t, "manager.assignment.created.v1", assignment, assignmentPayload(assignment, property, admin, "ACTIVE", 1, ends))); err != nil {
		t.Fatal(err)
	}
	mandate := k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, assignment).(string)
	other := ids.New().String()
	authz := func(account ids.ID, capability, mandateID string) map[string]any {
		path := "/manager-staff-authorizations/" + account.String() + "?firm_id=" + firm + "&capability=" + capability
		if mandateID != "" {
			path += "&mandate_source=OWNER&mandate_id=" + mandateID
		}
		// Sources call this readback; Business and Owner are both allow-listed.
		r := k.Service(platform.BusinessOperationsService, ids.Nil, "GET", path, "", nil)
		if r.Status != 200 {
			t.Fatalf("authz %d %s", r.Status, r.Raw)
		}
		return r.Data()
	}
	if d := authz(ike, "inspection.perform", mandate); d["allowed"] != false || d["reason"] != "MANDATE_NOT_HELD_BY_FIRM" {
		t.Fatalf("mandate not yet held by the firm: %v", d)
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE owner_mandates SET firm_id=$1 WHERE id=$2`, firm, mandate); err != nil {
		t.Fatal(err)
	}
	if d := authz(ike, "inspection.perform", mandate); d["allowed"] != false || d["reason"] != "NO_SCOPE_GRANT" {
		t.Fatalf("no grant yet: %v", d)
	}
	if d := authz(admin, "inspection.perform", mandate); d["allowed"] != true || d["reason"] != "ROLE_ALL_MANDATES" {
		t.Fatalf("firm admin is firm-wide: %v", d)
	}
	if d := authz(ike, "finance.view", ""); d["allowed"] != false || d["reason"] != "ROLE_LACKS_CAPABILITY" {
		t.Fatalf("role lacks capability: %v", d)
	}
	if r := k.Actor(admin, "POST", "/firms/"+firm+"/scope-grants", "g-bad", map[string]any{"membership_id": membership, "mandate_source": "OWNER", "mandate_id": mandate, "capabilities": []string{"listing.manage"}}); r.Status != 403 {
		t.Fatalf("a grant cannot widen the member's role: %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(admin, "POST", "/firms/"+firm+"/scope-grants", "g-other", map[string]any{"membership_id": membership, "mandate_source": "OWNER", "mandate_id": other, "capabilities": []string{"inspection.perform"}}); r.Status != 404 {
		t.Fatalf("a grant needs a firm-held mandate: %d", r.Status)
	}
	revision := func() string {
		rows := k.Actor(ike, "GET", "/memberships", "", nil)
		if rows.Status != 200 || len(rows.Items()) != 1 {
			t.Fatalf("membership revision %d", rows.Status)
		}
		v := rows.Items()[0].(map[string]any)["scope_revision"].(string)
		if len(v) != 64 {
			t.Fatal("missing scope revision")
		}
		return v
	}
	empty := revision()
	g := k.Actor(admin, "POST", "/firms/"+firm+"/scope-grants", "g-1", map[string]any{"membership_id": membership, "mandate_source": "OWNER", "mandate_id": mandate, "capabilities": []string{"inspection.perform", "report.submit"}})
	if g.Status != 201 {
		t.Fatalf("grant %d %s", g.Status, g.Raw)
	}
	if d := authz(ike, "inspection.perform", mandate); d["allowed"] != true || d["reason"] != "SCOPE_GRANT" || d["membership_version"] == nil {
		t.Fatalf("granted: %v", d)
	}
	if d := authz(ike, "maintenance.coordinate", mandate); d["allowed"] != false {
		t.Fatalf("only granted capabilities: %v", d)
	}
	if r := k.Service(platform.ArtisanService, ids.Nil, "GET", "/manager-staff-authorizations/"+ike.String()+"?firm_id="+firm+"&capability=report.submit", "", nil); r.Status != 403 {
		t.Fatalf("caller allow-list: %d", r.Status)
	}

	// Revoking the grant, then the member, ends access immediately.
	granted := revision()
	if granted == empty || granted != revision() {
		t.Fatal("grant not reflected consistently")
	}
	if r := k.Actor(admin, "POST", "/scope-grants/"+g.Data()["id"].(string)+"/revoke", "gr-1", nil); r.Status != 200 {
		t.Fatalf("revoke grant %d", r.Status)
	}
	if d := authz(ike, "inspection.perform", mandate); d["allowed"] != false {
		t.Fatalf("revoked grant: %v", d)
	}
	if revision() != empty {
		t.Fatal("revocation not reflected")
	}
	k.Actor(admin, "POST", "/firms/"+firm+"/scope-grants", "g-2", map[string]any{"membership_id": membership, "mandate_source": "OWNER", "mandate_id": mandate, "capabilities": []string{"inspection.perform"}})
	// Continuity: the departing member's open task and the key they hold
	// pass to the named successor (the admin).
	task, key := ids.New(), ids.New()
	if _, err := k.RT.Pool.Exec(context.Background(), `INSERT INTO field_tasks(id,mandate_source,mandate_id,manager_owner_type,manager_owner_id,property_id,kind,capability,title,state,assignee_id,created_by)
		VALUES($1,'OWNER',$2,'FIRM',$3,$4,'INSPECTION','inspection.perform','Quarterly inspection','IN_PROGRESS',$5,$6)`, task, mandate, firm, ids.New(), ike, admin); err != nil {
		t.Fatal(err)
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `INSERT INTO key_references(id,mandate_source,mandate_id,property_id,kind,label,custodian_id,created_by) VALUES($1,'OWNER',$2,$3,'PHYSICAL_KEY','Front door set',$4,$5)`,
		key, mandate, ids.New(), ike, admin); err != nil {
		t.Fatal(err)
	}
	if r := k.Actor(admin, "POST", "/firms/"+firm+"/members/"+membership+"/revoke", "rv-ike-x", map[string]any{"reason": "Left the company", "successor_member_id": membership}); r.Status != 400 {
		t.Fatalf("a member cannot succeed itself: %d %s", r.Status, r.Raw)
	}
	rv := k.Actor(admin, "POST", "/firms/"+firm+"/members/"+membership+"/revoke", "rv-ike", map[string]any{"reason": "Left the company", "successor_member_id": k.scalar(`SELECT id::text FROM staff_memberships WHERE firm_id=$1 AND account_id=$2 AND state='ACTIVE'`, firm, admin)})
	if rv.Status != 200 {
		t.Fatalf("revoke member %d %s", rv.Status, rv.Raw)
	}
	if c := rv.Data()["continuity"].(map[string]any); c["tasks_reassigned"] != 1.0 || c["keys_transferred"] != 1.0 {
		t.Fatalf("continuity %v", c)
	}
	if s := k.scalar(`SELECT state||':'||assignee_id::text FROM field_tasks WHERE id=$1`, task); s != "ASSIGNED:"+admin.String() {
		t.Fatalf("task after departure %v", s)
	}
	if s := k.scalar(`SELECT custodian_id::text FROM key_references WHERE id=$1`, key); s != admin.String() {
		t.Fatalf("key custody after departure %v", s)
	}
	if d := authz(ike, "inspection.perform", mandate); d["allowed"] != false || d["reason"] != "NOT_A_MEMBER" {
		t.Fatalf("removed member: %v", d)
	}
	if r := k.Actor(ike, "GET", "/firms/"+firm, "", nil); r.Status != 404 {
		t.Fatalf("removed member cannot see the firm: %d", r.Status)
	}
	if n := k.scalar(`SELECT count(*) FROM staff_scope_grants WHERE membership_id=$1 AND state='ACTIVE'`, membership).(int64); n != 0 {
		t.Fatal("a removed member's grants end with the membership")
	}
	if n := k.scalar(`SELECT count(*) FROM outbox_events WHERE event_type='property_manager.staff.scope.changed.v1'`).(int64); n < 4 {
		t.Fatalf("scope events %d", n)
	}

	// Suspending the firm (KYB expired) suspends every member's operational scope.
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE manager_firms SET state='SUSPENDED',version=version+1 WHERE id=$1`, firm); err != nil {
		t.Fatal(err)
	}
	if d := authz(admin, "inspection.perform", mandate); d["allowed"] != false || d["reason"] != "FIRM_NOT_ACTIVE" {
		t.Fatalf("suspended firm: %v", d)
	}
}

// TestCapacityRulesAndLastUnitRace covers S09-03.
func TestCapacityRulesAndLastUnitRace(t *testing.T) {
	k, fake := firmKit(t)
	indep := k.Account("cap@pm.test")
	admin, firm := activeFirm(t, k, fake, "cara@firm.test", "RC555")
	if r := k.Actor(admin, "POST", "/capacity-rules", "c-own", map[string]any{"service_code": "LONG_LET_MANAGEMENT", "property_category": "RESIDENTIAL", "region_code": "NG-LA", "max_units": 10}); r.Status != 403 {
		t.Fatalf("a firm representative publishes firm capacity, not their own: %d", r.Status)
	}
	own := k.Actor(indep, "POST", "/capacity-rules", "c-1", map[string]any{"service_code": "LONG_LET_MANAGEMENT", "property_category": "RESIDENTIAL", "region_code": "NG-LA", "max_units": 1})
	if own.Status != 201 || own.Data()["owner_type"] != "ACCOUNT" {
		t.Fatalf("own capacity %d %s", own.Status, own.Raw)
	}
	if r := k.Actor(indep, "POST", "/capacity-rules", "c-2", map[string]any{"service_code": "LONG_LET_MANAGEMENT", "property_category": "RESIDENTIAL", "region_code": "NG-LA", "max_units": 5}); r.Status != 409 {
		t.Fatalf("duplicate active rule: %d", r.Status)
	}
	fr := k.Actor(admin, "POST", "/capacity-rules", "c-3", map[string]any{"firm_id": firm, "service_code": "SHORT_LET_MANAGEMENT", "property_category": "HOSPITALITY", "region_code": "NG-LA", "max_units": 20})
	if fr.Status != 201 || fr.Data()["owner_type"] != "FIRM" {
		t.Fatalf("firm capacity %d %s", fr.Status, fr.Raw)
	}
	if r := k.Actor(indep, "PATCH", "/capacity-rules/"+fr.Data()["id"].(string), "c-steal", map[string]any{"max_units": 1, "version": 1}); r.Status != 404 {
		t.Fatalf("another manager's rule: %d", r.Status)
	}

	// Ten concurrent requests for the last unit: exactly one reservation.
	rule, _ := ids.Parse(own.Data()["id"].(string))
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, exhausted := 0, 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := database.WithTx(context.Background(), k.RT.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
				_, err := firms.Reserve(ctx, tx, rule, 1, "APPOINTMENT", ids.New(), time.Now().Add(time.Hour))
				return err
			})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case strings.Contains(err.Error(), "remaining capacity"):
				exhausted++
			default:
				t.Errorf("reserve: %v", err)
			}
		}()
	}
	wg.Wait()
	if ok != 1 || exhausted != 9 {
		t.Fatalf("last-unit race: %d reserved, %d exhausted", ok, exhausted)
	}
	got := k.Actor(indep, "GET", "/capacity-rules", "", nil).Items()[0].(map[string]any)
	if got["units_in_use"].(float64) != 1 {
		t.Fatalf("units in use %v", got["units_in_use"])
	}
	if r := k.Actor(indep, "PATCH", "/capacity-rules/"+rule.String(), "c-shrink", map[string]any{"max_units": 1, "active": false, "version": got["version"]}); r.Status != 200 {
		t.Fatalf("deactivate %d %s", r.Status, r.Raw)
	}
	// An expired hold stops counting; releasing frees the unit.
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE capacity_reservations SET expires_at=now()-interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	if n := k.Actor(indep, "GET", "/capacity-rules", "", nil).Items()[0].(map[string]any)["units_in_use"].(float64); n != 0 {
		t.Fatalf("expired hold still counted: %v", n)
	}
	if err := firms.New(k.RT, firms.Deps{}).Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := k.scalar(`SELECT state FROM capacity_reservations LIMIT 1`); s != "EXPIRED" {
		t.Fatalf("sweep %v", s)
	}
}

// TestShiftsRefuseOverlap covers shift scheduling (S09-04 manual scheduling).
func TestShiftsRefuseOverlap(t *testing.T) {
	k, fake := firmKit(t)
	admin, firm := activeFirm(t, k, fake, "dee@firm.test", "RC999")
	var membership string
	for _, m := range k.Actor(admin, "GET", "/firms/"+firm+"/members", "", nil).Items() {
		membership = m.(map[string]any)["id"].(string)
	}
	start := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Hour)
	shift := func(key string, from, to time.Time) int {
		return k.Actor(admin, "POST", "/shifts", key, map[string]any{"firm_id": firm, "membership_id": membership, "starts_at": from, "ends_at": to, "kind": "REGULAR"}).Status
	}
	if s := shift("s-1", start, start.Add(8*time.Hour)); s != 201 {
		t.Fatalf("shift %d", s)
	}
	if s := shift("s-2", start.Add(4*time.Hour), start.Add(10*time.Hour)); s != 409 {
		t.Fatalf("overlap %d", s)
	}
	if s := shift("s-3", start.Add(8*time.Hour), start.Add(12*time.Hour)); s != 201 {
		t.Fatalf("adjacent %d", s)
	}
	if s := shift("s-4", start, start.Add(30*time.Hour)); s != 400 {
		t.Fatalf("over 24h %d", s)
	}
	if r := k.Actor(admin, "GET", "/shifts?firm_id="+firm+"&from=2028-03-01T00:00:00Z&to=2028-02-01T00:00:00Z", "", nil); r.Status != 400 {
		t.Fatalf("inverted range %d", r.Status)
	}
	if got := shift("before-membership", start.Add(-96*time.Hour), start.Add(-92*time.Hour)); got != 404 {
		t.Fatalf("before membership %d", got)
	}
	k.stepUp(admin, "dee@firm.test")
	if r := k.Actor(admin, "PATCH", "/firms/"+firm+"/members/"+membership, "end-last-admin", map[string]any{"version": 1, "effective_to": start.Add(72 * time.Hour)}); r.Status != 409 || errCode(r) != "LAST_ADMIN" {
		t.Fatalf("last admin term %d %s", r.Status, errCode(r))
	}
	if n := len(k.Actor(admin, "GET", "/shifts?firm_id="+firm, "", nil).Items()); n != 2 {
		t.Fatalf("shifts %d", n)
	}
}

func delegationConsumer() string { return delegation.OwnerConsumer }

func delegationHandler(k *domaintest.Kit) domainkit.Handler { return delegation.OwnerHandler(k.RT) }
