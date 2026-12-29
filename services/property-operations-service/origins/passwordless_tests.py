"""How the pinned origin tests run now that nobody has a password.

The archived sources sign people up and in with a password. Nothing accepts one
any more, so a person proves an address with a one-time code instead. Every
archived test is still accounted for, in exactly one of three ways:

PORTED      files whose subject is sign-in itself. The checked-in file has the
            same test names and keeps each assertion that still has a meaning.
HOOKS       exact replacements in files that only sign in on the way to their
            subject. A hook that no longer matches stops the run.
SUPERSEDED  tests of password storage alone, with the test that now proves the
            same protection. The run stops when that test does not exist.
"""
import re

PORTED = {
    "owner": {"harness_test.go", "auth_test.go", "mfa_test.go"},
    "business": {"auth_test.go", "auth_http_test.go", "business_http_harness_test.go", "mfa_test.go", "mfa_delivery_test.go"},
}

SUPERSEDED = {
    # No password is stored, so none can be rehashed at sign-in: the accounts
    # that had one must survive losing it.
    ("owner", "security_operability_test.go", "TestPasswordHashUpgradePreservesSuccessfulAuthentication"): "TestPasswordlessMigrationKeepsEveryAccount",
    # The same race, between a waiting sign-in and a change of its credential.
    ("owner", "security_operability_test.go", "TestConcurrentPasswordResetCannotBeOverwrittenByRehash"): "TestSignInCodeCannotOutliveItsAddress",
    ("owner", "mfa_test.go", "TestPasswordChangeForgotResetAndNoEnumeration"): "TestSignInCodesReplacePasswordsWithoutEnumeration",
}

OWNER_STEP_UP = '''	h.expect(h.do(call{method: "POST", path: "/api/v1/owner/auth/step-up", token: o.access, body: map[string]any{"method": "PASSWORD", "password": o.password}}), 200, "")
'''


def upgrade(last):
    """Hooks of an upgrade test that begins at an early schema.

    The helpers create a company for a person, whom that schema did not know.
    Its last migration lends them the column, which leaves again before the
    upgrade: the accounts arrive there as they really were, password included.
    """
    return [("		previous[entry.Name()] = &fstest.MapFile{Data: raw}\n",
             f"""		if entry.Name()[:5] == "{last}" {{
			raw = lendPerson(raw)
		}}
		previous[entry.Name()] = &fstest.MapFile{{Data: raw}}
""", 1),
            (":= migrate.Open(c.db.URL)\n", ":= migrate.Open(c.db.URL)\n	c.returnPerson()\n", 1)]


HOOKS = {
    ("owner", "lifecycle_test.go"): [
        # A suspended person gets the usual answer and no code. Its refusal of a
        # code sent earlier is TestOwnerBlockedSignInIsRecorded.
        ('''	r, _ = h.login(o, o.device)
	h.expect(r, 403, "ACCOUNT_UNAVAILABLE")
''', '''	sent := h.notify.count()
	r, _ = h.auth("login", o.device, map[string]any{"email": o.email})
	h.expect(r, 202, "")
	h.app.Service.Wait()
	if h.notify.count() != sent {
		t.Fatal("a suspended account was sent a sign-in code")
	}
''', 1),
        (OWNER_STEP_UP, "\th.stepUp(o)\n", 2),
        ('''	r, _ = h.login(o, o.device)
	h.expect(r, 401, "INVALID_CREDENTIALS") // closed accounts release their email
''', '''	// Closed accounts release their email: the answer is the usual one, but no
	// code is sent and nothing opens.
	sent := h.notify.count()
	r, _ = h.auth("login", o.device, map[string]any{"email": o.email})
	h.expect(r, 202, "")
	h.app.Service.Wait()
	if h.notify.count() != sent {
		t.Fatal("a closed account was sent a sign-in code")
	}
''', 1),
        ('''		body: map[string]any{"email": o.email, "password": "correct horse battery", "display_name": "New"}}), 201, "")
''', '''		body: map[string]any{"email": o.email, "phone": "+2348055555557", "display_name": "New"}}), 202, "")
	if h.count(`SELECT count(*) FROM owner_accounts WHERE email=$1 AND status='PENDING_VERIFICATION' AND account_id<>$2`, o.email, o.id) != 1 || h.status(o.id) != "CLOSED" {
		t.Fatal("the address did not open a new account")
	}
''', 1),
    ],
    ("owner", "contract_test.go"): [
        # The answer of a retired password route is documented in OpenAPI, but
        # nobody should send one of those requests: Postman has none.
        ("	for _, r := range routes {\n		found := false\n", """	for _, r := range routes {
		found := false
		switch r {
		case "POST /api/v1/owner/auth/password/forgot", "POST /api/v1/owner/auth/password/reset", "POST /api/v1/owner/me/password",
			"POST /api/v1/owner/auth/forgot-password", "POST /api/v1/owner/auth/reset-password":
			for _, q := range reqs {
				if match(r, q) {
					t.Errorf("Postman still sends a password: %s", r)
				}
			}
			continue
		}
""", 1),
    ],
    ("owner", "specpaths_test.go"): [
        ('body: map[string]any{"email": o.email}}), 202, "")', 'body: map[string]any{"email": o.email}}), 410, "PASSWORDS_NOT_USED")', 1),
    ],
    ("owner", "security_operability_test.go"): [
        # The sign-in address is no second factor; a confirmed phone is.
        ('body: map[string]any{"method": "EMAIL"}})\n	h.expect(r, 202, "")', 'body: map[string]any{"method": "SMS"}})\n	h.expect(r, 202, "")', 1),
        ("code := h.notify.lastCode(t, o.email)", "code := h.notify.lastCode(t, o.phone)", 1),
        ('body: map[string]any{"method": "EMAIL", "challenge_id"', 'body: map[string]any{"method": "SMS", "challenge_id"', 1),
        ('path: api + "/auth/step-up", token: o.access, body: map[string]any{"method": "PASSWORD", "password": o.password}', 'path: api + "/auth/step-up/challenge", token: o.access, body: map[string]any{"method": "EMAIL"}', 1),
        ('	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/passwords"\n', "", 1),
    ],
    ("business", "annex_d_upgrade_test.go"): upgrade("00037"),
    ("business", "crm_upgrade_test.go"): upgrade("00011"),
    ("business", "pms_fiscal_upgrade_test.go"): upgrade("00018"),
    ("business", "sections_08_11_upgrade_test.go"): upgrade("00026"),
    ("business", "hierarchy_test.go"): [
        ('h.service.Login(t.Context(), businessauth.Login{Email: b.email, Password: b.password, OrganisationID: org}, "branch-viewer")', 'h.service.Open(t.Context(), b.registered.AccountID, org, "branch-viewer", nil)', 1),
        ("b.tokens = *logged.Tokens", "b.tokens = logged", 1),
        ('	businessauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"\n', "", 1),
    ],
    ("business", "staff_test.go"): [
        ('h.service.Login(t.Context(), businessauth.Login{Email: "invited-staff@example.test", Password: "correct horse battery"}, "invited-client")', 'h.service.Open(t.Context(), invitation.Data.Account, owner.registered.OrganisationID, "invited-client", nil)', 1),
        ('''	body := map[string]any{"invitation_token": string(token), "password": "correct horse battery", "display_name": "Invited Staff"}
	status, raw := h.call(nil, "POST", "/staff/invitations/accept", body, nil)
	if status != 200 {
		t.Fatalf("accept %d %s", status, raw)
	}
	if status, _ := h.call(nil, "POST", "/staff/invitations/accept", body, nil); status != 409 {
		t.Fatalf("single-use invitation %d", status)
	}
''', '''	// Nobody joins without signing in first. The invitation then makes the
	// prepared account theirs, once.
	if status, raw := h.call(nil, "POST", "/staff/invitations/accept", map[string]any{"invitation_token": string(token)}, nil); status != 410 {
		t.Fatalf("accept without signing in %d %s", status, raw)
	}
	invited := businessauth.Person{ID: ids.New(), Email: "invited-staff@example.test", DisplayName: "Invited Staff"}
	if accepted, err := h.domain.AcceptInvitation(t.Context(), string(token), "test", invited); err != nil || accepted["account_id"] != invitation.Data.Account {
		t.Fatalf("accept %v %v", accepted, err)
	}
	if status, _ := h.call(h.user(), "POST", "/staff/invitations/accept", map[string]any{"invitation_token": string(token)}, nil); status != 409 {
		t.Fatalf("single-use invitation %d", status)
	}
''', 1),
        ('h.service.Login(t.Context(), businessauth.Login{Email: "invited-staff@example.test", Password: "correct horse battery", OrganisationID: owner.registered.OrganisationID}, "staff-client")', 'h.service.Open(t.Context(), invitation.Data.Account, owner.registered.OrganisationID, "staff-client", nil)', 1),
        ('tokens: *logged.Tokens, email: "invited-staff@example.test", password: "correct horse battery"}', 'tokens: logged, email: "invited-staff@example.test"}', 1),
        ('	status, raw = h.call(staff, "GET", "/branches", nil, nil)', '	status, raw := h.call(staff, "GET", "/branches", nil, nil)', 1),
    ],
    ("business", "notification_events_test.go"): [
        ('service.Register(t.Context(), businessauth.Registration{Email: email, Password: "correct horse battery", DisplayName: "Notification Owner", OrganisationName: "Notification Business"}, "notification-register")', 'service.CreateCompany(t.Context(), businessauth.Person{ID: ids.New(), Email: email, DisplayName: "Notification Owner"}, "Notification Business", "notification-register")', 1),
    ],
    ("business", "pms_reconciliation_test.go"): [
        ('''	// Perform real TOTP step-up at the controlled clock; no MFA timestamp,
	// permission or owning guest record is fabricated to obtain the decision.
''', '''	// The person's one identity reports their fresh second factor at the
	// controlled clock; no permission or owning guest record is fabricated.
''', 1),
        ('''		if e = c.service.StepUp(t.Context(), u.registered.AccountID, u.tokens.SessionID, (credentials.TOTP{}).Code(u.totpSecret, credentials.Step(c.service.Now())), false); e != nil {
			t.Fatal(e)
		}
''', "\t\tc.secure(u)\n", 1),
        ('	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth/credentials"\n', "", 1),
    ],
    ("business", "security_concurrency_test.go"): [
        ('service.Register(ctx, businessauth.Registration{Email: "security@example.test", Password: "correct horse battery", DisplayName: "Security test", OrganisationName: "Test business"}, "security-register")', 'service.CreateCompany(ctx, businessauth.Person{ID: ids.New(), Email: "security@example.test", DisplayName: "Security test"}, "Test business", "security-register")', 1),
        ('service.Login(ctx, businessauth.Login{Email: "security@example.test", Password: "correct horse battery", OrganisationID: registered.OrganisationID}, "security-client")', 'service.Open(ctx, registered.AccountID, registered.OrganisationID, "security-client", nil)', 1),
        ("logged.Tokens.", "logged.", None),
        ('''service.ChangePassword(ctx, registered.AccountID, logged.SessionID, "correct horse battery", "a different secure passphrase")''', "service.Revoke(ctx, registered.AccountID, logged.SessionID, true)", 1),
        ('t.Fatal("password change left sessions active")', 't.Fatal("signing out everywhere left sessions active")', 1),
        ('''	if _, err := service.Login(ctx, businessauth.Login{Email: "security@example.test", Password: "correct horse battery"}, "after-password-change"); err == nil {
		t.Fatal("old password accepted")
	}
	active, err := service.Login(ctx, businessauth.Login{Email: "security@example.test", Password: "a different secure passphrase"}, "new-password")
''', '''	if _, _, err := service.Authenticate(ctx, logged.AccessToken); err == nil {
		t.Fatal("ended session accepted")
	}
	active, err := service.Open(ctx, registered.AccountID, registered.OrganisationID, "new-session", nil)
''', 1),
        ("active.Tokens.RefreshToken", "active.RefreshToken", 1),
        ('''		_, _ = service.Login(ctx, businessauth.Login{Email: "security@example.test", Password: "wrong password"}, "rate-client")
''', '''		if _, err := service.CompleteFactor(ctx, "guessed-token", "00000000", false); err == nil {
			t.Fatal("guessed challenge accepted")
		}
''', 1),
    ],
}


def adapt(origin, name, text):
    for old, new, count in HOOKS.get((origin, name), ()):
        found = text.count(old)
        if not found or count is not None and found != count:
            raise ValueError(f"review the passwordless hook of {name}: {old}")
        text = text.replace(old, new)
    for source, file, test in SUPERSEDED:
        if (source, file) == (origin, name) and name not in PORTED[origin]:
            text, dropped = re.subn(rf"^func {test}\(t \*testing\.T\) \{{\n.*?^\}}\n", "", text, flags=re.M | re.S)
            if dropped != 1:
                raise ValueError("superseded test is missing: " + test)
    return text


def expected(origin, name, tests):
    """The archived tests of a file as they run now."""
    return [SUPERSEDED.get((origin, name, test), test) for test in tests]
