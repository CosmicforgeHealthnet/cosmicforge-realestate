package e2e

import (
	"regexp"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// pmSignUp registers a property-manager account of accountType with the
// passwordless emailed code (STAFF needs the emailed invitation token).
func pmSignUp(t *testing.T, p *crossEnv, email, accountType, invitation string) (string, ids.ID) {
	t.Helper()
	base := p.gateway + "/api/v1/property-manager"
	body := map[string]any{"email": email, "phone": testPhone(email), "display_name": "E2E " + email, "account_type": accountType}
	if invitation != "" {
		body["invitation_token"] = invitation
	}
	r := send(t, "POST", base+"/auth/register", "", "", body, "")
	if r.status != 202 {
		t.Fatalf("register %s %d %s", email, r.status, r.body)
	}
	var ch struct {
		ChallengeID ids.ID `json:"challenge_id"`
	}
	r.data(t, &ch)
	v := send(t, "POST", base+"/auth/otp/verify", "", "", map[string]any{"challenge_id": ch.ChallengeID, "code": p.capturedCode(email)}, "")
	if v.status != 200 {
		t.Fatalf("verify %s %d %s", email, v.status, v.body)
	}
	var tok struct {
		AccountID   ids.ID `json:"account_id"`
		AccessToken string `json:"access_token"`
	}
	v.data(t, &tok)
	return tok.AccessToken, tok.AccountID
}

// TestPMJ02FirmKYBStaffCatalogueReplacementRealProcess certifies J02 with
// real processes (gateway, PM, verification, media, notification): a company
// representative creates a firm whose KYB the real verification-service
// verifies; branches, a team and system roles; a staff invitation emailed by
// the real notification-service and accepted by the invitee's own STAFF
// account; the firm's published price catalogue and capacity; and the
// replacement of a member by a successor, after which the removed member has
// no firm access.
func TestPMJ02FirmKYBStaffCatalogueReplacementRealProcess(t *testing.T) {
	firmJourney(t, startCrossPlatform(t), "")
}

func firmJourney(t *testing.T, p *crossEnv, addr string) {
	t.Helper()
	const adminEmail = "ada@firm.cross"
	admin, adminID := pmSignUp(t, p, adminEmail, "COMPANY_REPRESENTATIVE", "")
	pm := func(tok, method, path string, body any) response {
		return p.as(tok, method, "/api/v1/property-manager"+path, body)
	}
	data := func(r response, status int) map[string]any {
		t.Helper()
		mustStatus(t, r, status)
		var out map[string]any
		r.data(t, &out)
		return out
	}
	items := func(r response) []map[string]any {
		t.Helper()
		mustStatus(t, r, 200)
		var out struct {
			Items []map[string]any `json:"items"`
		}
		r.data(t, &out)
		return out.Items
	}

	// Firm and KYB decided by the verification-service.
	firm := data(pm(admin, "POST", "/firms", map[string]any{"legal_name": "Lagos Estates Ltd", "registration_number": "RC7654321", "country_code": "NG"}), 201)
	fid := firm["id"].(string)
	if firm["state"] != "DRAFT" {
		t.Fatalf("firm %v", firm)
	}
	kyb := data(pm(admin, "POST", "/verification-cases", map[string]any{"verification_type": "BUSINESS", "firm_id": fid}), 201)
	cert := p.platformEnv.upload(t, admin, "VERIFICATION_DOCUMENT", "application/pdf", "CAC_CERTIFICATE", pdf("certificate of incorporation"))
	data(pm(admin, "POST", "/verification-cases/"+kyb["id"].(string)+"/evidence", map[string]any{"media_id": cert, "evidence_type": "INCORPORATION_CERTIFICATE"}), 201)
	kyb = data(pm(admin, "GET", "/verification-cases/"+kyb["id"].(string), nil), 200)
	data(pm(admin, "POST", "/verification-cases/"+kyb["id"].(string)+"/submit", map[string]any{"version": kyb["version"]}), 200)
	eventually(t, 60*time.Second, "firm KYB VERIFIED and the firm ACTIVE", func() bool {
		pm(admin, "GET", "/verification-cases/"+kyb["id"].(string), nil)
		return data(pm(admin, "GET", "/firms/"+fid, nil), 200)["state"] == "ACTIVE"
	})
	branch := data(pm(admin, "POST", "/firms/"+fid+"/branches", map[string]any{"name": "Lekki", "region_code": "NG-LA", "city": "Lagos"}), 201)["id"]
	data(pm(admin, "POST", "/firms/"+fid+"/teams", map[string]any{"name": "Field", "branch_id": branch}), 201)
	role := ""
	for _, r := range items(pm(admin, "GET", "/firms/"+fid+"/roles", nil)) {
		if r["key"] == "FIELD_INSPECTOR" || r["role_key"] == "FIELD_INSPECTOR" {
			role = r["id"].(string)
		}
	}
	if role == "" {
		t.Fatal("system role FIELD_INSPECTOR")
	}

	// Staff invitations emailed by the real notification-service.
	p.platformEnv.managerStepUp(t, managedListing{mgrTok: admin, mgrEmail: adminEmail})
	stepUpAfter := time.Now().Add(61 * time.Second)
	tokenRE := regexp.MustCompile(`token=([A-Za-z0-9_\-]+)`)
	join := func(email string) (string, string) {
		t.Helper()
		inv := data(pm(admin, "POST", "/firms/"+fid+"/staff-invitations", map[string]any{"email": email, "role_id": role}), 201)
		token := p.captured(email, tokenRE)
		tok, account := pmSignUp(t, p, email, "STAFF", token)
		data(pm(tok, "POST", "/staff-invitations/"+inv["id"].(string)+"/accept", map[string]any{"token": token}), 200)
		var member string
		for _, m := range items(pm(admin, "GET", "/firms/"+fid+"/members", nil)) {
			if m["account_id"] == account.String() {
				member = m["id"].(string)
			}
		}
		return tok, member
	}
	ivyTok, ivyMember := join("ivy@staff.cross")
	if r := pm(ivyTok, "GET", "/firms/"+fid, nil); r.status != 200 {
		t.Fatalf("a member sees the firm: %d %s", r.status, r.body)
	}

	// The firm's price catalogue and capacity.
	data(pm(admin, "PATCH", "/profile", map[string]any{"firm_id": fid, "display_name": "Lagos Estates", "languages": []string{"en"}}), 200)
	pkg := data(pm(admin, "POST", "/packages", map[string]any{"firm_id": fid, "key": "LONG_LET", "name": "Long-let management", "service_code": "LONG_LET_MANAGEMENT", "property_category": "RESIDENTIAL"}), 201)["id"].(string)
	data(pm(admin, "POST", "/packages/"+pkg+"/publish", map[string]any{}), 200)
	data(pm(admin, "POST", "/capacity-rules", map[string]any{"firm_id": fid, "service_code": "LONG_LET_MANAGEMENT", "property_category": "RESIDENTIAL", "region_code": "NG-LA", "max_units": 200}), 201)
	book := data(pm(admin, "POST", "/price-books", map[string]any{"package_id": pkg, "region_code": "NG-LA", "rule": map[string]any{"model": "FIXED_PER_UNIT", "currency": "NGN", "interval": "MONTHLY", "unit_amount_minor": 4500000}}), 201)["id"].(string)
	data(pm(admin, "POST", "/price-books/"+book+"/publish", map[string]any{}), 200)
	data(pm(admin, "POST", "/service-areas", map[string]any{"firm_id": fid, "region_code": "NG-LA"}), 201)
	prof := data(pm(admin, "GET", "/profile?firm_id="+fid, nil), 200)
	if pub := data(pm(admin, "POST", "/profile/publish", map[string]any{"firm_id": fid, "consent": true, "version": prof["version"]}), 200); pub["state"] != "PUBLISHED" {
		t.Fatalf("firm profile %v", pub)
	}

	if addr != "" {
		env := p.platformEnv
		m := env.managerListing(t, func() (string, ids.ID) { return admin, adminID })
		m = env.appointPublishedManager(t, m, prof["id"].(string), book, false)
		// The invitation and the new browser session share the account step-up cooldown.
		time.Sleep(time.Until(stepUpAfter))
		checkStaffVisit(t, p, addr, m, adminEmail, "ivy@staff.cross", ivyTok, fid)
	}

	// Replacement: a successor joins, the inspector is removed and loses access.
	_, successor := join("sam@staff.cross")
	if ivyMember == "" || successor == "" {
		t.Fatal("members not listed")
	}
	data(pm(admin, "POST", "/firms/"+fid+"/members/"+ivyMember+"/revoke", map[string]any{"reason": "Left the company", "successor_member_id": successor}), 200)
	if r := pm(ivyTok, "GET", "/firms/"+fid, nil); r.status != 404 && r.status != 403 {
		t.Fatalf("a removed member keeps firm access: %d", r.status)
	}
}
