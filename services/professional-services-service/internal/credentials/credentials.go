// Package credentials holds the professional qualifications of an account.
// The Verification Service decides them; this service caches bounded facts
// and derives, per service and jurisdiction, what a person may do now.
package credentials

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/accounts"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

var (
	// CredentialChanged announces one qualification of possibly many.
	CredentialChanged = core.Event("professional.qualification.updated.v1", "credential", map[string]any{"credential_id": core.UUID, "account_id": core.UUID, "profession": core.Str, "jurisdiction": core.Str, "state": core.Str, "verification_id": core.NUUID, "expires_at": core.NTime})
	// RestrictionChanged announces a signed decision that limits work.
	RestrictionChanged = core.Event("professional.restriction.changed.v1", "restriction", map[string]any{"restriction_id": core.UUID, "scope": core.Str, "target_id": core.UUID, "effect": core.Str, "state": core.Str, "reason_code": core.Str})
)

func init() {
	core.Existing("professional.credential.updated.v1")
	core.Machine("credentials", "DRAFT>SUBMITTED,DRAFT>UNDER_REVIEW,SUBMITTED>UNDER_REVIEW,UNDER_REVIEW>VERIFIED,UNDER_REVIEW>REJECTED,UNDER_REVIEW>EXPIRED,REJECTED>UNDER_REVIEW,EXPIRED>UNDER_REVIEW,EXPIRED>VERIFIED,VERIFIED>UNDER_REVIEW,VERIFIED>EXPIRED,VERIFIED>SUSPENDED,VERIFIED>REVOKED,EXPIRED>REVOKED,SUSPENDED>VERIFIED,SUSPENDED>EXPIRED,SUSPENDED>REVOKED")
	core.Machine("restrictions", "ACTIVE>LIFTED")
}

// Module manages qualifications, the service catalogue and restrictions.
type Module struct {
	// Restricted runs in the transaction that restricts an account,
	// credential, firm or listing (pauses work, withdraws projections).
	Restricted []func(c *core.C, r Restriction) error
}

// Credential is one licence or qualification in one jurisdiction.
type Credential struct {
	ID                     ids.ID     `json:"id"`
	Version                int64      `json:"version"`
	AccountID              ids.ID     `json:"account_id"`
	Profession             string     `json:"profession"`
	LicenceNumber          string     `json:"licence_number"`
	IssuingBody            string     `json:"issuing_body"`
	Jurisdiction           string     `json:"jurisdiction"`
	NumberScope            string     `json:"number_scope"`
	Qualifications         []string   `json:"qualifications"`
	Specialisations        []string   `json:"specialisations"`
	PracticeAddress        string     `json:"practice_address"`
	YearsExperience        *int       `json:"years_experience"`
	ProfessionalReferences []string   `json:"professional_references"`
	IssuedOn               *time.Time `json:"issued_on"`
	State                  string     `json:"state"`
	EvidenceVersion        int        `json:"evidence_version"`
	VerificationID         *ids.ID    `json:"verification_id"`
	VerifiedAt             *time.Time `json:"verified_at"`
	ExpiresAt              *time.Time `json:"expires_at"`
	PendingSubmission      *ids.ID    `json:"pending_submission"`
	Legacy                 bool       `json:"legacy"`
	Quarantined            bool       `json:"quarantined"`
	CreatedAt              time.Time  `json:"created_at"`
	UpdatedAt              time.Time  `json:"updated_at"`
}

// Current reports whether the credential authorises work at t.
func (v Credential) Current(t time.Time) bool {
	return v.State == "VERIFIED" && !v.Quarantined && v.ExpiresAt != nil && v.ExpiresAt.After(t)
}

// Input describes a qualification.
type Input struct {
	Profession             string    `json:"profession" schema:"required,format=code"`
	LicenceNumber          string    `json:"licence_number" schema:"required,min=3,max=100"`
	IssuingBody            string    `json:"issuing_body" schema:"required,min=2,max=150"`
	Jurisdiction           string    `json:"jurisdiction" schema:"required,format=region"`
	NumberScope            string    `json:"number_scope" schema:"enum=PERSONAL|SHARED_FIRM"`
	Qualifications         []string  `json:"qualifications" schema:"max=200,items=30"`
	Specialisations        []string  `json:"specialisations" schema:"max=100,items=30"`
	PracticeAddress        string    `json:"practice_address" schema:"required,min=5,max=300"`
	YearsExperience        *int      `json:"years_experience" schema:"min=0,max=80"`
	ProfessionalReferences []string  `json:"professional_references" schema:"max=200,items=10"`
	IssuedOn               core.Date `json:"issued_on" schema:"format=date"`
}

// Submission sends evidence; for a verified credential it is a renewal.
type Submission struct {
	Version  int64               `json:"version" schema:"required,min=1"`
	Evidence []core.CaseEvidence `json:"evidence" schema:"required,items=10"`
}

// Detail is a credential with its evidence history and proofs.
type Detail struct {
	Credential
	Submissions []SubmissionView `json:"submissions"`
	Proofs      []Proof          `json:"proofs"`
	Conflicts   int              `json:"open_conflicts"`
}

// SubmissionView is one immutable evidence version.
type SubmissionView struct {
	ID              ids.ID         `json:"id"`
	EvidenceVersion int            `json:"evidence_version"`
	Details         map[string]any `json:"details"`
	Digest          string         `json:"digest"`
	VerificationID  ids.ID         `json:"verification_id"`
	Outcome         string         `json:"outcome"`
	DecidedAt       *time.Time     `json:"decided_at"`
	CreatedAt       time.Time      `json:"created_at"`
}

// Proof is insurance or disciplinary evidence with its own decision.
type Proof struct {
	ID             ids.ID     `json:"id"`
	Version        int64      `json:"version"`
	CredentialID   ids.ID     `json:"credential_id"`
	AccountID      ids.ID     `json:"account_id"`
	Kind           string     `json:"kind"`
	Issuer         string     `json:"issuer"`
	Reference      string     `json:"reference"`
	MediaID        ids.ID     `json:"media_id"`
	VerificationID ids.ID     `json:"verification_id"`
	CaseReference  string     `json:"-" db:"verification_reference"`
	State          string     `json:"state"`
	ExpiresAt      *time.Time `json:"expires_at"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// ProofInput submits insurance or disciplinary evidence.
type ProofInput struct {
	Kind      string `json:"kind" schema:"required,enum=PROFESSIONAL_INDEMNITY|DISCIPLINARY_STATUS"`
	Issuer    string `json:"issuer" schema:"required,min=2,max=150"`
	Reference string `json:"reference" schema:"required,min=3,max=100"`
	MediaID   ids.ID `json:"media_id" schema:"required"`
}

// Profession is a catalogue entry.
type Profession struct {
	Code      string `json:"code"`
	Version   int    `json:"version"`
	Name      string `json:"name"`
	Regulated bool   `json:"regulated"`
	Active    bool   `json:"active"`
}

// ServiceType is a catalogue entry for work the platform supports.
type ServiceType struct {
	Code              string   `json:"code"`
	Version           int      `json:"version"`
	Name              string   `json:"name"`
	Professions       []string `json:"professions"`
	Regulated         bool     `json:"regulated"`
	Independent       bool     `json:"independent"`
	RequiresInsurance bool     `json:"requires_insurance"`
	CaseKind          *string  `json:"case_kind"`
	Jurisdictions     []string `json:"jurisdictions"`
	Active            bool     `json:"active"`
}

// Routes declares the qualification API.
func (m *Module) Routes() []core.Route {
	admin := core.From(platform.AdminService)
	return slices.Concat(core.Tagged("Qualifications",
		core.Get("/catalogue/professions", "", "Professions this platform supports; not a statement about any regulator", func(c *core.C) (accounts.Items[Profession], error) {
			v, err := core.All[Profession](c, `current_professions WHERE active ORDER BY name`)
			return accounts.Items[Profession]{Items: v}, err
		}, core.Anonymous()),
		core.Get("/catalogue/services", "", "Service types, the professions they need and whether sign-off is regulated", func(c *core.C) (accounts.Items[ServiceType], error) {
			v, err := core.All[ServiceType](c, `current_services WHERE active ORDER BY name`)
			return accounts.Items[ServiceType]{Items: v}, err
		}, core.Anonymous()),
		core.Get("/credentials", "", "List my qualifications", func(c *core.C) (accounts.Items[Credential], error) {
			v, err := core.All[Credential](c, `credentials WHERE account_id=$1 ORDER BY created_at LIMIT 200`, c.P.Account)
			return accounts.Items[Credential]{Items: v}, err
		}),
		core.Get("/credentials/{id}", "", "One qualification with evidence versions and proofs", m.detail),
		core.Post("/credentials", "", "Add a qualification in one jurisdiction", m.create, core.Status(201)),
		core.Put("/credentials/{id}", "", "Correct a qualification that is not under review or verified", m.edit),
		core.PostX("/credentials/{id}/submit", "", "Submit evidence, or renew a verified qualification", m.prepare, m.submit, core.StepUp(), core.Status(202)),
		core.PostX("/credentials/{id}/refresh", "", "Read the verification decision back", m.read, func(c *core.C, _ core.None, d decision) (Credential, error) { return m.settle(c, d) }),
		core.PostX("/credentials/{id}/proofs", "", "Submit professional indemnity or disciplinary evidence", m.prepareProof, m.addProof, core.StepUp(), core.Status(202)),
		core.PostX("/credentials/{id}/proofs/{proof_id}/refresh", "", "Read the decision on insurance or disciplinary evidence", m.readProof, m.settleProof),
		core.Get("/eligibility", "", "Whether I may do a service in a jurisdiction now, and why not", m.eligibility, core.Q("service", "Service code."), core.Q("jurisdiction", "ISO 3166 region.")),
	), core.Tagged("Oversight",
		core.Get("/professionals/{id}/eligibility", "", "Eligibility of a professional for a service in a jurisdiction", m.eligibilityOf, core.From(platform.IndividualOwnerService, platform.BusinessOperationsService, platform.PropertyOperationsService, platform.PropertyManagerService, platform.MarketplaceService, platform.AdminService), core.Q("service", "Service code."), core.Q("jurisdiction", "ISO 3166 region.")),
		core.Post("/professionals/restrictions", "", "Apply a decided restriction to an account, credential, firm or listing", m.restrict, core.From(platform.AdminService, platform.VerificationService), core.Status(201)),
		core.Post("/professionals/restrictions/lift", "", "Lift a restriction by a later decision", m.lift, core.From(platform.AdminService, platform.VerificationService)),
		core.Get("/professionals/credential-conflicts", "", "Open licence conflicts found by migration or verification", func(c *core.C) (core.Page[Conflict], error) {
			return core.List[Conflict](c, "credential_conflicts", "state='OPEN'")
		}, admin, core.Paging()),
		core.Post("/professionals/credential-conflicts/{id}/resolve", "", "Record the evidenced decision on a licence conflict", m.resolve, admin),
		core.Post("/professionals/catalogue/services", "", "Publish a new version of a service type", m.publishService, admin, core.Status(201)),
	))
}

func mine(c *core.C, lock bool) (Credential, error) {
	q := `credentials WHERE id=$1 AND account_id=$2`
	if lock {
		q += " FOR UPDATE"
	}
	return core.One[Credential](c, "credential", q, c.ID("id"), c.P.Account)
}

func (m *Module) detail(c *core.C) (Detail, error) {
	v, err := mine(c, false)
	d := Detail{Credential: v}
	if err != nil {
		return d, err
	}
	if d.Submissions, err = core.All[SubmissionView](c, `credential_submissions WHERE credential_id=$1 ORDER BY evidence_version DESC LIMIT 100`, v.ID); err != nil {
		return d, err
	}
	if d.Proofs, err = core.All[Proof](c, `credential_proofs WHERE credential_id=$1 ORDER BY id DESC LIMIT 100`, v.ID); err != nil {
		return d, err
	}
	_, err = c.Scan([]any{&d.Conflicts}, `SELECT count(*)::int FROM credential_conflicts WHERE credential_id=$1 AND state='OPEN'`, v.ID)
	return d, err
}

func (in Input) set() (core.Set, error) {
	s := core.Set{"licence_number": strings.TrimSpace(in.LicenceNumber), "issuing_body": strings.TrimSpace(in.IssuingBody), "jurisdiction": in.Jurisdiction, "number_scope": in.NumberScope, "qualifications": append([]string{}, in.Qualifications...),
		"specialisations": append([]string{}, in.Specialisations...), "practice_address": in.PracticeAddress, "years_experience": in.YearsExperience, "professional_references": append([]string{}, in.ProfessionalReferences...)}
	if in.NumberScope == "" {
		s["number_scope"] = "PERSONAL"
	}
	if in.IssuedOn != "" {
		t, _ := time.Parse(time.DateOnly, in.IssuedOn)
		if t.After(time.Now()) {
			return nil, core.Bad("INVALID_ISSUE_DATE", "The issue date is in the future.")
		}
		s["issued_on"] = t
	}
	return s, nil
}

func (m *Module) create(c *core.C, in Input) (Credential, error) {
	var legacy *string
	found, err := c.Scan([]any{&legacy}, `SELECT legacy_code FROM current_professions WHERE code=$1 AND active`, in.Profession)
	if err != nil || !found {
		return Credential{}, errors.Join(err, core.Bad("UNKNOWN_PROFESSION", "Choose a profession from the catalogue."))
	}
	set, err := in.set()
	if err != nil {
		return Credential{}, err
	}
	id := ids.New()
	// The first qualification also backs the original single-profile routes,
	// so clients of both generations see the same facts.
	primary := false
	if legacy != nil {
		n, err := c.Exec(`INSERT INTO professional_profiles(account_id,id,profession,license_number,state) VALUES($1,$2,$3,$4,'UNVERIFIED') ON CONFLICT (account_id) DO NOTHING`, c.P.Account, id, in.Profession, set["licence_number"])
		if err != nil {
			return Credential{}, err
		}
		primary = n == 1
	}
	if !primary {
		if _, err = c.Exec(`INSERT INTO credentials(id,account_id,profession,licence_number,state) VALUES($1,$2,$3,$4,'DRAFT')`, id, c.P.Account, in.Profession, set["licence_number"]); err != nil {
			return Credential{}, err
		}
	}
	set["legacy"] = false
	v, err := core.Update[Credential](c, "credentials", id, 1, set)
	if err != nil {
		return v, err
	}
	c.Audit("credential.added", "credential", v.ID, map[string]any{"profession": v.Profession, "jurisdiction": v.Jurisdiction})
	return v, announce(c, v)
}

func announce(c *core.C, v Credential) error {
	if err := c.Emit(CredentialChanged, "credential", v.ID, map[string]any{"credential_id": v.ID, "account_id": v.AccountID, "profession": v.Profession, "jurisdiction": v.Jurisdiction, "state": v.State, "verification_id": v.VerificationID, "expires_at": v.ExpiresAt}); err != nil {
		return err
	}
	if primary, err := c.Exists(`professional_profiles WHERE id=$1`, v.ID); err != nil || !primary || v.State == "DRAFT" || v.VerificationID == nil || v.ExpiresAt == nil {
		return err
	}
	return c.Emit("professional.credential.updated.v1", "account", v.AccountID, map[string]any{"account_id": v.AccountID, "state": v.State, "verification_id": v.VerificationID, "expires_at": v.ExpiresAt})
}

func (m *Module) edit(c *core.C, in Input) (Credential, error) {
	v, err := mine(c, true)
	if err != nil {
		return v, err
	}
	if v.State != "DRAFT" && v.State != "REJECTED" || in.Profession != v.Profession {
		return v, core.Refuse("CREDENTIAL_LOCKED", "Verified details change only through a new submission; another profession is another qualification.")
	}
	set, err := in.set()
	if err != nil {
		return v, err
	}
	v, err = core.Update[Credential](c, "credentials", v.ID, v.Version, set)
	if err == nil {
		_, err = c.Exec(`UPDATE professional_profiles SET license_number=$2,version=version+1,updated_at=now() WHERE id=$1 AND license_number<>$2`, v.ID, v.LicenceNumber)
	}
	c.Audit("credential.corrected", "credential", v.ID, nil)
	return v, err
}

type opened struct {
	version              int64
	digest, reference    string
	subject, id, caseRef ids.ID
	details              map[string]any
}

func (m *Module) prepare(c *core.C, in Submission) (opened, error) {
	v, err := mine(c, false)
	if err != nil {
		return opened{}, err
	}
	if err = core.Expect(v.Version, in.Version); err != nil {
		return opened{}, err
	}
	if v.PendingSubmission != nil || v.State == "UNDER_REVIEW" || v.State == "SUSPENDED" || v.State == "REVOKED" {
		return opened{}, core.Refuse("VERIFICATION_IN_PROGRESS", "This qualification cannot be submitted while it is "+v.State+" or a decision is open.")
	}
	if v.Jurisdiction == "" || v.IssuingBody == "" {
		return opened{}, core.Bad("DETAILS_REQUIRED", "Add the issuing body and jurisdiction before submitting.")
	}
	licence := false
	parts := []string{v.ID.String(), v.Profession, v.LicenceNumber, v.IssuingBody, v.Jurisdiction}
	for _, e := range in.Evidence {
		licence = licence || e.Kind == "PROFESSIONAL_LICENSE"
		parts = append(parts, e.Kind, e.MediaID.String())
	}
	if !licence {
		return opened{}, core.Bad("LICENCE_REQUIRED", "Include the licence document (PROFESSIONAL_LICENSE).")
	}
	o := opened{version: v.Version, id: v.ID, subject: v.ID, reference: "qualification:" + v.ID.String(), digest: security.SHA256Hex([]byte(strings.Join(parts, "\x00"))),
		details: map[string]any{"profession": v.Profession, "licence_number": v.LicenceNumber, "issuing_body": v.IssuingBody, "jurisdiction": v.Jurisdiction, "qualifications": v.Qualifications}}
	if primary, err := c.Exists(`professional_profiles WHERE id=$1`, v.ID); err != nil {
		return o, err
	} else if primary {
		o.subject, o.reference = v.AccountID, "professional:"+v.AccountID.String()
	}
	o.caseRef, err = c.OpenCase(core.CaseRequest{Key: "ps-credential:" + v.ID.String() + ":" + o.digest[:24] + ":" + time.Duration(v.EvidenceVersion).String(), Type: "PROFESSIONAL_CREDENTIAL", SubjectType: "PROFESSIONAL", Subject: o.subject, Reference: o.reference, Evidence: in.Evidence,
		Metadata: map[string]string{"profession": strings.ToLower(v.Profession), "account_id": v.AccountID.String(), "credential_id": v.ID.String(), "licence_number": v.LicenceNumber, "issuing_body": v.IssuingBody, "jurisdiction": v.Jurisdiction, "evidence_digest": o.digest}})
	return o, err
}

func (m *Module) submit(c *core.C, in Submission, o opened) (Credential, error) {
	v, err := mine(c, true)
	if err != nil {
		return v, err
	}
	if err = core.Expect(v.Version, o.version); err != nil {
		return v, err
	}
	media := make([]ids.ID, len(in.Evidence))
	for i, e := range in.Evidence {
		media[i] = e.MediaID
	}
	sub := ids.New()
	if _, err = c.Exec(`INSERT INTO credential_submissions(id,credential_id,account_id,evidence_version,details,media_ids,digest,verification_id,verification_reference) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, sub, v.ID, v.AccountID, v.EvidenceVersion+1, o.details, media, o.digest, o.caseRef, o.reference); err != nil {
		return v, err
	}
	set := core.Set{"pending_submission": sub, "evidence_version": v.EvidenceVersion + 1}
	if v.State != "VERIFIED" { // a renewal leaves the current decision in force
		set["state"], set["verification_id"], set["verification_subject"], set["verification_reference"] = "UNDER_REVIEW", o.caseRef, o.subject, o.reference
	}
	if v, err = core.Update[Credential](c, "credentials", v.ID, v.Version, set); err != nil {
		return v, err
	}
	if err = mirror(c, v, o.caseRef); err != nil {
		return v, err
	}
	c.Audit("credential.submitted", "credential", v.ID, map[string]any{"evidence_version": v.EvidenceVersion, "digest": o.digest})
	return v, announce(c, v)
}

// mirror keeps the original profile equal to the primary qualification.
func mirror(c *core.C, v Credential, caseRef ids.ID) error {
	state := map[string]string{"UNDER_REVIEW": "PENDING", "VERIFIED": "VERIFIED", "REJECTED": "REJECTED", "EXPIRED": "EXPIRED", "SUSPENDED": "EXPIRED", "REVOKED": "EXPIRED"}[v.State]
	if state == "" {
		return nil
	}
	expires := v.ExpiresAt
	if v.State == "SUSPENDED" || v.State == "REVOKED" {
		now := c.Now()
		expires = &now
	}
	_, err := c.Exec(`UPDATE professional_profiles SET state=$2,verification_id=CASE WHEN $2='VERIFIED' AND state='VERIFIED' AND $6 THEN verification_id ELSE $3 END,verified_at=$4,expires_at=$5,version=version+1,updated_at=now() WHERE id=$1`, v.ID, state, caseRef, v.VerifiedAt, expires, v.PendingSubmission != nil)
	return err
}

type decision struct {
	core.Outcome
	credential, submission, verification, subject ids.ID
	reference                                     string
	details                                       map[string]any
}

func (m *Module) read(c *core.C, _ core.None) (decision, error) {
	v, err := mine(c, false)
	if err != nil {
		return decision{}, err
	}
	return m.pending(c, v.ID)
}

func (m *Module) pending(c *core.C, id ids.ID) (d decision, err error) {
	d.credential = id
	var owner ids.ID
	found, err := c.Scan([]any{&d.submission, &d.verification, &d.reference, &d.details, &owner}, `SELECT s.id,s.verification_id,s.verification_reference,s.details,s.account_id FROM credentials c JOIN credential_submissions s ON s.id=c.pending_submission WHERE c.id=$1`, id)
	if err != nil {
		return d, err
	}
	if !found {
		var v, subject *ids.ID
		var ref *string
		if _, err = c.Scan([]any{&v, &subject, &ref}, `SELECT verification_id,verification_subject,verification_reference FROM credentials WHERE id=$1`, id); err != nil {
			return d, err
		}
		if v == nil || subject == nil || ref == nil {
			return d, core.Refuse("NO_VERIFICATION", "Submit evidence first.")
		}
		d.verification, d.subject, d.reference = *v, *subject, *ref
	} else if d.subject = id; strings.HasPrefix(d.reference, "professional:") {
		d.subject = owner
	}
	d.Outcome, err = c.ReadCase(d.verification, "PROFESSIONAL_CREDENTIAL", d.subject, d.reference)
	return d, err
}

func (m *Module) settle(c *core.C, d decision) (Credential, error) {
	v, err := core.One[Credential](c, "credential", "credentials WHERE id=$1 FOR UPDATE", d.credential)
	if err != nil || d.State == "UNDER_REVIEW" || v.State == "REVOKED" || v.State == "SUSPENDED" {
		return v, err
	}
	set := core.Set{}
	if !d.submission.IsZero() {
		if v.PendingSubmission == nil || *v.PendingSubmission != d.submission {
			return v, nil // settled by a concurrent readback
		}
		if _, err = c.Exec(`UPDATE credential_submissions SET outcome=$2,decided_at=now() WHERE id=$1`, d.submission, d.State); err != nil {
			return v, err
		}
		set["pending_submission"] = nil
	}
	switch {
	case d.State == "VERIFIED":
		if v.State == "VERIFIED" && d.submission.IsZero() {
			return v, nil
		}
		set["state"], set["verification_id"], set["verification_subject"], set["verification_reference"], set["verified_at"], set["expires_at"] = "VERIFIED", d.verification, d.subject, d.reference, c.Now(), d.ExpiresAt
		for _, k := range []string{"licence_number", "issuing_body", "jurisdiction"} {
			if x, ok := d.details[k]; ok {
				set[k] = x
			}
		}
	case v.State == "VERIFIED" && !d.submission.IsZero(): // rejected renewal
	case v.State == "VERIFIED":
		set["state"] = "EXPIRED"
	case v.State == "UNDER_REVIEW":
		set["state"] = d.State
	default:
		return v, nil
	}
	// Two people cannot hold one licence. The later one is set aside for a
	// decision in the same write that verifies it.
	var other ids.ID
	if set["state"] == "VERIFIED" && v.NumberScope == "PERSONAL" {
		licence, region := v.LicenceNumber, v.Jurisdiction
		if x, ok := set["licence_number"].(string); ok {
			licence = x
		}
		if x, ok := set["jurisdiction"].(string); ok {
			region = x
		}
		dup, err := c.Scan([]any{&other}, `SELECT id FROM credentials WHERE account_id<>$1 AND profession=$2 AND upper(licence_number)=upper($3) AND (jurisdiction=$4 OR jurisdiction='') AND state IN ('VERIFIED','SUSPENDED') AND number_scope='PERSONAL' ORDER BY created_at LIMIT 1`, v.AccountID, v.Profession, licence, region)
		if err != nil {
			return v, err
		}
		cleared, err := c.Exists(`credential_conflicts WHERE credential_id=$1 AND other_credential_id=$2 AND state='CLEARED'`, v.ID, other)
		if err != nil {
			return v, err
		}
		if dup && !cleared {
			set["quarantined"] = true
		} else {
			other = ids.Nil
		}
	}
	if v, err = core.Update[Credential](c, "credentials", v.ID, v.Version, set); err != nil {
		return v, err
	}
	if !other.IsZero() {
		if _, err = c.Exec(`INSERT INTO credential_conflicts(id,credential_id,other_credential_id,basis) VALUES($1,$2,$3,'SAME_LICENCE_VERIFIED_TWICE') ON CONFLICT DO NOTHING`, ids.New(), v.ID, other); err != nil {
			return v, err
		}
	}
	if err = mirror(c, v, d.verification); err != nil {
		return v, err
	}
	if v.State == "EXPIRED" {
		if err = m.lapse(c, v, "CREDENTIAL_EXPIRED"); err != nil {
			return v, err
		}
	}
	c.Audit("credential.settled", "credential", v.ID, map[string]any{"state": v.State, "quarantined": v.Quarantined})
	return v, announce(c, v)
}

// lapse tells the other modules that work under a credential must stop.
func (m *Module) lapse(c *core.C, v Credential, code string) error {
	for _, f := range m.Restricted {
		if err := f(c, Restriction{Scope: "CREDENTIAL", TargetID: v.ID, Effect: "NO_SIGNING", ReasonCode: code, State: "ACTIVE"}); err != nil {
			return err
		}
	}
	return c.Notify(core.Notice{Kind: "CREDENTIAL", Account: v.AccountID, Title: "A qualification is no longer current", Message: "Renew it to keep offering and signing the services that need it.", LinkType: "credential", Link: v.ID, Dedupe: "credential-lapse:" + v.ID.String() + ":" + time.Duration(v.Version).String()})
}

func proofReference(in ProofInput) string {
	digest := strings.ToUpper(security.SHA256Hex([]byte(strings.Join([]string{in.Kind, in.Issuer, in.Reference, in.MediaID.String()}, "\x00")))[:40])
	if in.Kind == "PROFESSIONAL_INDEMNITY" {
		return "insurance:PROFESSIONAL_INDEMNITY_" + digest
	}
	return "discipline:" + digest
}

func (m *Module) prepareProof(c *core.C, in ProofInput) (opened, error) {
	v, err := mine(c, false)
	if err != nil {
		return opened{}, err
	}
	o := opened{id: ids.New(), reference: proofReference(in)}
	q := core.CaseRequest{Key: "ps-proof:" + v.ID.String() + ":" + strings.Split(o.reference, ":")[1], Reference: o.reference, Metadata: map[string]string{"account_id": v.AccountID.String(), "credential_id": v.ID.String(), "issuer": in.Issuer, "policy_reference": in.Reference}}
	if in.Kind == "PROFESSIONAL_INDEMNITY" {
		q.Type, q.SubjectType, q.Subject, q.Evidence = "INSURANCE_COVER", "USER", v.AccountID, []core.CaseEvidence{{MediaID: in.MediaID, Kind: "INSURANCE_CERTIFICATE"}}
	} else {
		q.Type, q.SubjectType, q.Subject, q.Evidence = "PROFESSIONAL_CREDENTIAL", "PROFESSIONAL", v.ID, []core.CaseEvidence{{MediaID: in.MediaID, Kind: "DISCIPLINARY_RECORD"}}
	}
	o.subject = q.Subject
	o.caseRef, err = c.OpenCase(q)
	return o, err
}

func (m *Module) addProof(c *core.C, in ProofInput, o opened) (Proof, error) {
	v, err := mine(c, true)
	if err != nil {
		return Proof{}, err
	}
	p, err := core.Insert(c, "credential_proofs", Proof{ID: o.id, CredentialID: v.ID, AccountID: v.AccountID, Kind: in.Kind, Issuer: in.Issuer, Reference: in.Reference, MediaID: in.MediaID, VerificationID: o.caseRef, CaseReference: o.reference, State: "UNDER_REVIEW"})
	c.Audit("credential.proof_submitted", "credential", v.ID, map[string]any{"kind": in.Kind})
	return p, err
}

func (m *Module) readProof(c *core.C, _ core.None) (core.Outcome, error) {
	p, err := core.One[Proof](c, "proof", `credential_proofs WHERE id=$1 AND credential_id=$2 AND account_id=$3`, c.ID("proof_id"), c.ID("id"), c.P.Account)
	if err != nil {
		return core.Outcome{}, err
	}
	return proofOutcome(c, p)
}

func proofOutcome(c *core.C, p Proof) (core.Outcome, error) {
	kind, subject := "PROFESSIONAL_CREDENTIAL", p.CredentialID
	if p.Kind == "PROFESSIONAL_INDEMNITY" {
		kind, subject = "INSURANCE_COVER", p.AccountID
	}
	return c.ReadCase(p.VerificationID, kind, subject, p.CaseReference)
}

func (m *Module) settleProof(c *core.C, _ core.None, o core.Outcome) (Proof, error) {
	return m.saveProof(c, c.ID("proof_id"), o)
}

func (m *Module) saveProof(c *core.C, id ids.ID, o core.Outcome) (Proof, error) {
	p, err := core.One[Proof](c, "proof", `credential_proofs WHERE id=$1 FOR UPDATE`, id)
	if err != nil || o.State == p.State {
		return p, err
	}
	c.Audit("credential.proof_settled", "credential", p.CredentialID, map[string]any{"kind": p.Kind, "state": o.State})
	return core.Update[Proof](c, "credential_proofs", p.ID, p.Version, core.Set{"state": o.State, "expires_at": o.ExpiresAt})
}

// Sweep settles open decisions and expires lapsed facts.
func (m *Module) Sweep(c *core.C) error {
	type ref struct {
		ID ids.ID `json:"id"`
	}
	var errs []error
	list, err := core.All[ref](c, `credentials WHERE pending_submission IS NOT NULL OR state='UNDER_REVIEW' OR state='VERIFIED' AND expires_at<=now() ORDER BY updated_at LIMIT 100`)
	if err != nil {
		return err
	}
	for _, v := range list {
		d, err := m.pending(c, v.ID)
		if err != nil {
			errs = append(errs, err)
			// The local expiry holds even when Verification is unreachable.
			d = decision{credential: v.ID, Outcome: core.Outcome{State: "EXPIRED"}}
			lapsed, e := c.Exists(`credentials WHERE id=$1 AND state='VERIFIED' AND expires_at<=now()`, v.ID)
			if e != nil || !lapsed {
				continue
			}
		}
		errs = append(errs, c.InTx(func() error { _, err := m.settle(c, d); return err }))
	}
	proofs, err := core.All[Proof](c, `credential_proofs WHERE state='UNDER_REVIEW' OR state='VERIFIED' AND expires_at<=now() ORDER BY updated_at LIMIT 100`)
	for _, p := range proofs {
		o, err := proofOutcome(c, p)
		if err == nil {
			err = c.InTx(func() error { _, err := m.saveProof(c, p.ID, o); return err })
		}
		errs = append(errs, err)
	}
	return errors.Join(append(errs, err, m.expireRestrictions(c))...)
}

// Eligibility explains a decision without exposing evidence.
type Eligibility struct {
	AccountID         ids.ID     `json:"account_id"`
	Service           string     `json:"service"`
	Jurisdiction      string     `json:"jurisdiction"`
	Eligible          bool       `json:"eligible"`
	Regulated         bool       `json:"regulated"`
	Reason            string     `json:"reason"`
	CredentialID      *ids.ID    `json:"credential_id"`
	CredentialVersion int64      `json:"credential_version"`
	Profession        string     `json:"profession"`
	LicenceNumber     string     `json:"licence_number"`
	IssuingBody       string     `json:"issuing_body"`
	ValidUntil        *time.Time `json:"valid_until"`
	Insured           bool       `json:"insured"`
}

// Err is the refusal of an ineligible answer.
func (e Eligibility) Err() error {
	if e.Eligible {
		return nil
	}
	return core.Denied("NOT_ELIGIBLE", e.Reason)
}

// Covers reports whether a licence for region a covers work in b.
func Covers(a, b string) bool {
	return a != "" && (a == b || len(a) == 2 && strings.HasPrefix(b, a+"-"))
}

// Eligible is the single gate for restricted work: active account, current
// credential for the service and jurisdiction, required cover, and no
// restriction with one of the blocking effects.
func Eligible(c *core.C, account ids.ID, service, jurisdiction string, signing bool) (Eligibility, error) {
	e := Eligibility{AccountID: account, Service: service, Jurisdiction: jurisdiction}
	s, err := core.One[ServiceType](c, "service", `current_services WHERE code=$1 AND active`, service)
	if err != nil {
		return e, err
	}
	e.Regulated = s.Regulated
	if !core.Format("region", jurisdiction) {
		return e, core.Bad("JURISDICTION_REQUIRED", "Name the region the work is in.")
	}
	if len(s.Jurisdictions) > 0 && !slices.ContainsFunc(s.Jurisdictions, func(j string) bool { return Covers(j, jurisdiction) }) {
		e.Reason = "This service is not offered in that jurisdiction."
		return e, nil
	}
	active, err := c.Exists(`domain_accounts WHERE id=$1 AND status='ACTIVE'`, account)
	if err != nil {
		return e, err
	}
	if !active {
		e.Reason = "The account is not active."
		return e, nil
	}
	effects := []string{"FULL", "NO_NEW_WORK"}
	if signing {
		effects = []string{"FULL", "NO_SIGNING"}
	}
	blocked := func(target ids.ID) (bool, error) {
		return c.Exists(`restrictions WHERE target_id=$1 AND state='ACTIVE' AND effect=ANY($2) AND (expires_at IS NULL OR expires_at>now())`, target, effects)
	}
	if b, err := blocked(account); err != nil || b {
		e.Reason = "The account is restricted."
		return e, err
	}
	if !s.Regulated {
		e.Eligible, e.Reason = true, "No licence is needed; this work carries no regulated sign-off."
		return e, nil
	}
	list, err := core.All[Credential](c, `credentials WHERE account_id=$1 AND profession=ANY($2) ORDER BY expires_at DESC NULLS LAST LIMIT 50`, account, s.Professions)
	if err != nil {
		return e, err
	}
	e.Reason = "A verified qualification for this service is required."
	for _, v := range list {
		if !Covers(v.Jurisdiction, jurisdiction) {
			if v.Current(c.Now()) {
				e.Reason = "The verified qualification does not cover this jurisdiction."
			}
			continue
		}
		if !v.Current(c.Now()) {
			e.Reason = "The qualification for this service is not current (" + v.State + ")."
			if v.Quarantined {
				e.Reason = "The licence is claimed by more than one account and is under review."
			}
			continue
		}
		if b, err := blocked(v.ID); err != nil || b {
			e.Reason = "The qualification is restricted."
			return e, err
		}
		if e.Insured, err = c.Exists(`credential_proofs WHERE credential_id=$1 AND kind='PROFESSIONAL_INDEMNITY' AND state='VERIFIED' AND expires_at>now()`, v.ID); err != nil {
			return e, err
		}
		if s.RequiresInsurance && !e.Insured {
			e.Reason = "Verified professional indemnity cover is required for this service."
			continue
		}
		e.Eligible, e.Reason, e.CredentialID, e.CredentialVersion, e.Profession, e.LicenceNumber, e.IssuingBody, e.ValidUntil = true, "", &v.ID, v.Version, v.Profession, v.LicenceNumber, v.IssuingBody, v.ExpiresAt
		return e, nil
	}
	return e, nil
}

func (m *Module) eligibility(c *core.C) (Eligibility, error) {
	return Eligible(c, c.P.Account, c.Query("service"), c.Query("jurisdiction"), false)
}

func (m *Module) eligibilityOf(c *core.C) (Eligibility, error) {
	e, err := Eligible(c, c.ID("id"), c.Query("service"), c.Query("jurisdiction"), false)
	e.LicenceNumber = ""
	return e, err
}

// Restriction is a signed decision of an oversight authority.
type Restriction struct {
	ID                ids.ID     `json:"id"`
	Version           int64      `json:"version"`
	Scope             string     `json:"scope"`
	TargetID          ids.ID     `json:"target_id"`
	Effect            string     `json:"effect"`
	ReasonCode        string     `json:"reason_code"`
	Reason            string     `json:"reason"`
	Authority         string     `json:"authority"`
	DecisionReference string     `json:"decision_reference"`
	DecisionVersion   int        `json:"decision_version"`
	ExpiresAt         *time.Time `json:"expires_at"`
	State             string     `json:"state"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// RestrictionInput applies a decision.
type RestrictionInput struct {
	Scope             string     `json:"scope" schema:"required,enum=ACCOUNT|CREDENTIAL|FIRM|LISTING"`
	TargetID          ids.ID     `json:"target_id" schema:"required"`
	Effect            string     `json:"effect" schema:"required,enum=NO_NEW_WORK|NO_SIGNING|UNLISTED|FULL"`
	ReasonCode        string     `json:"reason_code" schema:"required,format=code"`
	Reason            string     `json:"reason" schema:"required,min=5,max=1000"`
	DecisionReference string     `json:"decision_reference" schema:"required,min=5,max=120"`
	DecisionVersion   int        `json:"decision_version" schema:"required,min=1"`
	ExpiresAt         *time.Time `json:"expires_at"`
}

var targets = map[string]string{"ACCOUNT": "domain_accounts", "CREDENTIAL": "credentials", "FIRM": "firms", "LISTING": "offerings"}

func authority(c *core.C) string {
	if c.P.Service == platform.VerificationService {
		return "VERIFICATION"
	}
	return "ADMIN"
}

func (m *Module) restrict(c *core.C, in RestrictionInput) (Restriction, error) {
	if ok, err := c.Exists(targets[in.Scope]+` WHERE id=$1`, in.TargetID); err != nil || !ok {
		return Restriction{}, errors.Join(err, core.Missing("restriction target"))
	}
	r, err := core.Insert(c, "restrictions", Restriction{ID: ids.New(), Scope: in.Scope, TargetID: in.TargetID, Effect: in.Effect, ReasonCode: in.ReasonCode, Reason: in.Reason, Authority: authority(c), DecisionReference: in.DecisionReference, DecisionVersion: in.DecisionVersion, ExpiresAt: in.ExpiresAt, State: "ACTIVE"})
	if err != nil {
		return r, err
	}
	switch {
	case r.Scope == "CREDENTIAL" && r.Effect == "FULL":
		v, err := core.One[Credential](c, "credential", `credentials WHERE id=$1 FOR UPDATE`, r.TargetID)
		if err != nil {
			return r, err
		}
		if v.State == "VERIFIED" {
			if v, err = core.Update[Credential](c, "credentials", v.ID, v.Version, core.Set{"state": "SUSPENDED"}); err != nil {
				return r, err
			}
			if err = errors.Join(mirror(c, v, *v.VerificationID), announce(c, v)); err != nil {
				return r, err
			}
		}
	case r.Scope == "FIRM" && r.Effect == "FULL":
		if _, err = c.Exec(`UPDATE firms SET state='SUSPENDED',version=version+1,updated_at=now() WHERE id=$1 AND state='VERIFIED'`, r.TargetID); err != nil {
			return r, err
		}
	case r.Scope == "ACCOUNT" && (r.Effect == "FULL" || r.Effect == "UNLISTED"):
		if _, err = c.Exec(`UPDATE professional_profiles SET listed=false,version=version+1,updated_at=now() WHERE account_id=$1 AND listed`, r.TargetID); err != nil {
			return r, err
		}
	}
	for _, f := range m.Restricted {
		if err = f(c, r); err != nil {
			return r, err
		}
	}
	return r, m.decided(c, r)
}

func (m *Module) decided(c *core.C, r Restriction) error {
	c.Audit("restriction."+strings.ToLower(r.State), "restriction", r.ID, map[string]any{"scope": r.Scope, "target_id": r.TargetID, "effect": r.Effect, "authority": r.Authority, "decision_reference": r.DecisionReference})
	account := r.TargetID
	switch r.Scope {
	case "CREDENTIAL":
		if _, err := c.Scan([]any{&account}, `SELECT account_id FROM credentials WHERE id=$1`, r.TargetID); err != nil {
			return err
		}
	case "FIRM":
		if _, err := c.Scan([]any{&account}, `SELECT representative_id FROM firms WHERE id=$1`, r.TargetID); err != nil {
			return err
		}
	case "LISTING":
		if _, err := c.Scan([]any{&account}, `SELECT created_by FROM offerings WHERE id=$1`, r.TargetID); err != nil {
			return err
		}
	}
	title := "A restriction was applied"
	if r.State == "LIFTED" {
		title = "A restriction was lifted"
	}
	if err := c.Notify(core.Notice{Kind: "RESTRICTION", Account: account, Title: title, Message: "Open the app to see what changed and how to appeal.", LinkType: "restriction", Link: r.ID, Dedupe: "restriction:" + r.ID.String() + ":" + r.State, Urgent: true}); err != nil {
		return err
	}
	return c.Emit(RestrictionChanged, "restriction", r.ID, map[string]any{"restriction_id": r.ID, "scope": r.Scope, "target_id": r.TargetID, "effect": r.Effect, "state": r.State, "reason_code": r.ReasonCode})
}

// Lift ends a restriction.
type Lift struct {
	DecisionReference string `json:"decision_reference" schema:"required,min=5,max=120"`
	TargetID          ids.ID `json:"target_id" schema:"required"`
	LiftedReference   string `json:"lifted_reference" schema:"required,min=5,max=120"`
}

func (m *Module) lift(c *core.C, in Lift) (Restriction, error) {
	r, err := core.One[Restriction](c, "restriction", `restrictions WHERE decision_reference=$1 AND target_id=$2 AND authority=$3 FOR UPDATE`, in.DecisionReference, in.TargetID, authority(c))
	if err != nil {
		return r, err
	}
	return m.release(c, r, in.LiftedReference)
}

func (m *Module) release(c *core.C, r Restriction, reference string) (Restriction, error) {
	if r.State != "ACTIVE" {
		return r, core.Refuse("INVALID_TRANSITION", "The restriction was already lifted.")
	}
	r, err := core.Update[Restriction](c, "restrictions", r.ID, r.Version, core.Set{"state": "LIFTED", "lifted_reference": reference})
	if err != nil {
		return r, err
	}
	held, err := c.Exists(`restrictions WHERE target_id=$1 AND state='ACTIVE' AND effect='FULL'`, r.TargetID)
	if err != nil {
		return r, err
	}
	if !held && r.Effect == "FULL" {
		switch r.Scope {
		case "CREDENTIAL":
			v, err := core.One[Credential](c, "credential", `credentials WHERE id=$1 FOR UPDATE`, r.TargetID)
			if err != nil {
				return r, err
			}
			if v.State == "SUSPENDED" {
				to := "VERIFIED"
				if v.ExpiresAt == nil || !v.ExpiresAt.After(c.Now()) {
					to = "EXPIRED"
				}
				if v, err = core.Update[Credential](c, "credentials", v.ID, v.Version, core.Set{"state": to}); err != nil {
					return r, err
				}
				if err = errors.Join(mirror(c, v, *v.VerificationID), announce(c, v)); err != nil {
					return r, err
				}
			}
		case "FIRM":
			if _, err = c.Exec(`UPDATE firms SET state='VERIFIED',version=version+1,updated_at=now() WHERE id=$1 AND state='SUSPENDED'`, r.TargetID); err != nil {
				return r, err
			}
		}
	}
	return r, m.decided(c, r)
}

func (m *Module) expireRestrictions(c *core.C) error {
	list, err := core.All[Restriction](c, `restrictions WHERE state='ACTIVE' AND expires_at<=now() ORDER BY expires_at LIMIT 100`)
	for _, r := range list {
		err = errors.Join(err, c.InTx(func() error {
			r, err := core.One[Restriction](c, "restriction", `restrictions WHERE id=$1 FOR UPDATE`, r.ID)
			if err == nil && r.State == "ACTIVE" {
				_, err = m.release(c, r, "EXPIRED:"+r.DecisionReference)
			}
			return err
		}))
	}
	return err
}

// Conflict is a licence claimed by two accounts.
type Conflict struct {
	ID                ids.ID    `json:"id"`
	CredentialID      ids.ID    `json:"credential_id"`
	OtherCredentialID ids.ID    `json:"other_credential_id"`
	Basis             string    `json:"basis"`
	State             string    `json:"state"`
	CreatedAt         time.Time `json:"created_at"`
}

// Resolution is the evidenced decision on a conflict.
type Resolution struct {
	Decision          string `json:"decision" schema:"required,enum=UPHELD|CLEARED"`
	DecisionReference string `json:"decision_reference" schema:"required,min=5,max=120"`
}

func (m *Module) resolve(c *core.C, in Resolution) (Conflict, error) {
	v, err := core.One[Conflict](c, "conflict", `credential_conflicts WHERE id=$1 AND state='OPEN' FOR UPDATE`, c.ID("id"))
	if err != nil {
		return v, err
	}
	if _, err = c.Exec(`UPDATE credential_conflicts SET state=$2,decision_reference=$3,resolved_at=now() WHERE id=$1`, v.ID, in.Decision, in.DecisionReference); err != nil {
		return v, err
	}
	v.State = in.Decision
	x, err := core.One[Credential](c, "credential", `credentials WHERE id=$1 FOR UPDATE`, v.CredentialID)
	if err != nil {
		return v, err
	}
	set := core.Set{}
	if in.Decision == "CLEARED" {
		open, err := c.Exists(`credential_conflicts WHERE credential_id=$1 AND state='OPEN'`, x.ID)
		if err != nil {
			return v, err
		}
		set["quarantined"] = open
	} else if x.State == "VERIFIED" || x.State == "EXPIRED" || x.State == "SUSPENDED" {
		set["state"] = "REVOKED"
	}
	if x, err = core.Update[Credential](c, "credentials", x.ID, x.Version, set); err != nil {
		return v, err
	}
	if x.State == "REVOKED" {
		if err = errors.Join(mirror(c, x, *x.VerificationID), m.lapse(c, x, "LICENCE_CONFLICT_UPHELD")); err != nil {
			return v, err
		}
	}
	c.Audit("credential.conflict_resolved", "credential", x.ID, map[string]any{"decision": in.Decision, "decision_reference": in.DecisionReference})
	return v, announce(c, x)
}

// ServiceInput publishes a catalogue version; earlier versions stay.
type ServiceInput struct {
	Code              string     `json:"code" schema:"required,format=code"`
	Name              string     `json:"name" schema:"required,min=3,max=120"`
	Professions       []string   `json:"professions" schema:"required,format=code,items=30"`
	Regulated         *bool      `json:"regulated" schema:"required"`
	Independent       bool       `json:"independent"`
	RequiresInsurance bool       `json:"requires_insurance"`
	CaseKind          *string    `json:"case_kind" schema:"enum=LEGAL|TITLE|SURVEY|VALUATION|INSPECTION|COST|MONITORING|ASSESSMENT|DESIGN|PLANNING"`
	Jurisdictions     []string   `json:"jurisdictions" schema:"format=region,items=100"`
	Active            *bool      `json:"active" schema:"required"`
	EffectiveFrom     *time.Time `json:"effective_from"`
	ChangedBy         string     `json:"changed_by" schema:"required,min=3,max=120"`
	Reason            string     `json:"reason" schema:"required,min=5,max=500"`
}

func (m *Module) publishService(c *core.C, in ServiceInput) (ServiceType, error) {
	known := 0
	if _, err := c.Scan([]any{&known}, `SELECT count(*)::int FROM current_professions WHERE code=ANY($1) AND active`, in.Professions); err != nil || known != len(in.Professions) {
		return ServiceType{}, errors.Join(err, core.Bad("UNKNOWN_PROFESSION", "Every profession must exist in the catalogue, once."))
	}
	from := c.Now()
	if in.EffectiveFrom != nil && in.EffectiveFrom.After(from) {
		from = *in.EffectiveFrom
	}
	if _, err := c.Exec(`SELECT pg_advisory_xact_lock(hashtext('service_catalogue'))`); err != nil {
		return ServiceType{}, err
	}
	next := 1
	if _, err := c.Scan([]any{&next}, `SELECT coalesce(max(version),0)+1 FROM service_catalogue WHERE code=$1`, in.Code); err != nil {
		return ServiceType{}, err
	}
	if _, err := c.Exec(`INSERT INTO service_catalogue(code,version,name,professions,regulated,independent,requires_insurance,case_kind,active,jurisdictions,effective_from,changed_by,reason) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		in.Code, next, in.Name, in.Professions, *in.Regulated, in.Independent, in.RequiresInsurance, in.CaseKind, *in.Active, append([]string{}, in.Jurisdictions...), from, in.ChangedBy, in.Reason); err != nil {
		return ServiceType{}, err
	}
	c.Audit("catalogue.service_published", "service_type", ids.New(), map[string]any{"code": in.Code, "version": next, "changed_by": in.ChangedBy, "reason": in.Reason})
	return core.One[ServiceType](c, "service", `service_catalogue WHERE code=$1 AND version=$2`, in.Code, next)
}
