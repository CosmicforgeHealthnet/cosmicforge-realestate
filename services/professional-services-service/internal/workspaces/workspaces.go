// Package workspaces lets one professional account act personally and in any
// number of firms. Firm verification, signatory authority and the staff's
// professional credentials stay three separate facts.
package workspaces

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/accounts"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

const invitationTTL = 14 * 24 * time.Hour

var (
	// FirmChanged announces a firm's verification or representation.
	FirmChanged = core.Event("professional.firm.changed.v1", "firm", map[string]any{"firm_id": core.UUID, "workspace_id": core.UUID, "state": core.Str, "representative_id": core.UUID})
	// MembershipChanged announces who may act for a firm.
	MembershipChanged = core.Event("professional.membership.changed.v1", "membership", map[string]any{"membership_id": core.UUID, "workspace_id": core.UUID, "account_id": core.UUID, "state": core.Str, "roles": map[string]any{"type": "array", "items": core.Str}})
)

func init() {
	core.Machine("firms", "UNVERIFIED>UNDER_REVIEW,REJECTED>UNDER_REVIEW,EXPIRED>UNDER_REVIEW,VERIFIED>UNDER_REVIEW,UNDER_REVIEW>VERIFIED,UNDER_REVIEW>REJECTED,VERIFIED>EXPIRED,VERIFIED>SUSPENDED,SUSPENDED>VERIFIED,UNVERIFIED>CLOSED,REJECTED>CLOSED,EXPIRED>CLOSED,VERIFIED>CLOSED")
	core.Machine("workspace_memberships", "ACTIVE>SUSPENDED,SUSPENDED>ACTIVE,ACTIVE>REVOKED,SUSPENDED>REVOKED,ACTIVE>LEFT,SUSPENDED>LEFT,REVOKED>ACTIVE,LEFT>ACTIVE")
	core.Machine("firm_invitations", "INVITED>ACCEPTED,INVITED>DECLINED,INVITED>REVOKED,INVITED>EXPIRED")
}

// Module governs workspaces and firms.
type Module struct {
	// Blockers are asked before a firm closes.
	Blockers []accounts.Closer
	// Removed runs when a member stops being active, before commit.
	Removed []func(c *core.C, workspace, account ids.ID) error
}

// Firm is the legal entity behind a firm workspace.
type Firm struct {
	ID                  ids.ID     `json:"id"`
	Version             int64      `json:"version"`
	State               string     `json:"state"`
	Kind                string     `json:"kind"`
	LegalName           string     `json:"legal_name"`
	TradingName         string     `json:"trading_name"`
	RegistrationNumber  string     `json:"registration_number"`
	RegistrationCountry string     `json:"registration_country"`
	RegisteredAddress   string     `json:"registered_address"`
	ServiceRegions      []string   `json:"service_regions"`
	WorkforceSize       *int       `json:"workforce_size"`
	RepresentativeID    ids.ID     `json:"representative_id"`
	RepresentativeAt    *time.Time `json:"representative_verified_at"`
	VerifiedAt          *time.Time `json:"verified_at"`
	ExpiresAt           *time.Time `json:"expires_at"`
	DeniedPermissions   []string   `json:"denied_permissions"`
	PolicyVersion       int64      `json:"policy_version"`
	ContractorCompanyID *ids.ID    `json:"contractor_company_id"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

// FirmInput registers a firm.
type FirmInput struct {
	Kind                string   `json:"kind" schema:"required,enum=SOLO|PARTNERSHIP|CONSULTANCY|MULTIDISCIPLINARY|PRINCIPAL_CONTRACTOR"`
	LegalName           string   `json:"legal_name" schema:"required,min=3,max=150"`
	TradingName         string   `json:"trading_name" schema:"max=150"`
	RegistrationNumber  string   `json:"registration_number" schema:"required,min=3,max=60"`
	RegistrationCountry string   `json:"registration_country" schema:"required,format=country"`
	RegisteredAddress   string   `json:"registered_address" schema:"required,min=5,max=300"`
	ServiceRegions      []string `json:"service_regions" schema:"format=region,items=60"`
	WorkforceSize       *int     `json:"workforce_size" schema:"min=1,max=100000"`
}

// FirmDetails changes what does not need new evidence.
type FirmDetails struct {
	Version        int64    `json:"version" schema:"required,min=1"`
	TradingName    string   `json:"trading_name" schema:"max=150"`
	ServiceRegions []string `json:"service_regions" schema:"format=region,items=60"`
	WorkforceSize  *int     `json:"workforce_size" schema:"min=1,max=100000"`
}

// Policy removes permissions from every role of the firm.
type Policy struct {
	Version           int64    `json:"version" schema:"required,min=1"`
	DeniedPermissions []string `json:"denied_permissions" schema:"max=60,items=100"`
}

// Routes declares the workspace API.
func (m *Module) Routes() []core.Route {
	return core.Tagged("Workspaces and firms",
		core.Get("/workspaces", "", "List the workspaces this account may act in", func(c *core.C) (accounts.Items[accounts.Workspace], error) {
			w, err := accounts.Workspaces(c, c.P.Account)
			return accounts.Items[accounts.Workspace]{Items: w}, err
		}),
		core.Post("/workspaces/{id}/select", "", "Switch this session to another workspace without signing in again", m.selectWorkspace),
		core.Post("/firms", "", "Register a firm and its workspace", m.register, core.Status(201)),
		core.Get("/firm", "workspace.view", "The firm of the current workspace", func(c *core.C) (Firm, error) { return firm(c, false) }),
		core.Put("/firm", "firm.manage", "Change trading name, regions and workforce", m.update),
		core.Put("/firm/policy", "firm.manage", "Remove permissions from every role of the firm", m.policy, core.StepUp()),
		core.PostX("/firm/verification", "firm.verify", "Submit registration and signatory evidence for verification", m.prepareRegistration, m.submit, core.StepUp(), core.Status(202)),
		core.PostX("/firm/verification/refresh", "firm.verify", "Read the verification decision back", m.readDossier, func(c *core.C, _ core.None, o outcome) (Firm, error) { return m.settle(c, o) }),
		core.PostX("/firm/succession", "firm.succession", "Ask verification to approve a new representative", m.prepareSuccession, m.succession, core.StepUp(), core.Status(202)),
		core.Get("/firm/people", "firm.manage", "List partners, directors, beneficial owners and signatories", func(c *core.C) (accounts.Items[Person], error) {
			v, err := core.All[Person](c, `firm_people WHERE firm_id=$1 AND ended_at IS NULL ORDER BY created_at LIMIT 500`, c.P.Firm)
			return accounts.Items[Person]{Items: v}, err
		}),
		core.Post("/firm/people", "firm.manage", "Declare a partner, director, beneficial owner or signatory", m.addPerson, core.Status(201)),
		core.Delete("/firm/people/{id}", "firm.manage", "End a declaration; history is kept", m.endPerson),
		core.Get("/firm/units", "workspace.view", "List branches and departments", func(c *core.C) (accounts.Items[Unit], error) {
			v, err := core.All[Unit](c, `firm_units WHERE firm_id=$1 ORDER BY kind,name LIMIT 500`, c.P.Firm)
			return accounts.Items[Unit]{Items: v}, err
		}),
		core.Post("/firm/units", "firm.manage", "Add a branch or department", m.addUnit, core.Status(201)),
		core.Put("/firm/units/{id}", "firm.manage", "Rename, move or deactivate a branch or department", m.updateUnit),
		core.Get("/firm/members", "workspace.view", "List members", func(c *core.C) (core.Page[Member], error) {
			return core.List[Member](c, memberView, "workspace_id=$1", c.P.Workspace)
		}, core.Paging()),
		core.Put("/firm/members/{id}", "firm.members.manage", "Change a member's roles, unit, capacity or approval limit", m.updateMember, core.StepUp()),
		core.Post("/firm/members/{id}/suspend", "firm.members.manage", "Suspend a member at once", m.moveMember("SUSPENDED")),
		core.Post("/firm/members/{id}/reactivate", "firm.members.manage", "Reactivate a suspended member", m.moveMember("ACTIVE")),
		core.Post("/firm/members/{id}/remove", "firm.members.manage", "End a membership; the person keeps their own account and history", m.moveMember("REVOKED")),
		core.Post("/firm/leave", "workspace.view", "Leave the current firm", m.leave),
		core.Get("/firm/invitations", "firm.members.invite", "List invitations", func(c *core.C) (core.Page[Invitation], error) {
			return core.List[Invitation](c, invitationView, "workspace_id=$1", c.P.Workspace)
		}, core.Paging()),
		core.Post("/firm/invitations", "firm.members.invite", "Invite a person by their confirmed email address", m.invite, core.Status(201)),
		core.Delete("/firm/invitations/{id}", "firm.members.invite", "Withdraw an invitation", m.withdraw),
		core.Get("/invitations", "", "Invitations addressed to me", func(c *core.C) (accounts.Items[Invitation], error) {
			v, err := core.All[Invitation](c, invitationView+` WHERE email=$1 AND state='INVITED' AND expires_at>now() ORDER BY id DESC LIMIT 100`, c.P.Email)
			return accounts.Items[Invitation]{Items: v}, err
		}),
		core.Post("/invitations/{id}/accept", "", "Accept the offered roles and join the firm", m.accept),
		core.Post("/invitations/{id}/decline", "", "Decline an invitation", m.decline),
		core.Post("/firm/close", "account.close", "Close the firm; records that must be kept stay", m.close, core.StepUp()),
	)
}

func (m *Module) selectWorkspace(c *core.C, _ core.None) (accounts.Workspace, error) {
	if c.P.Session.IsZero() {
		return accounts.Workspace{}, core.Denied("SESSION_REQUIRED", "Sign in to choose a workspace.")
	}
	all, err := accounts.Workspaces(c, c.P.Account)
	if err != nil {
		return accounts.Workspace{}, err
	}
	for _, w := range all {
		if w.ID == c.ID("id") {
			// A step-up belongs to the context it was made in.
			_, err = c.Exec(`UPDATE auth_sessions SET workspace_id=$2,step_up_at=CASE WHEN workspace_id=$2 THEN step_up_at END WHERE id=$1`, c.P.Session, w.ID)
			c.Audit("workspace.selected", "workspace", w.ID, nil)
			return w, err
		}
	}
	return accounts.Workspace{}, core.Missing("workspace")
}

func firm(c *core.C, lock bool) (Firm, error) {
	if c.P.Firm == nil {
		return Firm{}, core.Refuse("NOT_A_FIRM", "Choose a firm workspace first.")
	}
	q := "firms WHERE id=$1"
	if lock {
		q += " FOR UPDATE"
	}
	return core.One[Firm](c, "firm", q, *c.P.Firm)
}

func (m *Module) register(c *core.C, in FirmInput) (Firm, error) {
	n := 0
	if _, err := c.Scan([]any{&n}, `SELECT count(*) FROM firms WHERE representative_id=$1 AND state<>'CLOSED'`, c.P.Account); err != nil {
		return Firm{}, err
	}
	if n >= 20 {
		return Firm{}, core.Refuse("TOO_MANY_FIRMS", "You already represent the maximum number of firms.")
	}
	f, err := core.Insert(c, "firms", Firm{ID: ids.New(), State: "UNVERIFIED", Kind: in.Kind, LegalName: strings.TrimSpace(in.LegalName), TradingName: in.TradingName, RegistrationNumber: strings.ToUpper(strings.TrimSpace(in.RegistrationNumber)),
		RegistrationCountry: in.RegistrationCountry, RegisteredAddress: in.RegisteredAddress, ServiceRegions: in.ServiceRegions, WorkforceSize: in.WorkforceSize, RepresentativeID: c.P.Account, PolicyVersion: 1})
	if err != nil {
		return f, err
	}
	w := ids.New()
	if _, err = c.Exec(`INSERT INTO workspaces(id,kind,firm_id,name) VALUES($1,'FIRM',$2,$3)`, w, f.ID, f.LegalName); err != nil {
		return f, err
	}
	if _, err = c.Exec(`INSERT INTO workspace_memberships(id,workspace_id,account_id,state,roles) VALUES($1,$2,$3,'ACTIVE',$4)`, ids.New(), w, c.P.Account, []string{core.RoleProprietor}); err != nil {
		return f, err
	}
	c.Audit("firm.registered", "firm", f.ID, map[string]any{"kind": f.Kind, "registration_country": f.RegistrationCountry})
	return f, changed(c, f, w)
}

func changed(c *core.C, f Firm, workspace ids.ID) error {
	return c.Emit(FirmChanged, "firm", f.ID, map[string]any{"firm_id": f.ID, "workspace_id": workspace, "state": f.State, "representative_id": f.RepresentativeID})
}

func (m *Module) update(c *core.C, in FirmDetails) (Firm, error) {
	f, err := firm(c, true)
	if err != nil {
		return f, err
	}
	f, err = core.Update[Firm](c, "firms", f.ID, in.Version, core.Set{"trading_name": in.TradingName, "service_regions": append([]string{}, in.ServiceRegions...), "workforce_size": in.WorkforceSize})
	c.Audit("firm.updated", "firm", f.ID, nil)
	return f, err
}

func (m *Module) policy(c *core.C, in Policy) (Firm, error) {
	for _, p := range in.DeniedPermissions {
		if _, ok := core.Permissions[p]; !ok {
			return Firm{}, core.Bad("UNKNOWN_PERMISSION", "%q is not a permission.", p)
		}
		if slices.Contains([]string{"workspace.view", "firm.manage", "firm.members.manage"}, p) {
			return Firm{}, core.Bad("PERMISSION_REQUIRED", "%s cannot be removed; the firm could no longer be managed.", p)
		}
	}
	f, err := firm(c, true)
	if err != nil {
		return f, err
	}
	f, err = core.Update[Firm](c, "firms", f.ID, in.Version, core.Set{"denied_permissions": append([]string{}, in.DeniedPermissions...), "policy_version": f.PolicyVersion + 1})
	c.Audit("firm.policy_changed", "firm", f.ID, map[string]any{"denied_permissions": in.DeniedPermissions})
	return f, err
}

// Dossier is the evidence for a firm or a new representative. Legal
// identity changes only through a dossier, never by editing a verified firm.
type Dossier struct {
	RegistrationMediaID ids.ID `json:"registration_media_id" schema:"required"`
	SignatoryMediaID    ids.ID `json:"signatory_media_id" schema:"required"`
	LegalName           string `json:"legal_name" schema:"min=3,max=150"`
	RegistrationNumber  string `json:"registration_number" schema:"min=3,max=60"`
	RegistrationCountry string `json:"registration_country" schema:"format=country"`
	RegisteredAddress   string `json:"registered_address" schema:"min=5,max=300"`
}

// Succession names the member who will represent the firm.
type Succession struct {
	Dossier
	SuccessorMembershipID ids.ID `json:"successor_membership_id" schema:"required"`
}

// prepared is an opened case waiting for its local record.
type prepared struct {
	version                 int64
	purpose, digest         string
	reference               string
	representative, caseRef ids.ID
	details                 map[string]string
}

func (m *Module) prepareRegistration(c *core.C, in Dossier) (prepared, error) {
	f, err := firm(c, false)
	if err != nil {
		return prepared{}, err
	}
	if f.RepresentativeID != c.P.Account {
		return prepared{}, core.Denied("NOT_REPRESENTATIVE", "Only the firm's representative submits its evidence.")
	}
	return m.prepare(c, f, in, "REGISTRATION", c.P.Account)
}

func (m *Module) prepareSuccession(c *core.C, in Succession) (prepared, error) {
	f, err := firm(c, false)
	if err != nil {
		return prepared{}, err
	}
	if f.State != "VERIFIED" {
		return prepared{}, core.Refuse("FIRM_NOT_VERIFIED", "Only a verified firm can change its representative.")
	}
	v, err := member(c, in.SuccessorMembershipID)
	if err != nil {
		return prepared{}, err
	}
	if v.State != "ACTIVE" || v.AccountID == f.RepresentativeID {
		return prepared{}, core.Refuse("INVALID_SUCCESSOR", "The successor must be another active member.")
	}
	return m.prepare(c, f, in.Dossier, "SUCCESSION", v.AccountID)
}

func (m *Module) submit(c *core.C, in Dossier, p prepared) (Firm, error) { return m.open(c, in, p) }

func (m *Module) succession(c *core.C, in Succession, p prepared) (Firm, error) {
	return m.open(c, in.Dossier, p)
}

func or(v, def string) string {
	if v = strings.TrimSpace(v); v == "" {
		return def
	}
	return v
}

func (m *Module) prepare(c *core.C, f Firm, in Dossier, purpose string, representative ids.ID) (prepared, error) {
	p := prepared{version: f.Version, purpose: purpose, representative: representative}
	if in.RegistrationMediaID == in.SignatoryMediaID {
		return p, core.Bad("DISTINCT_EVIDENCE_REQUIRED", "Registration and signatory authority need two different documents.")
	}
	if busy, err := c.Exists(`firm_dossiers WHERE firm_id=$1 AND outcome='UNDER_REVIEW'`, f.ID); err != nil || busy || f.State == "UNDER_REVIEW" || f.State == "SUSPENDED" || f.State == "CLOSED" {
		return p, errors.Join(err, core.Refuse("VERIFICATION_IN_PROGRESS", "The firm cannot be submitted while it is "+f.State+" or a decision is open."))
	}
	p.details = map[string]string{"legal_name": or(in.LegalName, f.LegalName), "registration_number": strings.ToUpper(or(in.RegistrationNumber, f.RegistrationNumber)), "registration_country": or(in.RegistrationCountry, f.RegistrationCountry), "registered_address": or(in.RegisteredAddress, f.RegisteredAddress)}
	p.digest = security.SHA256Hex([]byte(strings.Join([]string{f.ID.String(), fmt.Sprint(f.Version), purpose, representative.String(), p.details["legal_name"], p.details["registration_number"], p.details["registration_country"], p.details["registered_address"], in.RegistrationMediaID.String(), in.SignatoryMediaID.String()}, "\x00")))
	p.reference = "professional-firm:" + p.digest
	var err error
	p.caseRef, err = c.OpenCase(core.CaseRequest{Key: "ps-firm:" + p.digest, Type: "BUSINESS", SubjectType: "BUSINESS", Subject: f.ID, Reference: p.reference,
		Metadata: map[string]string{"registered_name": p.details["legal_name"], "registration_number": p.details["registration_number"], "registration_country": p.details["registration_country"], "representative_account_id": representative.String(), "purpose": purpose},
		Evidence: []core.CaseEvidence{{MediaID: in.RegistrationMediaID, Kind: "BUSINESS_REGISTRATION_DOCUMENT"}, {MediaID: in.SignatoryMediaID, Kind: "SIGNATORY_AUTHORITY"}}})
	return p, err
}

func (m *Module) open(c *core.C, in Dossier, p prepared) (Firm, error) {
	f, err := firm(c, true)
	if err != nil {
		return f, err
	}
	if err = core.Expect(f.Version, p.version); err != nil {
		return f, err
	}
	if _, err = c.Exec(`INSERT INTO firm_dossiers(id,firm_id,purpose,representative_id,registration_media_id,signatory_media_id,digest,details,verification_id,verification_reference,submitted_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		ids.New(), f.ID, p.purpose, p.representative, in.RegistrationMediaID, in.SignatoryMediaID, p.digest, p.details, p.caseRef, p.reference, c.P.Account); err != nil {
		return f, err
	}
	c.Audit("firm.evidence_submitted", "firm", f.ID, map[string]any{"purpose": p.purpose, "digest": p.digest, "representative_id": p.representative})
	// A verified firm keeps acting on its current facts until the new ones
	// are decided; an unverified one waits.
	if f.State != "VERIFIED" {
		if f, err = core.Update[Firm](c, "firms", f.ID, f.Version, core.Set{"state": "UNDER_REVIEW"}); err != nil {
			return f, err
		}
	}
	return f, changed(c, f, c.P.Workspace)
}

type outcome struct {
	core.Outcome
	dossier, firm, representative, verification ids.ID
	purpose, reference                          string
	details                                     map[string]string
}

func (m *Module) readDossier(c *core.C, _ core.None) (outcome, error) {
	if c.P.Firm == nil {
		return outcome{}, core.Refuse("NOT_A_FIRM", "Choose a firm workspace first.")
	}
	return m.pending(c, *c.P.Firm)
}

func (m *Module) pending(c *core.C, id ids.ID) (o outcome, err error) {
	o.firm = id
	found, err := c.Scan([]any{&o.dossier, &o.purpose, &o.representative, &o.verification, &o.reference, &o.details}, `SELECT id,purpose,representative_id,verification_id,verification_reference,details FROM firm_dossiers WHERE firm_id=$1 AND outcome='UNDER_REVIEW'`, id)
	if err != nil {
		return o, err
	}
	if !found { // the current fact: detects expiry, and settles migrated cases
		var v *ids.ID
		var ref *string
		if _, err = c.Scan([]any{&v, &ref, &o.representative}, `SELECT verification_id,verification_reference,representative_id FROM firms WHERE id=$1`, id); err != nil {
			return o, err
		}
		if v == nil || ref == nil {
			return o, core.Refuse("NO_VERIFICATION", "Submit the firm's evidence first.")
		}
		o.verification, o.reference = *v, *ref
	}
	o.Outcome, err = c.ReadCase(o.verification, "BUSINESS", id, o.reference)
	return o, err
}

func (m *Module) settle(c *core.C, o outcome) (Firm, error) {
	f, err := core.One[Firm](c, "firm", "firms WHERE id=$1 FOR UPDATE", o.firm)
	if err != nil || o.State == "UNDER_REVIEW" {
		return f, err
	}
	var w ids.ID
	if _, err = c.Scan([]any{&w}, `SELECT id FROM workspaces WHERE firm_id=$1`, f.ID); err != nil {
		return f, err
	}
	if !o.dossier.IsZero() {
		n, err := c.Exec(`UPDATE firm_dossiers SET outcome=$2,decided_at=now() WHERE id=$1 AND outcome='UNDER_REVIEW'`, o.dossier, o.State)
		if err != nil || n == 0 {
			return f, err
		}
	}
	set := core.Set{}
	switch {
	case o.State == "VERIFIED":
		if f.State == "VERIFIED" && o.dossier.IsZero() {
			return f, nil
		}
		set = core.Set{"verification_id": o.verification, "verification_reference": o.reference, "verified_at": c.Now(), "expires_at": o.ExpiresAt, "representative_verified_at": c.Now()}
		for k, v := range o.details {
			set[k] = v
		}
		if o.purpose == "SUCCESSION" {
			if err = m.handOver(c, w, f.RepresentativeID, o.representative); err != nil {
				return f, err
			}
			set["representative_id"] = o.representative
		}
		if f.State == "EXPIRED" || f.State == "REJECTED" {
			if f, err = core.Update[Firm](c, "firms", f.ID, f.Version, core.Set{"state": "UNDER_REVIEW"}); err != nil {
				return f, err
			}
		}
		set["state"] = "VERIFIED"
	case f.State == "UNDER_REVIEW" && o.State == "EXPIRED":
		set["state"] = "REJECTED"
	case f.State == "UNDER_REVIEW":
		set["state"] = o.State
	case o.dossier.IsZero() && f.State == "VERIFIED":
		set["state"] = "EXPIRED"
	default: // a rejected renewal or succession leaves the current facts
		return f, nil
	}
	if f, err = core.Update[Firm](c, "firms", f.ID, f.Version, set); err != nil {
		return f, err
	}
	if f.State == "VERIFIED" {
		if _, err = c.Exec(`UPDATE workspaces SET name=$2,updated_at=now() WHERE id=$1`, w, f.LegalName); err != nil {
			return f, err
		}
	}
	c.Audit("firm.verification_settled", "firm", f.ID, map[string]any{"state": f.State, "purpose": o.purpose})
	return f, changed(c, f, w)
}

func (m *Module) handOver(c *core.C, w, from, to ids.ID) error {
	n, err := c.Exec(`UPDATE workspace_memberships SET roles=CASE WHEN $3=ANY(roles) THEN roles ELSE array_append(roles,$3) END,version=version+1,updated_at=now() WHERE workspace_id=$1 AND account_id=$2 AND state='ACTIVE'`, w, to, core.RoleProprietor)
	if err != nil {
		return err
	}
	if n == 0 {
		return core.Refuse("SUCCESSOR_NOT_ACTIVE", "The approved successor is no longer an active member.")
	}
	_, err = c.Exec(`UPDATE workspace_memberships SET roles=CASE WHEN cardinality(array_remove(roles,$3))=0 THEN ARRAY[$4]::text[] ELSE array_remove(roles,$3) END,version=version+1,updated_at=now() WHERE workspace_id=$1 AND account_id=$2`, w, from, core.RoleProprietor, core.RoleRecords)
	return err
}

// Sweep reads pending decisions and expires lapsed firms.
func (m *Module) Sweep(c *core.C) error {
	list, err := core.All[struct {
		ID ids.ID `json:"id"`
	}](c, `firms WHERE state='UNDER_REVIEW' OR state='VERIFIED' AND expires_at<=now() OR EXISTS(SELECT 1 FROM firm_dossiers d WHERE d.firm_id=firms.id AND d.outcome='UNDER_REVIEW') ORDER BY updated_at LIMIT 50`)
	if err != nil {
		return err
	}
	var errs []error
	for _, v := range list {
		o, err := m.pending(c, v.ID)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, c.InTx(func() error { _, err := m.settle(c, o); return err }))
	}
	_, err = c.Exec(`UPDATE firm_invitations SET state='EXPIRED',version=version+1,updated_at=now() WHERE state='INVITED' AND expires_at<=now()`)
	return errors.Join(append(errs, err)...)
}

// Person is a declared principal of the firm; it grants no access.
type Person struct {
	ID           ids.ID     `json:"id"`
	FirmID       ids.ID     `json:"firm_id"`
	FullName     string     `json:"full_name"`
	Capacity     string     `json:"capacity"`
	OwnershipBPS *int       `json:"ownership_bps"`
	AccountID    *ids.ID    `json:"account_id"`
	EndedAt      *time.Time `json:"ended_at"`
	CreatedAt    time.Time  `json:"created_at"`
}

// PersonInput declares a principal.
type PersonInput struct {
	FullName     string  `json:"full_name" schema:"required,min=3,max=150"`
	Capacity     string  `json:"capacity" schema:"required,enum=PARTNER|DIRECTOR|BENEFICIAL_OWNER|SIGNATORY"`
	OwnershipBPS *int    `json:"ownership_bps" schema:"min=1,max=10000"`
	AccountID    *ids.ID `json:"account_id"`
}

func (m *Module) addPerson(c *core.C, in PersonInput) (Person, error) {
	f, err := firm(c, true)
	if err != nil {
		return Person{}, err
	}
	total := 0
	if _, err = c.Scan([]any{&total}, `SELECT coalesce(sum(ownership_bps),0)::int FROM firm_people WHERE firm_id=$1 AND capacity='BENEFICIAL_OWNER' AND ended_at IS NULL`, f.ID); err != nil {
		return Person{}, err
	}
	if in.Capacity == "BENEFICIAL_OWNER" && (in.OwnershipBPS == nil || total+*in.OwnershipBPS > 10000) {
		return Person{}, core.Bad("INVALID_OWNERSHIP", "Beneficial owners need a share, and all shares together cannot exceed 100%%.")
	}
	p, err := core.Insert(c, "firm_people", Person{ID: ids.New(), FirmID: f.ID, FullName: in.FullName, Capacity: in.Capacity, OwnershipBPS: in.OwnershipBPS, AccountID: in.AccountID})
	c.Audit("firm.person_declared", "firm", f.ID, map[string]any{"capacity": in.Capacity})
	return p, err
}

func (m *Module) endPerson(c *core.C) (core.Ref, error) {
	n, err := c.Exec(`UPDATE firm_people SET ended_at=now() WHERE id=$1 AND firm_id=$2 AND ended_at IS NULL`, c.ID("id"), c.P.Firm)
	if err == nil && n == 0 {
		err = core.Missing("person")
	}
	c.Audit("firm.person_ended", "firm_person", c.ID("id"), nil)
	return core.Ref{ID: c.ID("id"), State: "ENDED"}, err
}

// Unit is a branch or department.
type Unit struct {
	ID        ids.ID    `json:"id"`
	Version   int64     `json:"version"`
	FirmID    ids.ID    `json:"firm_id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Region    string    `json:"region"`
	ParentID  *ids.ID   `json:"parent_id"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// UnitInput describes a branch or department.
type UnitInput struct {
	Version  int64   `json:"version" schema:"min=0"`
	Kind     string  `json:"kind" schema:"required,enum=BRANCH|DEPARTMENT"`
	Name     string  `json:"name" schema:"required,min=2,max=120"`
	Region   string  `json:"region" schema:"format=region"`
	ParentID *ids.ID `json:"parent_id"`
	Active   *bool   `json:"active"`
}

func ownUnit(c *core.C, id *ids.ID) error {
	if id == nil {
		return nil
	}
	ok, err := c.Exists(`firm_units WHERE id=$1 AND firm_id=$2 AND active`, *id, c.P.Firm)
	if err == nil && !ok {
		err = core.Missing("unit")
	}
	return err
}

func (m *Module) addUnit(c *core.C, in UnitInput) (Unit, error) {
	f, err := firm(c, false)
	if err != nil {
		return Unit{}, err
	}
	if err = ownUnit(c, in.ParentID); err != nil {
		return Unit{}, err
	}
	u, err := core.Insert(c, "firm_units", Unit{ID: ids.New(), FirmID: f.ID, Kind: in.Kind, Name: in.Name, Region: in.Region, ParentID: in.ParentID, Active: true})
	c.Audit("firm.unit_added", "firm_unit", u.ID, map[string]any{"kind": in.Kind})
	return u, err
}

func (m *Module) updateUnit(c *core.C, in UnitInput) (Unit, error) {
	u, err := core.One[Unit](c, "unit", `firm_units WHERE id=$1 AND firm_id=$2 FOR UPDATE`, c.ID("id"), c.P.Firm)
	if err != nil {
		return u, err
	}
	if err = ownUnit(c, in.ParentID); err != nil {
		return u, err
	}
	if in.ParentID != nil {
		loop, err := c.Exists(`(WITH RECURSIVE up AS (SELECT id,parent_id FROM firm_units WHERE id=$1 UNION SELECT p.id,p.parent_id FROM firm_units p JOIN up ON p.id=up.parent_id) SELECT 1 FROM up WHERE id=$2) x`, *in.ParentID, u.ID)
		if err != nil || loop {
			return u, errors.Join(err, core.Bad("UNIT_CYCLE", "A unit cannot be placed inside itself."))
		}
	}
	set := core.Set{"kind": in.Kind, "name": in.Name, "region": in.Region, "parent_id": in.ParentID}
	if in.Active != nil {
		set["active"] = *in.Active
	}
	return core.Update[Unit](c, "firm_units", u.ID, in.Version, set)
}

// Member is a person acting for the firm.
type Member struct {
	ID                  ids.ID     `json:"id"`
	Version             int64      `json:"version"`
	WorkspaceID         ids.ID     `json:"workspace_id"`
	AccountID           ids.ID     `json:"account_id"`
	DisplayName         string     `json:"display_name"`
	State               string     `json:"state"`
	Roles               []string   `json:"roles"`
	UnitID              *ids.ID    `json:"unit_id"`
	Title               string     `json:"title"`
	WeeklyCapacityHours int        `json:"weekly_capacity_hours"`
	ApprovalLimitMinor  *int64     `json:"approval_limit_minor"`
	ApprovalCurrency    *string    `json:"approval_currency"`
	ExpiresAt           *time.Time `json:"expires_at"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

const memberView = `(SELECT m.*,a.display_name FROM workspace_memberships m JOIN domain_accounts a ON a.id=m.account_id) x`

func member(c *core.C, id ids.ID) (Member, error) {
	if _, err := c.Exec(`SELECT 1 FROM workspace_memberships WHERE id=$1 AND workspace_id=$2 FOR UPDATE`, id, c.P.Workspace); err != nil {
		return Member{}, err
	}
	return core.One[Member](c, "member", memberView+` WHERE id=$1 AND workspace_id=$2`, id, c.P.Workspace)
}

// MemberInput replaces a member's grant.
type MemberInput struct {
	Version             int64      `json:"version" schema:"required,min=1"`
	Roles               []string   `json:"roles" schema:"required,items=6,max=40"`
	UnitID              *ids.ID    `json:"unit_id"`
	Title               string     `json:"title" schema:"max=120"`
	WeeklyCapacityHours *int       `json:"weekly_capacity_hours" schema:"min=0,max=100"`
	ApprovalLimitMinor  *int64     `json:"approval_limit_minor" schema:"min=0"`
	ApprovalCurrency    *string    `json:"approval_currency" schema:"format=currency"`
	ExpiresAt           *time.Time `json:"expires_at"`
}

// grantable checks that roles exist and that the grantor may give them: only
// the representative becomes proprietor, and nobody grants more than they have.
func grantable(c *core.C, roles []string) error {
	seen := map[string]bool{}
	for _, r := range roles {
		if !slices.Contains(core.Roles(), r) || seen[r] {
			return core.Bad("UNKNOWN_ROLE", "%q is not an assignable role.", r)
		}
		seen[r] = true
		if r == core.RoleProprietor {
			return core.Denied("PROPRIETOR_BY_SUCCESSION", "The proprietor role follows a verified succession.")
		}
		if !slices.Contains(c.P.Roles, core.RoleProprietor) {
			for _, p := range core.RolePermissions(r) {
				if !c.P.Can(p) && p != "credential.submit" && p != "report.sign" {
					return core.Denied("ROLE_EXCEEDS_YOURS", "You cannot grant "+r+": it includes "+p+", which you do not have.")
				}
			}
		}
	}
	return nil
}

func (m *Module) updateMember(c *core.C, in MemberInput) (Member, error) {
	v, err := member(c, c.ID("id"))
	if err != nil {
		return v, err
	}
	roles := in.Roles
	if slices.Contains(v.Roles, core.RoleProprietor) {
		if !slices.Contains(in.Roles, core.RoleProprietor) {
			return v, core.Denied("PROPRIETOR_BY_SUCCESSION", "The proprietor role ends with a verified succession.")
		}
		roles = slices.DeleteFunc(slices.Clone(in.Roles), func(r string) bool { return r == core.RoleProprietor })
	}
	if v.AccountID == c.P.Account && !slices.Contains(v.Roles, core.RoleProprietor) {
		return v, core.Denied("SELF_GRANT", "You cannot change your own roles.")
	}
	if err = grantable(c, roles); err != nil {
		return v, err
	}
	if err = ownUnit(c, in.UnitID); err != nil {
		return v, err
	}
	if in.ApprovalLimitMinor != nil && in.ApprovalCurrency == nil {
		return v, core.Bad("CURRENCY_REQUIRED", "An approval limit needs its currency.")
	}
	capacity := v.WeeklyCapacityHours
	if in.WeeklyCapacityHours != nil {
		capacity = *in.WeeklyCapacityHours
	}
	n, err := c.Exec(`UPDATE workspace_memberships SET roles=$3,unit_id=$4,title=$5,weekly_capacity_hours=$6,approval_limit_minor=$7,approval_currency=$8,expires_at=$9,version=version+1,updated_at=now() WHERE id=$1 AND version=$2`, v.ID, in.Version, in.Roles, in.UnitID, in.Title, capacity, in.ApprovalLimitMinor, in.ApprovalCurrency, in.ExpiresAt)
	if err != nil {
		return v, err
	}
	if n == 0 {
		return v, core.ErrStale
	}
	c.Audit("firm.member_changed", "membership", v.ID, map[string]any{"from": v.Roles, "to": in.Roles})
	return m.announce(c, v.ID)
}

func (m *Module) announce(c *core.C, id ids.ID) (Member, error) {
	v, err := core.One[Member](c, "member", memberView+` WHERE id=$1`, id)
	if err != nil {
		return v, err
	}
	return v, c.Emit(MembershipChanged, "membership", v.ID, map[string]any{"membership_id": v.ID, "workspace_id": v.WorkspaceID, "account_id": v.AccountID, "state": v.State, "roles": v.Roles})
}

// Reason explains a consequential decision.
type Reason struct {
	Reason string `json:"reason" schema:"required,min=5,max=500"`
}

func (m *Module) moveMember(to string) func(*core.C, Reason) (Member, error) {
	return func(c *core.C, in Reason) (Member, error) {
		v, err := member(c, c.ID("id"))
		if err != nil {
			return v, err
		}
		if v.AccountID == c.P.Account || slices.Contains(v.Roles, core.RoleProprietor) {
			return v, core.Denied("PROPRIETOR_BY_SUCCESSION", "The representative and your own membership cannot be ended here.")
		}
		return m.end(c, v, to, in.Reason)
	}
}

func (m *Module) end(c *core.C, v Member, to, reason string) (Member, error) {
	if !core.Allowed("workspace_memberships", v.State, to) || v.State != "SUSPENDED" && to == "ACTIVE" {
		return v, core.Refuse("INVALID_TRANSITION", "A membership that is "+v.State+" cannot become "+to+".")
	}
	if _, err := c.Exec(`UPDATE workspace_memberships SET state=$2,ended_reason=$3,version=version+1,updated_at=now() WHERE id=$1`, v.ID, to, reason); err != nil {
		return v, err
	}
	if to != "ACTIVE" {
		if err := m.MemberRemoved(c, v.WorkspaceID, v.AccountID); err != nil {
			return v, err
		}
	}
	c.Audit("firm.member_"+strings.ToLower(to), "membership", v.ID, map[string]any{"reason": reason})
	return m.announce(c, v.ID)
}

func (m *Module) leave(c *core.C, in Reason) (Member, error) {
	if c.P.Kind != "FIRM" {
		return Member{}, core.Refuse("NOT_A_FIRM", "Your personal workspace cannot be left.")
	}
	v, err := member(c, c.P.Membership)
	if err != nil {
		return v, err
	}
	if slices.Contains(v.Roles, core.RoleProprietor) {
		return v, core.Denied("PROPRIETOR_BY_SUCCESSION", "The representative leaves through a succession.")
	}
	return m.end(c, v, "LEFT", in.Reason)
}

// Invitation offers a person named roles in a firm.
type Invitation struct {
	ID          ids.ID    `json:"id"`
	Version     int64     `json:"version"`
	WorkspaceID ids.ID    `json:"workspace_id"`
	FirmName    string    `json:"firm_name"`
	FirmState   string    `json:"firm_state"`
	Email       string    `json:"email"`
	Roles       []string  `json:"roles"`
	UnitID      *ids.ID   `json:"unit_id"`
	Title       string    `json:"title"`
	State       string    `json:"state"`
	ExpiresAt   time.Time `json:"expires_at"`
	CreatedAt   time.Time `json:"created_at"`
}

const invitationView = `(SELECT i.*,f.legal_name AS firm_name,f.state AS firm_state FROM firm_invitations i JOIN workspaces w ON w.id=i.workspace_id JOIN firms f ON f.id=w.firm_id) x`

// InvitationInput names the person and the offered roles.
type InvitationInput struct {
	Email  string   `json:"email" schema:"required,format=email"`
	Roles  []string `json:"roles" schema:"required,items=6,max=40"`
	UnitID *ids.ID  `json:"unit_id"`
	Title  string   `json:"title" schema:"max=120"`
}

func (m *Module) invite(c *core.C, in InvitationInput) (Invitation, error) {
	f, err := firm(c, false)
	if err != nil {
		return Invitation{}, err
	}
	if f.State == "SUSPENDED" || f.State == "CLOSED" {
		return Invitation{}, core.Refuse("FIRM_NOT_ACTIVE", "The firm cannot invite staff now.")
	}
	if err = grantable(c, in.Roles); err != nil {
		return Invitation{}, err
	}
	if err = ownUnit(c, in.UnitID); err != nil {
		return Invitation{}, err
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if joined, err := c.Exists(`workspace_memberships m JOIN domain_accounts a ON a.id=m.account_id WHERE m.workspace_id=$1 AND a.email=$2 AND m.state IN ('ACTIVE','SUSPENDED')`, c.P.Workspace, email); err != nil || joined {
		return Invitation{}, errors.Join(err, core.Refuse("ALREADY_MEMBER", "This person already belongs to the firm."))
	}
	id, expires := ids.New(), c.Now().Add(invitationTTL)
	if _, err = c.Exec(`INSERT INTO firm_invitations(id,workspace_id,email,roles,unit_id,title,state,role_policy_version,invited_by,expires_at) VALUES($1,$2,$3,$4,$5,$6,'INVITED',$7,$8,$9)`, id, c.P.Workspace, email, in.Roles, in.UnitID, in.Title, core.RolePolicyVersion, c.P.Account, expires); err != nil {
		return Invitation{}, err
	}
	c.Audit("firm.member_invited", "invitation", id, map[string]any{"roles": in.Roles})
	// The invitation carries no secret: only the owner of the confirmed
	// address sees and accepts it after signing in.
	if err = c.Notify(core.Notice{Kind: "TEAM", Account: ids.Nil, Email: email, Title: "Invitation from " + f.LegalName, Message: "You are invited to join the firm. Sign in or register with this email address to answer.", Dedupe: "invitation:" + id.String()}); err != nil {
		return Invitation{}, err
	}
	return core.One[Invitation](c, "invitation", invitationView+` WHERE id=$1`, id)
}

func (m *Module) withdraw(c *core.C) (core.Ref, error) {
	n, err := c.Exec(`UPDATE firm_invitations SET state='REVOKED',version=version+1,updated_at=now() WHERE id=$1 AND workspace_id=$2 AND state='INVITED'`, c.ID("id"), c.P.Workspace)
	if err == nil && n == 0 {
		err = core.Missing("invitation")
	}
	c.Audit("firm.invitation_revoked", "invitation", c.ID("id"), nil)
	return core.Ref{ID: c.ID("id"), State: "REVOKED"}, err
}

func (m *Module) answer(c *core.C) (Invitation, error) {
	if _, err := c.Exec(`SELECT 1 FROM firm_invitations WHERE id=$1 AND email=$2 FOR UPDATE`, c.ID("id"), c.P.Email); err != nil {
		return Invitation{}, err
	}
	v, err := core.One[Invitation](c, "invitation", invitationView+` WHERE id=$1 AND email=$2`, c.ID("id"), c.P.Email)
	if err != nil {
		return v, err
	}
	if v.State != "INVITED" || !v.ExpiresAt.After(c.Now()) || v.FirmState == "CLOSED" || v.FirmState == "SUSPENDED" {
		return v, core.Refuse("INVITATION_CLOSED", "This invitation can no longer be answered.")
	}
	return v, nil
}

func (m *Module) accept(c *core.C, _ core.None) (Member, error) {
	v, err := m.answer(c)
	if err != nil {
		return Member{}, err
	}
	if confirmed, err := c.Exists(`domain_accounts WHERE id=$1 AND (email_confirmed_at IS NOT NULL OR password_hash<>'')`, c.P.Account); err != nil || !confirmed {
		return Member{}, errors.Join(err, core.Denied("EMAIL_NOT_CONFIRMED", "Confirm your email address first."))
	}
	var id ids.ID
	if _, err = c.Scan([]any{&id}, `INSERT INTO workspace_memberships(id,workspace_id,account_id,state,roles,unit_id,title) VALUES($1,$2,$3,'ACTIVE',$4,$5,$6)
		ON CONFLICT (workspace_id,account_id) DO UPDATE SET state='ACTIVE',roles=EXCLUDED.roles,unit_id=EXCLUDED.unit_id,title=EXCLUDED.title,ended_reason=NULL,expires_at=NULL,approval_limit_minor=NULL,approval_currency=NULL,version=workspace_memberships.version+1,updated_at=now() RETURNING id`,
		ids.New(), v.WorkspaceID, c.P.Account, v.Roles, v.UnitID, v.Title); err != nil {
		return Member{}, err
	}
	if _, err = c.Exec(`UPDATE firm_invitations SET state='ACCEPTED',accepted_by=$2,version=version+1,updated_at=now() WHERE id=$1`, v.ID, c.P.Account); err != nil {
		return Member{}, err
	}
	c.Audit("firm.member_joined", "membership", id, map[string]any{"invitation_id": v.ID, "roles": v.Roles})
	return m.announce(c, id)
}

func (m *Module) decline(c *core.C, _ core.None) (core.Ref, error) {
	v, err := m.answer(c)
	if err == nil {
		_, err = c.Exec(`UPDATE firm_invitations SET state='DECLINED',version=version+1,updated_at=now() WHERE id=$1`, v.ID)
	}
	c.Audit("firm.invitation_declined", "invitation", v.ID, nil)
	return core.Ref{ID: v.ID, State: "DECLINED"}, err
}

// Open lists what the acting firm must finish before it closes.
func (m *Module) Open(c *core.C) ([]string, error) {
	var out []string
	if c.P.Kind != "FIRM" {
		return out, core.Refuse("NOT_A_FIRM", "Choose the firm's workspace first.")
	}
	for _, b := range m.Blockers {
		more, err := b(c, []ids.ID{c.P.Workspace})
		if err != nil {
			return out, err
		}
		out = append(out, more...)
	}
	return out, nil
}

// MemberRemoved closes what a former member has open.
func (m *Module) MemberRemoved(c *core.C, workspace, account ids.ID) error {
	for _, f := range m.Removed {
		if err := f(c, workspace, account); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) close(c *core.C, in Reason) (Firm, error) {
	f, err := firm(c, true)
	if err != nil {
		return f, err
	}
	if f.RepresentativeID != c.P.Account {
		return f, core.Denied("NOT_REPRESENTATIVE", "Only the firm's representative closes it.")
	}
	blockers, err := m.Open(c)
	if err != nil {
		return f, err
	}
	if len(blockers) > 0 {
		return f, core.Refuse("OPEN_OBLIGATIONS", strings.Join(blockers, " "))
	}
	if !core.Allowed("firms", f.State, "CLOSED") {
		return f, core.Refuse("INVALID_TRANSITION", "A firm that is "+f.State+" cannot be closed.")
	}
	if f, err = core.Update[Firm](c, "firms", f.ID, f.Version, core.Set{"state": "CLOSED"}); err != nil {
		return f, err
	}
	for _, q := range []string{
		`UPDATE workspaces SET state='CLOSED',updated_at=now() WHERE id=$1`,
		`UPDATE workspace_memberships SET state='REVOKED',ended_reason='FIRM_CLOSED',version=version+1,updated_at=now() WHERE workspace_id=$1 AND state IN ('ACTIVE','SUSPENDED')`,
		`UPDATE firm_invitations SET state='REVOKED',version=version+1,updated_at=now() WHERE workspace_id=$1 AND state='INVITED'`,
		`UPDATE auth_sessions s SET workspace_id=w.id FROM workspaces w WHERE s.workspace_id=$1 AND w.account_id=s.account_id`,
	} {
		if _, err = c.Exec(q, c.P.Workspace); err != nil {
			return f, err
		}
	}
	c.Audit("firm.closed", "firm", f.ID, map[string]any{"reason": in.Reason})
	return f, changed(c, f, c.P.Workspace)
}

// Verified reports whether the acting workspace may transact: personal
// workspaces act on the person's own credentials, firms need current
// verification and an un-suspended firm.
func Verified(c *core.C) error {
	if c.P.Firm == nil {
		return nil
	}
	ok, err := c.Exists(`firms WHERE id=$1 AND state='VERIFIED' AND (expires_at IS NULL OR expires_at>$2)`, *c.P.Firm, c.Now())
	if err == nil && !ok {
		err = core.Denied("FIRM_NOT_VERIFIED", "The firm's registration and signatory authority are not currently verified.")
	}
	return err
}
