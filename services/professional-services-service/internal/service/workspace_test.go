package service

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// PS-J04 and PS-J05: one login, a personal and several firm contexts, staff
// by invitation, and a verified succession.
func TestPS02WorkspacesFirmsAndSuccession(t *testing.T) {
	w := newWorld(t)
	ada, ben, cy := w.signUp("ada"), w.signUp("ben"), w.signUp("cy")
	_, ws := ada.firm("Ada Partners")
	branch := ada.ok("POST", "/firm/units", map[string]any{"kind": "BRANCH", "name": "Abuja", "region": "NG-FC"})["id"]
	dept := ada.ok("POST", "/firm/units", map[string]any{"kind": "DEPARTMENT", "name": "Conveyancing", "parent_id": branch})["id"].(string)
	ada.refused(422, "UNIT_CYCLE", "PUT", "/firm/units/"+branch.(string), map[string]any{"version": 1, "kind": "BRANCH", "name": "Abuja", "parent_id": dept})
	ada.ok("POST", "/firm/people", map[string]any{"full_name": "Ada Obi", "capacity": "BENEFICIAL_OWNER", "ownership_bps": 7000})
	ada.refused(422, "INVALID_OWNERSHIP", "POST", "/firm/people", map[string]any{"full_name": "Ben Ade", "capacity": "BENEFICIAL_OWNER", "ownership_bps": 4000})

	// Joining needs an invitation to one's own confirmed address.
	inv := ada.ok("POST", "/firm/invitations", map[string]any{"email": ben.email, "roles": []string{"PRACTITIONER"}, "unit_id": dept})["id"].(string)
	cy.refused(404, "INVITATION_NOT_FOUND", "POST", "/invitations/"+inv+"/accept", nil)
	ada.refused(403, "PROPRIETOR_BY_SUCCESSION", "POST", "/firm/invitations", map[string]any{"email": cy.email, "roles": []string{"PROPRIETOR"}})
	ben.refused(404, "WORKSPACE_NOT_FOUND", "POST", "/workspaces/"+ws+"/select", nil)
	member := ben.ok("POST", "/invitations/"+inv+"/accept", nil)["id"].(string)
	ben.refused(409, "INVITATION_CLOSED", "POST", "/invitations/"+inv+"/accept", nil)
	session := ben.session
	ben.use(ws)
	if ben.session != session {
		t.Fatal("switching needed another session")
	}
	// Joining makes nobody an administrator.
	ben.refused(403, "PERMISSION_DENIED", "POST", "/firm/invitations", map[string]any{"email": cy.email, "roles": []string{"TRAINEE"}})
	ben.refused(403, "PERMISSION_DENIED", "PUT", "/firm/policy", map[string]any{"version": 1, "denied_permissions": []string{}})

	// Ben also runs a firm of his own and moves between three contexts.
	ben.firm("Ben Surveys")
	if n := len(ben.ok("GET", "/workspaces", nil)["items"].([]any)); n != 3 {
		t.Fatalf("workspaces %d", n)
	}
	ben.use(ws)
	if k := ben.ok("GET", "/me", nil)["workspace_kind"]; k != "FIRM" {
		t.Fatalf("kind %v", k)
	}
	if ben.ok("GET", "/me", nil)["step_up_until"] != nil {
		t.Fatal("a step-up followed the user into another workspace")
	}

	// A firm policy narrows every role, the proprietor included.
	ada.stepUp()
	v := ada.ok("GET", "/firm", nil)["version"]
	ada.ok("PUT", "/firm/policy", map[string]any{"version": v, "denied_permissions": []string{"firm.members.invite"}})
	ada.refused(403, "PERMISSION_DENIED", "POST", "/firm/invitations", map[string]any{"email": cy.email, "roles": []string{"TRAINEE"}})
	ada.ok("PUT", "/firm/policy", map[string]any{"version": ada.ok("GET", "/firm", nil)["version"], "denied_permissions": []string{}})

	// A suspended or removed member is denied on the next request.
	ada.ok("POST", "/firm/members/"+member+"/suspend", map[string]any{"reason": "Investigation"})
	ben.refused(403, "WORKSPACE_ACCESS_REVOKED", "GET", "/firm", nil)
	ada.ok("POST", "/firm/members/"+member+"/reactivate", map[string]any{"reason": "Cleared again"})
	ben.ok("GET", "/firm", nil)

	// Succession: the old representative stays until Verification approves.
	ada.stepUp()
	ada.ok("POST", "/firm/succession", map[string]any{"successor_membership_id": member, "registration_media_id": ids.New(), "signatory_media_id": ids.New()})
	if f := ada.ok("GET", "/firm", nil); f["representative_id"] != ada.id.String() || f["state"] != "VERIFIED" {
		t.Fatalf("firm changed before the decision: %v", f)
	}
	w.decide("REJECTED", 0)
	if f := ada.ok("POST", "/firm/verification/refresh", nil); f["representative_id"] != ada.id.String() || f["state"] != "VERIFIED" {
		t.Fatalf("a rejected succession changed the firm: %v", f)
	}
	ada.ok("POST", "/firm/succession", map[string]any{"successor_membership_id": member, "registration_media_id": ids.New(), "signatory_media_id": ids.New()})
	w.decide("VERIFIED", 300*24*time.Hour)
	w.sweep()
	if f := ben.ok("GET", "/firm", nil); f["representative_id"] != ben.id.String() {
		t.Fatalf("succession not applied: %v", f)
	}
	ada.refused(403, "PERMISSION_DENIED", "PUT", "/firm/policy", map[string]any{"version": 1, "denied_permissions": []string{}})
	adaMember := w.scan(`SELECT id::text FROM workspace_memberships WHERE workspace_id=$1 AND account_id=$2`, ws, ada.id)
	ben.ok("POST", "/firm/members/"+adaMember+"/remove", map[string]any{"reason": "Retired from practice"})
	ada.refused(403, "WORKSPACE_ACCESS_REVOKED", "GET", "/firm", nil)
	ada.use(ada.workspace("")) // the person keeps their own account
	ada.ok("GET", "/credentials", nil)

	// A firm restriction reaches the firm, not the person.
	firm := ben.ok("GET", "/firm", nil)["id"]
	want(t, w.Service(platform.AdminService, ids.Nil, "POST", "/professionals/restrictions", "restrict-firm", map[string]any{"scope": "FIRM", "target_id": firm, "effect": "FULL", "reason_code": "REGISTRATION_REVOKED", "reason": "Registry notice", "decision_reference": "admin-case-9", "decision_version": 1}), 201, "")
	if s := ben.ok("GET", "/firm", nil)["state"]; s != "SUSPENDED" {
		t.Fatalf("firm %v", s)
	}
	want(t, w.Service(platform.AdminService, ids.Nil, "POST", "/professionals/restrictions/lift", "lift-firm-01", map[string]any{"decision_reference": "admin-case-9", "target_id": firm, "lifted_reference": "admin-case-10"}), 200, "")
	if s := ben.ok("GET", "/firm", nil)["state"]; s != "VERIFIED" {
		t.Fatalf("firm %v", s)
	}
}

// PS-J03 and PS-J06: credentials are decided elsewhere, per service and
// jurisdiction.
func TestPS01ProfessionEligibilityAndScope(t *testing.T) {
	w := newWorld(t)
	p := w.signUp("multi")
	eligible := func(service, region string) map[string]any {
		return p.ok("GET", "/eligibility?service="+service+"&jurisdiction="+region, nil)
	}
	if eligible("LAND_SURVEY", "NG-LA")["eligible"] != false {
		t.Fatal("eligible without a credential")
	}
	survey := p.qualify("SURVEYOR", "NG-LA")
	value := p.qualify("VALUER", "NG")
	for _, c := range []struct {
		service, region string
		want            bool
	}{{"LAND_SURVEY", "NG-LA", true}, {"VALUATION", "NG-LA", true}, {"VALUATION", "NG-FC", true}, {"LAND_SURVEY", "NG-FC", false}, {"LAND_SURVEY", "GH", false}, {"BUILDING_INSPECTION", "NG-LA", false}, {"CONSULTATION", "NG-LA", true}} {
		if got := eligible(c.service, c.region); got["eligible"] != c.want {
			t.Errorf("%s in %s: %v", c.service, c.region, got)
		}
	}
	// Both generations of clients see the first credential.
	if s := p.ok("GET", "/profile", nil); s["state"] != "VERIFIED" || s["profession"] != "SURVEYOR" {
		t.Fatalf("profile %v", s)
	}
	p.refused(409, "DUPLICATE", "POST", "/credentials", map[string]any{"profession": "VALUER", "licence_number": "ZZZ-1", "issuing_body": "Council", "jurisdiction": "NG", "practice_address": "1 Broad Street"})

	// A pending renewal and its rejection keep the current licence.
	p.submitCredential(value)
	w.decide("REJECTED", 0)
	if v := p.ok("POST", "/credentials/"+value+"/refresh", nil); v["state"] != "VERIFIED" {
		t.Fatalf("rejected renewal removed the licence: %v", v)
	}
	// Expiry is selective and local time decides even without a readback.
	if _, err := w.RT.Pool.Exec(t.Context(), `UPDATE credentials SET expires_at=now()-interval '1 minute',version=version+1 WHERE id=$1`, survey); err != nil {
		t.Fatal(err)
	}
	if eligible("LAND_SURVEY", "NG-LA")["eligible"] != false || eligible("VALUATION", "NG-LA")["eligible"] != true {
		t.Fatal("expiry was not selective")
	}
	// Suspending one credential leaves the other.
	want(t, w.Service(platform.AdminService, ids.Nil, "POST", "/professionals/restrictions", "restrict-cred", map[string]any{"scope": "CREDENTIAL", "target_id": value, "effect": "FULL", "reason_code": "REGULATOR_NOTICE", "reason": "Regulator notice", "decision_reference": "admin-case-3", "decision_version": 1}), 201, "")
	if eligible("VALUATION", "NG")["eligible"] != false {
		t.Fatal("a suspended credential still authorises work")
	}
	want(t, w.Service(platform.PropertyManagerService, ids.Nil, "GET", "/professionals/"+p.id.String()+"/eligibility?service=VALUATION&jurisdiction=NG", "", nil), 200, "")
}

// PS-J05 and PS-J06: evidence decides, for a person and for a company.
func TestPS02CredentialAndFirmVerification(t *testing.T) {
	w := newWorld(t)
	p, q := w.signUp("lawyer"), w.signUp("copy")
	id := p.draftCredential("LAWYER", "NG")
	evidence := func(media any) map[string]any {
		return map[string]any{"version": p.ok("GET", "/credentials/"+id, nil)["version"], "evidence": []any{map[string]any{"media_id": media, "kind": "PROFESSIONAL_LICENSE"}}}
	}
	p.refused(403, "STEP_UP_REQUIRED", "POST", "/credentials/"+id+"/submit", evidence(ids.New()))
	p.stepUp()
	q.stepUp()
	q.refused(404, "CREDENTIAL_NOT_FOUND", "POST", "/credentials/"+id+"/submit", evidence(ids.New()))
	// Another person's file and an unscanned file are not evidence.
	reply := w.Media.Reply
	w.Media.Reply = foreignMedia
	p.refused(422, "EVIDENCE_NOT_FOUND", "POST", "/credentials/"+id+"/submit", evidence(ids.New()))
	w.Media.Reply = scanningMedia
	p.refused(409, "EVIDENCE_NOT_READY", "POST", "/credentials/"+id+"/submit", evidence(ids.New()))
	w.Media.Reply = reply
	p.ok("POST", "/credentials/"+id+"/submit", evidence(ids.New()))
	if v := p.ok("POST", "/credentials/"+id+"/refresh", nil); v["state"] != "UNDER_REVIEW" {
		t.Fatalf("undecided case gave %v", v["state"])
	}
	// A decision for another subject is not a decision for this credential.
	w.mu.Lock()
	for _, c := range w.cases {
		c.body["caller_reference"] = "professional:" + q.id.String()
	}
	w.mu.Unlock()
	w.decide("VERIFIED", time.Hour)
	p.refused(403, "VERIFICATION_MISMATCH", "POST", "/credentials/"+id+"/refresh", nil)
	w.mu.Lock()
	for _, c := range w.cases {
		c.body["caller_reference"] = "professional:" + p.id.String()
	}
	w.mu.Unlock()
	if v := p.ok("POST", "/credentials/"+id+"/refresh", nil); v["state"] != "VERIFIED" {
		t.Fatalf("credential %v", v)
	}
	// Indemnity cover is its own fact with its own decision.
	proof := p.ok("POST", "/credentials/"+id+"/proofs", map[string]any{"kind": "PROFESSIONAL_INDEMNITY", "issuer": "Insurer Plc", "reference": "PI-1", "media_id": ids.New()})["id"].(string)
	w.decide("REJECTED", 0)
	if v := p.ok("POST", "/credentials/"+id+"/proofs/"+proof+"/refresh", nil); v["state"] != "REJECTED" {
		t.Fatalf("proof %v", v)
	}
	if v := p.ok("GET", "/eligibility?service=LEGAL_REVIEW&jurisdiction=NG", nil); v["insured"] != false || v["eligible"] != true {
		t.Fatalf("eligibility %v", v)
	}
	want(t, w.Service(platform.AdminService, ids.Nil, "POST", "/professionals/catalogue/services", "catalogue-01", map[string]any{"code": "LEGAL_REVIEW", "name": "Legal review", "professions": []string{"LAWYER"}, "regulated": true, "requires_insurance": true, "active": true, "changed_by": "policy.officer", "reason": "Indemnity is now required"}), 201, "")
	p.refusedEligibility("LEGAL_REVIEW", "NG")

	// The same licence verified for a second account is quarantined.
	number := p.ok("GET", "/credentials/"+id, nil)["licence_number"]
	dup := q.ok("POST", "/credentials", map[string]any{"profession": "LAWYER", "licence_number": number, "issuing_body": "Another body", "jurisdiction": "NG", "practice_address": "1 Broad Street"})["id"].(string)
	q.submitCredential(dup)
	w.decide("VERIFIED", time.Hour)
	if v := q.ok("POST", "/credentials/"+dup+"/refresh", nil); v["quarantined"] != true {
		t.Fatalf("duplicate licence accepted: %v", v)
	}
	q.refusedEligibility("CONVEYANCING", "NG")
	conflicts := w.Service(platform.AdminService, ids.Nil, "GET", "/professionals/credential-conflicts", "", nil).Items()
	want(t, w.Service(platform.AdminService, ids.Nil, "POST", "/professionals/credential-conflicts/"+conflicts[0].(map[string]any)["id"].(string)+"/resolve", "resolve-01", map[string]any{"decision": "UPHELD", "decision_reference": "admin-case-22"}), 200, "")
	if v := q.ok("GET", "/credentials/"+dup, nil); v["state"] != "REVOKED" {
		t.Fatalf("upheld conflict left %v", v["state"])
	}
	// A firm submits distinct documents, and an unverified one cannot act.
	_, _ = p.firm("Lex Partners")
	p.refused(422, "DISTINCT_EVIDENCE_REQUIRED", "POST", "/firm/verification", map[string]any{"registration_media_id": number2(1), "signatory_media_id": number2(1)})
}
