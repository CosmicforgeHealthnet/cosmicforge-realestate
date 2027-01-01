// Package reports issues signed professional reports. A report is frozen to
// exact bytes before review; every signer signs the digest of its manifest,
// which names the content, every attachment, the scope and the author. A
// correction is a new revision; signed bytes never change.
package reports

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/credentials"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/evidence"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/workspaces"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Changed announces signed, replaced, withdrawn and expired reports. It
// carries no findings: a source reads those back with its own authority.
var Changed = core.Event("professional.report.changed.v1", "report", map[string]any{"report_id": core.UUID, "series_id": core.UUID, "revision": core.Int, "previous_id": core.NUUID, "mandate_id": core.UUID, "workspace_id": core.UUID, "kind": core.Str, "state": core.Str, "current": core.Bool, "manifest_digest": core.Str, "property_ref": core.NUUID, "party_domain": core.Str, "party_id": core.NUUID, "party_org": core.NUUID, "origin_type": core.Str, "origin_id": core.UUID})

func init() {
	core.Machine("reports", "DRAFT>REVIEW,DRAFT>WITHDRAWN,REVIEW>DRAFT,REVIEW>FINAL,FINAL>DRAFT,FINAL>SIGNED,SIGNED>SUPERSEDED,SIGNED>WITHDRAWN,SIGNED>QUARANTINED,QUARANTINED>SIGNED,QUARANTINED>WITHDRAWN")
}

// Module issues reports. The hooks connect specialist case files.
type Module struct {
	Signer *Signer
	// Snapshot returns the case content that a report freezes, and refuses
	// while the case is not ready for a conclusion.
	Snapshot func(c *core.C, mandate engagements.Mandate, id ids.ID, kind string, disciplines []string) (content any, outcome string, blocking bool, err error)
	// Signed runs in the transaction that completes the signatures.
	Signed []func(c *core.C, r Report, v engagements.Mandate) error
	// Ended runs when a signed report is superseded, withdrawn or locked.
	Ended []func(c *core.C, r Report, v engagements.Mandate) error
}

// Kinds are the report types.
const Kinds = "LEGAL_OPINION|TITLE_REPORT|SURVEY_REPORT|VALUATION_REPORT|INSPECTION_REPORT|COST_REPORT|COST_CERTIFICATE|MONITORING_REPORT|STAGE_CERTIFICATE|ASSESSMENT_REPORT|DESIGN_RELEASE|CALCULATION_PACKAGE|PLANNING_REPORT|HANDOVER_REPORT|GENERAL_REPORT"

// Finding is one conclusion with its evidence.
type Finding struct {
	Title          string   `json:"title" schema:"required,min=3,max=200"`
	Detail         string   `json:"detail" schema:"required,min=3,max=5000"`
	Severity       string   `json:"severity" schema:"required,enum=INFO|LOW|MEDIUM|HIGH|CRITICAL"`
	Recommendation string   `json:"recommendation" schema:"max=3000"`
	EvidenceIDs    []ids.ID `json:"evidence_ids" schema:"items=50"`
}

// Body is the report envelope every discipline shares.
type Body struct {
	Summary      string    `json:"summary" schema:"required,min=10,max=5000"`
	PlainSummary string    `json:"plain_summary" schema:"max=3000"`
	Methodology  string    `json:"methodology" schema:"required,min=5,max=10000"`
	Assumptions  []string  `json:"assumptions" schema:"max=1000,items=100"`
	Findings     []Finding `json:"findings" schema:"items=300"`
	Conclusion   string    `json:"conclusion" schema:"required,min=5,max=10000"`
	Limitations  string    `json:"limitations" schema:"required,min=5,max=5000"`
	Reliance     string    `json:"reliance" schema:"required,min=5,max=3000"`
	Attachments  []ids.ID  `json:"attachments" schema:"items=200"`
}

// Slot is one required signature.
type Slot struct {
	AccountID  ids.ID `json:"account_id" schema:"required"`
	Discipline string `json:"discipline" schema:"required,format=code"`
	Section    string `json:"section" schema:"max=200"`
}

// Input drafts a report.
type Input struct {
	Version    int64     `json:"version" schema:"min=0"`
	Kind       string    `json:"kind" schema:"required,enum=LEGAL_OPINION|TITLE_REPORT|SURVEY_REPORT|VALUATION_REPORT|INSPECTION_REPORT|COST_REPORT|COST_CERTIFICATE|MONITORING_REPORT|STAGE_CERTIFICATE|ASSESSMENT_REPORT|DESIGN_RELEASE|CALCULATION_PACKAGE|PLANNING_REPORT|HANDOVER_REPORT|GENERAL_REPORT"`
	Title      string    `json:"title" schema:"required,min=5,max=200"`
	Language   string    `json:"language" schema:"required,format=language"`
	CaseID     *ids.ID   `json:"case_id"`
	Body       Body      `json:"body" schema:"required"`
	Signers    []Slot    `json:"signers" schema:"items=20"`
	ValidUntil core.Date `json:"valid_until" schema:"format=date"`
}

// Report is one revision.
type Report struct {
	core.Base
	MandateID      ids.ID     `json:"mandate_id"`
	SeriesID       ids.ID     `json:"series_id"`
	Revision       int        `json:"revision"`
	PreviousID     *ids.ID    `json:"previous_id"`
	ChangeReason   string     `json:"change_reason"`
	CaseID         *ids.ID    `json:"case_id"`
	Kind           string     `json:"kind"`
	Title          string     `json:"title"`
	Language       string     `json:"language"`
	Body           Body       `json:"body"`
	Signers        []Slot     `json:"signers"`
	ValidUntil     *time.Time `json:"valid_until"`
	PropertyRef    *ids.ID    `json:"property_ref"`
	Content        string     `json:"content"`
	Manifest       string     `json:"manifest"`
	ManifestDigest string     `json:"manifest_digest"`
	Outcome        string     `json:"outcome"`
	Blocking       bool       `json:"blocking"`
	FrozenAt       *time.Time `json:"frozen_at"`
	SignedAt       *time.Time `json:"signed_at"`
	DeliveredAt    *time.Time `json:"delivered_at"`
	AcknowledgedAt *time.Time `json:"acknowledged_at"`
	AcknowledgedBy string     `json:"acknowledged_by"`
	EndReason      string     `json:"end_reason"`
	AuthorID       ids.ID     `json:"author_id"`
	ExpiryNotified bool       `json:"expiry_notified"`
}

// Current reports whether others may still rely on r.
func (r Report) Current(now time.Time) bool {
	return r.State == "SIGNED" && (r.ValidUntil == nil || r.ValidUntil.AddDate(0, 0, 1).After(now))
}

// Row is a report in a list, without its content.
type Row struct {
	core.Base
	MandateID      ids.ID     `json:"mandate_id"`
	SeriesID       ids.ID     `json:"series_id"`
	Revision       int        `json:"revision"`
	Kind           string     `json:"kind"`
	Title          string     `json:"title"`
	ManifestDigest string     `json:"manifest_digest"`
	ValidUntil     *time.Time `json:"valid_until"`
	SignedAt       *time.Time `json:"signed_at"`
	DeliveredAt    *time.Time `json:"delivered_at"`
	AuthorID       ids.ID     `json:"author_id"`
}

// Signature is one signer's statement about the manifest.
type Signature struct {
	ID                ids.ID    `json:"id"`
	ReportID          ids.ID    `json:"report_id"`
	AccountID         ids.ID    `json:"account_id"`
	Discipline        string    `json:"discipline"`
	Kind              string    `json:"kind"`
	ManifestDigest    string    `json:"manifest_digest"`
	Statement         string    `json:"statement"`
	Algorithm         string    `json:"algorithm"`
	KeyID             string    `json:"key_id"`
	Signature         string    `json:"signature"`
	CredentialID      *ids.ID   `json:"credential_id"`
	CredentialVersion int64     `json:"credential_version"`
	CreatedAt         time.Time `json:"created_at"`
}

// Review is a reviewer's or client's remark on frozen bytes.
type Review struct {
	ID             ids.ID    `json:"id"`
	ReportID       ids.ID    `json:"report_id"`
	Side           string    `json:"side"`
	Author         string    `json:"author"`
	Outcome        string    `json:"outcome"`
	Notes          string    `json:"notes"`
	ManifestDigest string    `json:"manifest_digest"`
	CreatedAt      time.Time `json:"created_at"`
}

// Integrity is the outcome of recomputing everything.
type Integrity struct {
	ContentIntact    bool   `json:"content_intact"`
	ManifestIntact   bool   `json:"manifest_intact"`
	SignaturesValid  bool   `json:"signatures_valid"`
	SignatureClass   string `json:"signature_class"`
	LegalEquivalence string `json:"legal_equivalence"`
	Current          bool   `json:"current"`
}

// Detail is a report with its proof.
type Detail struct {
	Report
	Signatures []Signature `json:"signatures"`
	Reviews    []Review    `json:"reviews"`
	Integrity  *Integrity  `json:"integrity"`
}

func (m *Module) draft(c *core.C, in Input) (Report, error) {
	v, err := engagements.Active(c, c.ID("id"), false)
	if err != nil {
		return Report{}, err
	}
	if _, err = engagements.MemberOf(c, v.ID, c.P.Account); err != nil {
		return Report{}, err
	}
	r := Report{Base: c.New("DRAFT"), MandateID: v.ID, Revision: 1, AuthorID: c.P.Account, PropertyRef: v.PropertyRef}
	r.SeriesID = r.ID
	if r, err = m.fill(c, v, r, in); err != nil {
		return r, err
	}
	r, err = core.Insert(c, "reports", r)
	c.Audit("report.drafted", "report", r.ID, map[string]any{"kind": r.Kind})
	return r, err
}

func (m *Module) fill(c *core.C, v engagements.Mandate, r Report, in Input) (Report, error) {
	r.CaseID, r.Kind, r.Title, r.Language, r.Body, r.ValidUntil, r.Signers = in.CaseID, in.Kind, in.Title, in.Language, in.Body, core.Day(in.ValidUntil), in.Signers
	if len(r.Signers) == 0 {
		r.Signers = []Slot{{AccountID: v.LeadID, Discipline: v.Service}}
	}
	if r.ValidUntil != nil && r.ValidUntil.Before(c.Now()) {
		return r, core.Bad("INVALID_VALIDITY", "The validity date must be in the future.")
	}
	seen := map[Slot]bool{}
	for _, s := range r.Signers {
		s.Section = ""
		if seen[s] {
			return r, core.Bad("DUPLICATE_SIGNER", "Each person signs once for a discipline.")
		}
		seen[s] = true
		if _, err := engagements.MemberOf(c, v.ID, s.AccountID); err != nil {
			return r, core.Bad("UNKNOWN_SIGNER", "Every signer must be on this mandate.")
		}
	}
	if in.CaseID != nil && m.Snapshot == nil {
		return r, core.Missing("case")
	}
	return r, nil
}

func (m *Module) load(c *core.C, lock bool) (Report, engagements.Mandate, error) {
	q := `reports WHERE id=$1 AND workspace_id=$2`
	if lock {
		q += " FOR UPDATE"
	}
	r, err := core.One[Report](c, "report", q, c.ID("id"), c.P.Workspace)
	if err != nil {
		return r, engagements.Mandate{}, err
	}
	v, err := engagements.Working(c, r.MandateID, false)
	if err != nil {
		return Report{}, v, core.Missing("report")
	}
	return r, v, nil
}

func (m *Module) edit(c *core.C, in Input) (Report, error) {
	r, v, err := m.load(c, true)
	if err != nil {
		return r, err
	}
	if r.State != "DRAFT" {
		return r, core.Refuse("REPORT_FROZEN", "Only a draft can be edited.")
	}
	if _, err = engagements.Active(c, v.ID, false); err != nil {
		return r, err
	}
	if r, err = m.fill(c, v, r, in); err != nil {
		return r, err
	}
	return core.Update[Report](c, "reports", r.ID, in.Version, core.Set{"case_id": r.CaseID, "kind": r.Kind, "title": r.Title, "language": r.Language, "body": r.Body, "signers": r.Signers, "valid_until": r.ValidUntil})
}

// AddFinding puts a finding that a professional accepted into a draft.
func AddFinding(c *core.C, id, mandate ids.ID, f Finding) error {
	r, err := core.Lock[Report](c, "reports", "report", id)
	if err != nil {
		return err
	}
	if r.MandateID != mandate || r.State != "DRAFT" {
		return core.Refuse("REPORT_FROZEN", "Only a draft of the same mandate can be edited.")
	}
	if len(r.Body.Findings) >= 300 {
		return core.Refuse("REPORT_FULL", "The report holds the most findings it can.")
	}
	r.Body.Findings = append(r.Body.Findings, f)
	if _, err = files(c, r); err != nil {
		return err
	}
	_, err = core.Update[Report](c, "reports", r.ID, r.Version, core.Set{"body": r.Body})
	return err
}

// attachment binds a file by digest and by the evidence version it was.
type attachment struct {
	EvidenceID ids.ID `json:"evidence_id"`
	Revision   int    `json:"revision"`
	MediaID    ids.ID `json:"media_id"`
	Label      string `json:"label"`
	Category   string `json:"category"`
	SHA256     string `json:"sha256"`
	MIME       string `json:"mime_type"`
	Size       int64  `json:"size_bytes"`
	Provenance string `json:"provenance"`
}

func files(c *core.C, r Report) ([]attachment, error) {
	want := slices.Clone(r.Body.Attachments)
	for _, f := range r.Body.Findings {
		want = append(want, f.EvidenceIDs...)
	}
	out := []attachment{}
	seen := map[ids.ID]bool{}
	for _, id := range want {
		if seen[id] {
			continue
		}
		seen[id] = true
		i, err := core.One[evidence.Item](c, "evidence", `evidence_items WHERE id=$1 AND mandate_id=$2`, id, r.MandateID)
		if err != nil {
			return nil, core.Bad("EVIDENCE_NOT_FOUND", "A cited document does not belong to this mandate.")
		}
		if i.State != "PROVIDED" && i.State != "ACCEPTED" {
			return nil, core.Refuse("EVIDENCE_NOT_USABLE", "The document “"+i.Label+"” is "+i.State+".")
		}
		if i.Confidentiality == "SEALED" {
			return nil, core.Refuse("EVIDENCE_SEALED", "A sealed document cannot be attached to a report.")
		}
		out = append(out, attachment{EvidenceID: i.ID, Revision: i.Revision, MediaID: *i.MediaID, Label: i.Label, Category: i.Category, SHA256: i.SHA256, MIME: i.MIME, Size: i.SizeBytes, Provenance: i.Provenance})
	}
	return out, nil
}

// checkFiles re-reads every cited file at Media before the bytes are frozen
// or signed.
func (m *Module) checkFiles(c *core.C, _ core.None) (core.None, error) {
	r, _, err := m.load(c, false)
	if err != nil {
		return core.None{}, err
	}
	return core.None{}, m.unchanged(c, r)
}

func (m *Module) unchanged(c *core.C, r Report) error {
	list, err := files(c, r)
	if r.Manifest != "" { // the frozen list, not the room's present state
		var man struct {
			Attachments []attachment `json:"attachments"`
		}
		if err = json.Unmarshal([]byte(r.Manifest), &man); err == nil {
			list = man.Attachments
		}
	}
	for _, a := range list {
		if err == nil {
			err = c.Unchanged(a.MediaID, a.SHA256)
		}
	}
	return err
}

// submit freezes the draft to exact bytes.
func (m *Module) submit(c *core.C, _, _ core.None) (Report, error) {
	r, v, err := m.load(c, true)
	if err != nil {
		return r, err
	}
	if _, err = engagements.Active(c, v.ID, false); err != nil {
		return r, err
	}
	var snapshot any
	outcome, blocking := "", true
	signing := make([]string, 0, len(r.Signers))
	for _, s := range r.Signers {
		signing = append(signing, s.Discipline)
	}
	if r.CaseID != nil {
		if snapshot, outcome, blocking, err = m.Snapshot(c, v, *r.CaseID, r.Kind, signing); err != nil {
			return r, err
		}
	}
	list, err := files(c, r)
	if err != nil {
		return r, err
	}
	now := c.Now()
	content, err := canonical(map[string]any{"title": r.Title, "kind": r.Kind, "language": r.Language, "body": r.Body, "case": snapshot, "outcome": outcome, "blocking": blocking, "valid_until": r.ValidUntil,
		"mandate": map[string]any{"id": v.ID, "service": v.Service, "jurisdiction": v.Jurisdiction, "title": v.Title, "property_ref": v.PropertyRef, "property_label": v.PropertyLabel, "project_ref": v.ProjectRef, "sale_ref": v.SaleRef, "terms_digest": v.TermsDigest, "origin_type": v.OriginType, "origin_id": v.OriginID}})
	if err != nil {
		return r, err
	}
	manifest, err := canonical(map[string]any{"format": "cosmicforge.professional-report/1", "report_id": r.ID, "series_id": r.SeriesID, "revision": r.Revision, "previous_id": r.PreviousID, "content_sha256": hash(content), "attachments": list, "signers": r.Signers, "author_id": r.AuthorID, "workspace_id": r.WorkspaceID, "mandate_id": v.ID, "terms_digest": v.TermsDigest, "frozen_at": now.UTC().Format(time.RFC3339Nano)})
	if err != nil {
		return r, err
	}
	r, err = core.Transition[Report](c, "reports", r.Base, "REVIEW", core.Set{"content": content, "manifest": manifest, "manifest_digest": hash(manifest), "frozen_at": now, "outcome": outcome, "blocking": blocking})
	c.Audit("report.frozen", "report", r.ID, map[string]any{"manifest_digest": r.ManifestDigest, "attachments": len(list)})
	return r, err
}

// ReviewInput records a reviewer's decision about frozen bytes.
type ReviewInput struct {
	Outcome        string `json:"outcome" schema:"required,enum=APPROVED|CHANGES"`
	Notes          string `json:"notes" schema:"required,min=3,max=5000"`
	ManifestDigest string `json:"manifest_digest" schema:"required,min=64,max=64"`
}

func note(c *core.C, r Report, side, author, outcome, notes string) error {
	_, err := core.Insert(c, "report_reviews", Review{ID: ids.New(), ReportID: r.ID, Side: side, Author: author, Outcome: outcome, Notes: notes, ManifestDigest: r.ManifestDigest})
	return err
}

func (m *Module) review(c *core.C, in ReviewInput) (Report, error) {
	r, _, err := m.load(c, true)
	if err != nil {
		return r, err
	}
	if in.ManifestDigest != r.ManifestDigest || r.State != "REVIEW" {
		return r, core.Refuse("REPORT_CHANGED", "This is not the version under review.")
	}
	// In a firm a second person reads the report. A solo professional has
	// nobody else and confirms their own reading.
	if in.Outcome == "APPROVED" && c.P.Kind == "FIRM" && r.AuthorID == c.P.Account {
		other, err := c.Exists(`mandate_members WHERE mandate_id=$1 AND account_id<>$2 AND active AND role IN ('LEAD','MEMBER','REVIEWER')`, r.MandateID, c.P.Account)
		if err != nil {
			return r, err
		}
		if other {
			return r, core.Denied("SECOND_READER_REQUIRED", "A colleague on this mandate reviews your report.")
		}
	}
	if err = note(c, r, "REVIEWER", c.P.Account.String(), in.Outcome, in.Notes); err != nil {
		return r, err
	}
	to := "FINAL"
	if in.Outcome == "CHANGES" {
		to = "DRAFT"
	}
	r, err = core.Transition[Report](c, "reports", r.Base, to, nil)
	c.Audit("report.reviewed", "report", r.ID, map[string]any{"outcome": in.Outcome, "manifest_digest": r.ManifestDigest})
	for _, s := range r.Signers {
		if err == nil && to == "FINAL" {
			err = c.Notify(core.Notice{Kind: "REPORT", Account: s.AccountID, Workspace: r.WorkspaceID, Title: "A report is ready for your signature", Message: "Open the app to read and sign it.", LinkType: "report", Link: r.ID, Dedupe: "sign:" + r.ID.String() + ":" + r.ManifestDigest + ":" + s.AccountID.String()})
		}
	}
	return r, err
}

func (m *Module) reopen(c *core.C, _ core.None) (Report, error) {
	r, _, err := m.load(c, true)
	if err != nil {
		return r, err
	}
	if signed, err := c.Exists(`report_signatures WHERE report_id=$1`, r.ID); err != nil || signed {
		return r, errors.Join(err, core.Refuse("ALREADY_SIGNED", "Someone signed this version. Finish it and issue a correction."))
	}
	return core.Transition[Report](c, "reports", r.Base, "DRAFT", nil)
}

// SignInput names the exact bytes being signed.
type SignInput struct {
	ManifestDigest string `json:"manifest_digest" schema:"required,min=64,max=64"`
	Discipline     string `json:"discipline" schema:"required,format=code"`
}

func (m *Module) presign(c *core.C, _ SignInput) (core.None, error) {
	if m.Signer == nil {
		return core.None{}, core.Unavailable("The report signing key")
	}
	return m.checkFiles(c, core.None{})
}

// sign adds the signer's own signature. Everything the signature claims is
// checked inside this transaction.
func (m *Module) sign(c *core.C, in SignInput, _ core.None) (Detail, error) {
	r, v, err := m.load(c, true)
	if err != nil {
		return Detail{}, err
	}
	if r.State != "FINAL" {
		return Detail{}, apperrors.InvalidStateTransition(r.State, "SIGNED")
	}
	if in.ManifestDigest != r.ManifestDigest {
		return Detail{}, core.Refuse("REPORT_CHANGED", "This is not the version you read.")
	}
	if g := m.integrity(c, r, nil); !g.ContentIntact || !g.ManifestIntact {
		return Detail{}, core.Refuse("REPORT_TAMPERED", "The stored report does not match its digest.")
	}
	if !slices.ContainsFunc(r.Signers, func(s Slot) bool { return s.AccountID == c.P.Account && s.Discipline == in.Discipline }) {
		return Detail{}, core.Denied("NOT_A_SIGNER", "You are not a signer of this report for that discipline.")
	}
	if _, err = engagements.Active(c, v.ID, false); err != nil {
		return Detail{}, err
	}
	if _, err = engagements.MemberOf(c, v.ID, c.P.Account); err != nil {
		return Detail{}, err
	}
	if err = workspaces.Verified(c); err != nil {
		return Detail{}, err
	}
	e, err := credentials.Eligible(c, c.P.Account, in.Discipline, v.Jurisdiction, true)
	if err = errors.Join(err, e.Err()); err != nil {
		return Detail{}, err
	}
	if err = engagements.Independence(c, v, c.P.Account); err != nil {
		return Detail{}, err
	}
	now := c.Now()
	statement, err := canonical(map[string]any{"format": "cosmicforge.professional-signature/1", "kind": "PLATFORM_INTEGRITY", "manifest_sha256": r.ManifestDigest, "report_id": r.ID, "signer_id": c.P.Account, "signer_name": c.P.Name, "discipline": in.Discipline, "signed_at": now.UTC().Format(time.RFC3339Nano), "key_id": m.Signer.ID, "authentication": c.P.StepMethod,
		"credential": map[string]any{"id": e.CredentialID, "version": e.CredentialVersion, "profession": e.Profession, "licence_number": e.LicenceNumber, "issuing_body": e.IssuingBody, "valid_until": e.ValidUntil, "insured": e.Insured, "jurisdiction": v.Jurisdiction}})
	if err != nil {
		return Detail{}, err
	}
	if err = m.Signer.register(c); err != nil {
		return Detail{}, err
	}
	if _, err = core.Insert(c, "report_signatures", Signature{ID: ids.New(), ReportID: r.ID, AccountID: c.P.Account, Discipline: in.Discipline, Kind: "PLATFORM_INTEGRITY", ManifestDigest: r.ManifestDigest, Statement: statement, Algorithm: "Ed25519", KeyID: m.Signer.ID, Signature: m.Signer.sign(statement), CredentialID: e.CredentialID, CredentialVersion: e.CredentialVersion}); err != nil {
		return Detail{}, err
	}
	c.Audit("report.signed", "report", r.ID, map[string]any{"manifest_digest": r.ManifestDigest, "discipline": in.Discipline, "credential_id": e.CredentialID, "credential_version": e.CredentialVersion})
	var n int
	if _, err = c.Scan([]any{&n}, `SELECT count(*) FROM report_signatures WHERE report_id=$1`, r.ID); err != nil {
		return Detail{}, err
	}
	if n == len(r.Signers) {
		if r.PreviousID != nil {
			if err = m.supersede(c, r, v); err != nil {
				return Detail{}, err
			}
		}
		if r, err = core.Transition[Report](c, "reports", r.Base, "SIGNED", core.Set{"signed_at": now}); err != nil {
			return Detail{}, err
		}
		for _, f := range m.Signed {
			if err = f(c, r, v); err != nil {
				return Detail{}, err
			}
		}
		if err = changed(c, r, v); err != nil {
			return Detail{}, err
		}
	}
	return m.detail(c, r)
}

func (m *Module) supersede(c *core.C, r Report, v engagements.Mandate) error {
	old, err := core.One[Report](c, "report", `reports WHERE id=$1 FOR UPDATE`, r.PreviousID)
	if err != nil || old.State != "SIGNED" {
		return err
	}
	if old, err = core.Transition[Report](c, "reports", old.Base, "SUPERSEDED", core.Set{"end_reason": r.ChangeReason}); err != nil {
		return err
	}
	return m.ended(c, old, v)
}

func (m *Module) ended(c *core.C, r Report, v engagements.Mandate) error {
	for _, f := range m.Ended {
		if err := f(c, r, v); err != nil {
			return err
		}
	}
	if err := changed(c, r, v); err != nil {
		return err
	}
	if r.DeliveredAt == nil {
		return nil
	}
	return engagements.TellClient(c, v.ClientID, "A report you received can no longer be relied on", "report", r.ID, "report-ended:"+r.ID.String()+":"+strconv.FormatInt(r.Version, 10))
}

func changed(c *core.C, r Report, v engagements.Mandate) error {
	return c.Emit(Changed, "report", r.ID, map[string]any{"report_id": r.ID, "series_id": r.SeriesID, "revision": r.Revision, "previous_id": r.PreviousID, "mandate_id": r.MandateID, "workspace_id": r.WorkspaceID, "kind": r.Kind, "state": r.State, "current": r.Current(c.Now()), "manifest_digest": r.ManifestDigest, "property_ref": r.PropertyRef, "party_domain": v.PartyDomain, "party_id": v.PartyID, "party_org": v.PartyOrg, "origin_type": v.OriginType, "origin_id": v.OriginID})
}

// integrity recomputes digests and signatures from the stored bytes.
func (m *Module) integrity(c *core.C, r Report, sigs []Signature) Integrity {
	g := Integrity{SignatureClass: "PLATFORM_INTEGRITY", LegalEquivalence: "NOT_CLAIMED", Current: r.Current(c.Now())}
	var man struct {
		Content string `json:"content_sha256"`
		Report  ids.ID `json:"report_id"`
	}
	g.ManifestIntact = r.Manifest != "" && hash(r.Manifest) == r.ManifestDigest && json.Unmarshal([]byte(r.Manifest), &man) == nil && man.Report == r.ID
	g.ContentIntact = g.ManifestIntact && hash(r.Content) == man.Content
	g.SignaturesValid = len(sigs) > 0 && len(sigs) == len(r.Signers)
	for _, s := range sigs {
		var public string
		found, err := c.Scan([]any{&public}, `SELECT public_key FROM signing_keys WHERE id=$1`, s.KeyID)
		var st struct {
			Manifest string `json:"manifest_sha256"`
			Report   ids.ID `json:"report_id"`
			Signer   ids.ID `json:"signer_id"`
		}
		ok := err == nil && found && Verify(public, s.Statement, s.Signature) && json.Unmarshal([]byte(s.Statement), &st) == nil && st.Manifest == r.ManifestDigest && st.Report == r.ID && st.Signer == s.AccountID
		g.SignaturesValid = g.SignaturesValid && ok
	}
	return g
}

func (m *Module) detail(c *core.C, r Report) (Detail, error) {
	d := Detail{Report: r}
	var err error
	if d.Signatures, err = core.All[Signature](c, `report_signatures WHERE report_id=$1 ORDER BY id`, r.ID); err != nil {
		return d, err
	}
	if d.Reviews, err = core.All[Review](c, `report_reviews WHERE report_id=$1 ORDER BY id LIMIT 200`, r.ID); err != nil {
		return d, err
	}
	if r.Manifest != "" {
		g := m.integrity(c, r, d.Signatures)
		d.Integrity = &g
	}
	return d, nil
}

func (m *Module) deliver(c *core.C, _ core.None) (Report, error) {
	r, v, err := m.load(c, true)
	if err != nil {
		return r, err
	}
	if !r.Current(c.Now()) {
		return r, core.Refuse("REPORT_NOT_CURRENT", "Only a current signed report can be delivered.")
	}
	if r.DeliveredAt != nil {
		return r, core.Refuse("ALREADY_DELIVERED", "The client already has this report.")
	}
	if r, err = core.Update[Report](c, "reports", r.ID, r.Version, core.Set{"delivered_at": c.Now()}); err != nil {
		return r, err
	}
	c.Audit("report.delivered", "report", r.ID, map[string]any{"manifest_digest": r.ManifestDigest})
	return r, engagements.TellClient(c, v.ClientID, "A signed report is ready for you", "report", r.ID, "report:"+r.ID.String())
}

// Correction starts a new revision.
type Correction struct {
	Reason string `json:"reason" schema:"required,min=5,max=1000"`
}

func (m *Module) correct(c *core.C, in Correction) (Report, error) {
	r, v, err := m.load(c, true)
	if err != nil {
		return r, err
	}
	if r.State != "SIGNED" && r.State != "WITHDRAWN" {
		return r, core.Refuse("NOT_SIGNED", "Only a signed or withdrawn report gets a correction.")
	}
	if _, err = engagements.Active(c, v.ID, false); err != nil {
		return r, err
	}
	n := Report{Base: c.New("DRAFT"), MandateID: r.MandateID, SeriesID: r.SeriesID, PreviousID: &r.ID, ChangeReason: in.Reason, CaseID: r.CaseID, Kind: r.Kind, Title: r.Title, Language: r.Language, Body: r.Body, Signers: r.Signers, ValidUntil: r.ValidUntil, PropertyRef: r.PropertyRef, AuthorID: c.P.Account}
	if _, err = c.Scan([]any{&n.Revision}, `SELECT max(revision)+1 FROM reports WHERE series_id=$1`, r.SeriesID); err != nil {
		return n, err
	}
	n, err = core.Insert(c, "reports", n)
	c.Audit("report.correction_started", "report", n.ID, map[string]any{"previous_id": r.ID, "reason": in.Reason})
	return n, err
}

func (m *Module) withdraw(c *core.C, in Correction) (Report, error) {
	r, v, err := m.load(c, true)
	if err != nil {
		return r, err
	}
	if !slices.ContainsFunc(r.Signers, func(s Slot) bool { return s.AccountID == c.P.Account }) && r.AuthorID != c.P.Account {
		return r, core.Denied("NOT_A_SIGNER", "A signer or the author withdraws the report.")
	}
	was := r.State
	if r, err = core.Transition[Report](c, "reports", r.Base, "WITHDRAWN", core.Set{"end_reason": in.Reason}); err != nil {
		return r, err
	}
	c.Audit("report.withdrawn", "report", r.ID, map[string]any{"reason": in.Reason})
	if was == "DRAFT" {
		return r, nil
	}
	return r, m.ended(c, r, v)
}

// ForParty loads a delivered report of the client, whatever its state: a
// withdrawn report must stay visible as withdrawn.
func ForParty(c *core.C, p engagements.Party, id ids.ID, lock bool) (Report, engagements.Mandate, error) {
	q := `reports WHERE id=$1 AND delivered_at IS NOT NULL`
	if lock {
		q += " FOR UPDATE"
	}
	r, err := core.One[Report](c, "report", q, id)
	if err != nil {
		return r, engagements.Mandate{}, err
	}
	v, err := engagements.ForParty(c, p, r.MandateID, false)
	if err != nil {
		return Report{}, v, core.Missing("report")
	}
	return r, v, nil
}

func (m *Module) partyRead(c *core.C, p engagements.Party) (Detail, error) {
	r, v, err := ForParty(c, p, c.ID("id"), false)
	if err != nil {
		return Detail{}, err
	}
	if _, err = evidence.Log(c, r.WorkspaceID, &v.ID, "REPORT", r.ID, p.Name(), "READ", "client", "", true); err != nil {
		return Detail{}, err
	}
	d, err := m.detail(c, r)
	d.Reviews = slices.DeleteFunc(d.Reviews, func(x Review) bool { return x.Side != "CLIENT" })
	return d, err
}

// Shared shows a report to somebody the caller already authorised. The
// readers' remarks stay out of it.
func (m *Module) Shared(c *core.C, id ids.ID, reader, purpose string) (Detail, error) {
	r, err := core.One[Report](c, "report", `reports WHERE id=$1 AND delivered_at IS NOT NULL`, id)
	if err != nil {
		return Detail{}, err
	}
	if _, err = evidence.Log(c, r.WorkspaceID, &r.MandateID, "REPORT", r.ID, reader, "READ", purpose, "", true); err != nil {
		return Detail{}, err
	}
	d, err := m.detail(c, r)
	d.Reviews = []Review{}
	return d, err
}

// prior shows a report that the client handed over to this practice. The
// author, signatures and state stay those of the original.
func (m *Module) prior(c *core.C) (Detail, error) {
	v, err := engagements.Working(c, c.ID("id"), false)
	if err != nil {
		return Detail{}, err
	}
	r, err := core.One[Report](c, "report", `reports WHERE id=$1 AND EXISTS(SELECT 1 FROM handovers h WHERE h.to_mandate=$2 AND reports.id=ANY(h.report_ids))`, c.ID("report_id"), v.ID)
	if err != nil {
		return Detail{}, err
	}
	if _, err = evidence.Log(c, r.WorkspaceID, &r.MandateID, "REPORT", r.ID, "successor:"+c.P.Account.String(), "READ", "handover", "", true); err != nil {
		return Detail{}, err
	}
	d, err := m.detail(c, r)
	d.Reviews = []Review{}
	return d, err
}

// Acknowledge confirms receipt of exact bytes; it does not approve findings
// and never authorises a payment.
type Acknowledge struct {
	ManifestDigest string `json:"manifest_digest" schema:"required,min=64,max=64"`
}

func (m *Module) acknowledge(c *core.C, p engagements.Party, in Acknowledge) (core.Ref, error) {
	r, v, err := ForParty(c, p, c.ID("id"), true)
	if err != nil {
		return core.Ref{}, err
	}
	if r.ManifestDigest != in.ManifestDigest {
		return core.Ref{}, core.Refuse("REPORT_CHANGED", "This is not the report you read.")
	}
	if r.AcknowledgedAt == nil {
		if r, err = core.Update[Report](c, "reports", r.ID, r.Version, core.Set{"acknowledged_at": c.Now(), "acknowledged_by": p.Name()}); err != nil {
			return core.Ref{}, err
		}
		c.Audit("report.acknowledged", "report", r.ID, map[string]any{"by": p.Name(), "manifest_digest": r.ManifestDigest})
		err = c.Notify(core.Notice{Kind: "REPORT", Account: r.AuthorID, Workspace: r.WorkspaceID, Title: "A client confirmed receipt of a report", LinkType: "report", Link: r.ID, Message: "Open the app to see it.", Dedupe: "report-ack:" + r.ID.String()})
	}
	_ = v
	return core.Ref{ID: r.ID, State: r.State}, err
}

// Query is a client's request to clarify or correct.
type Query struct {
	Notes string `json:"notes" schema:"required,min=5,max=3000"`
}

func (m *Module) query(c *core.C, p engagements.Party, in Query) (core.Ref, error) {
	r, _, err := ForParty(c, p, c.ID("id"), false)
	if err != nil {
		return core.Ref{}, err
	}
	if err = note(c, r, "CLIENT", p.Name(), "QUERY", in.Notes); err != nil {
		return core.Ref{}, err
	}
	return core.Ref{ID: r.ID, State: r.State}, c.Notify(core.Notice{Kind: "REPORT", Account: r.AuthorID, Workspace: r.WorkspaceID, Title: "A client has a question about a report", Message: "Open the report to answer.", LinkType: "report", Link: r.ID, Dedupe: "report-query:" + ids.New().String()})
}

func fetch(c *core.C, r Report, actor, name, purpose string) (evidence.Open, error) {
	var man struct {
		Attachments []attachment `json:"attachments"`
	}
	if err := json.Unmarshal([]byte(r.Manifest), &man); err != nil {
		return evidence.Open{}, core.Missing("attachment")
	}
	for _, a := range man.Attachments {
		if a.EvidenceID == c.ID("evidence_id") {
			if bad, err := c.Exists(`evidence_items WHERE id=$1 AND state='QUARANTINED'`, a.EvidenceID); err != nil || bad {
				return evidence.Open{}, errors.Join(err, core.Denied("EVIDENCE_QUARANTINED", "This file was found unreliable and is locked."))
			}
			return evidence.Fetch(c, r.WorkspaceID, &r.MandateID, "REPORT", r.ID, a.MediaID, a.SHA256, actor, name, purpose)
		}
	}
	return evidence.Open{}, core.Missing("attachment")
}

// ExportInput asks for a copy.
type ExportInput struct {
	Kind       string   `json:"kind" schema:"required,enum=ORIGINAL|REDACTED|ACCESSIBLE"`
	Redactions []string `json:"redactions" schema:"max=200,items=200"`
	Reason     string   `json:"reason" schema:"required,min=5,max=500"`
}

// Export is a stored copy with its own digest.
type Export struct {
	ID             ids.ID    `json:"id"`
	ReportID       ids.ID    `json:"report_id"`
	WorkspaceID    ids.ID    `json:"workspace_id"`
	Kind           string    `json:"kind"`
	Redactions     []string  `json:"redactions"`
	Reason         string    `json:"reason"`
	OriginalDigest string    `json:"original_digest"`
	Digest         string    `json:"digest"`
	Document       string    `json:"document"`
	CreatedBy      ids.ID    `json:"created_by"`
	CreatedAt      time.Time `json:"created_at"`
}

func (m *Module) export(c *core.C, in ExportInput) (Export, error) {
	r, v, err := m.load(c, false)
	if err != nil {
		return Export{}, err
	}
	if r.SignedAt == nil {
		return Export{}, core.Refuse("NOT_SIGNED", "Only a signed report can be exported.")
	}
	d, err := m.detail(c, r)
	if err != nil {
		return Export{}, err
	}
	if !d.Integrity.ContentIntact || !d.Integrity.SignaturesValid {
		return Export{}, core.Refuse("REPORT_TAMPERED", "The stored report does not match its signatures.")
	}
	if (in.Kind == "REDACTED") != (len(in.Redactions) > 0) {
		return Export{}, core.Bad("INVALID_REDACTION", "Name what to redact, only for a redacted copy.")
	}
	x := Export{ID: ids.New(), ReportID: r.ID, WorkspaceID: r.WorkspaceID, Kind: in.Kind, Redactions: in.Redactions, Reason: in.Reason, OriginalDigest: r.ManifestDigest, CreatedBy: c.P.Account}
	switch in.Kind {
	case "ORIGINAL":
		keys := map[string]string{}
		for _, s := range d.Signatures {
			var k string
			if _, err = c.Scan([]any{&k}, `SELECT public_key FROM signing_keys WHERE id=$1`, s.KeyID); err != nil {
				return x, err
			}
			keys[s.KeyID] = k
		}
		// content and manifest stay strings, so the recipient hashes the same bytes.
		x.Document, err = canonical(map[string]any{"content": r.Content, "manifest": r.Manifest, "manifest_sha256": r.ManifestDigest, "signatures": d.Signatures, "public_keys": keys, "status": r.State, "exported_at": c.Now().UTC().Format(time.RFC3339)})
	case "REDACTED":
		x.Document, err = redact(r, in.Redactions)
	default:
		x.Document = accessible(r, v, d)
	}
	if err != nil {
		return x, err
	}
	x.Digest = hash(x.Document)
	c.Audit("report.exported", "report", r.ID, map[string]any{"kind": x.Kind, "digest": x.Digest, "redactions": len(x.Redactions)})
	if _, err = evidence.Log(c, r.WorkspaceID, &r.MandateID, "REPORT", r.ID, c.P.Account.String(), "EXPORT_"+in.Kind, in.Reason, "", true); err != nil {
		return x, err
	}
	return core.Insert(c, "report_exports", x)
}

// redact replaces the named paths, such as body.findings.2.detail. The copy
// says what it is and carries no signature: it is not the signed report.
func redact(r Report, paths []string) (string, error) {
	var tree map[string]any
	if err := json.Unmarshal([]byte(r.Content), &tree); err != nil {
		return "", err
	}
	for _, p := range paths {
		parts := strings.Split(p, ".")
		var at any = tree
		for i, k := range parts {
			last := i == len(parts)-1
			switch n := at.(type) {
			case map[string]any:
				v, ok := n[k]
				if !ok {
					return "", core.Bad("UNKNOWN_PATH", "The report has no part %q.", p)
				}
				if last {
					n[k] = "[REDACTED]"
				}
				at = v
			case []any:
				j, err := strconv.Atoi(k)
				if err != nil || j < 0 || j >= len(n) {
					return "", core.Bad("UNKNOWN_PATH", "The report has no part %q.", p)
				}
				if last {
					n[j] = "[REDACTED]"
				}
				at = n[j]
			default:
				return "", core.Bad("UNKNOWN_PATH", "The report has no part %q.", p)
			}
		}
	}
	return canonical(map[string]any{"notice": "REDACTED DERIVATIVE. This is not the signed original and carries no signature.", "derived_from_manifest_sha256": r.ManifestDigest, "redacted_paths": paths, "content": tree})
}

// accessible is structured plain text for screen readers. The conclusion is
// quoted unchanged; the plain summary is marked as an aid.
func accessible(r Report, v engagements.Mandate, d Detail) string {
	var b strings.Builder
	line := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	head := func(n int, s string) { line("\n%s %s\n", strings.Repeat("#", n), s) }
	line("# %s", r.Title)
	line("\nAccessible copy of a signed report. The signed original has the reference %s, revision %d.", r.ID, r.Revision)
	line("Language: %s. Status: %s.", r.Language, strings.ToLower(r.State))
	if r.ValidUntil != nil {
		line("Valid until: %s.", r.ValidUntil.Format("2 January 2006"))
	}
	if r.Body.PlainSummary != "" {
		head(2, "Plain-language summary")
		line("%s\n\nThis summary is an aid. The conclusion below is what the professional signed.", r.Body.PlainSummary)
	}
	head(2, "Conclusion")
	line("%s", r.Body.Conclusion)
	head(2, "Summary")
	line("%s", r.Body.Summary)
	head(2, "Purpose and scope")
	line("%s. Service: %s, %s.", v.Title, strings.ToLower(strings.ReplaceAll(v.Service, "_", " ")), v.Jurisdiction)
	head(2, fmt.Sprintf("Findings (%d)", len(r.Body.Findings)))
	for i, f := range r.Body.Findings {
		head(3, fmt.Sprintf("Finding %d of %d: %s", i+1, len(r.Body.Findings), f.Title))
		line("Severity: %s.\n%s", strings.ToLower(f.Severity), f.Detail)
		if f.Recommendation != "" {
			line("Recommendation: %s", f.Recommendation)
		}
	}
	head(2, "Method")
	line("%s", r.Body.Methodology)
	for i, a := range r.Body.Assumptions {
		line("Assumption %d: %s", i+1, a)
	}
	head(2, "Limitations")
	line("%s", r.Body.Limitations)
	head(2, "Who may rely on this report")
	line("%s", r.Body.Reliance)
	head(2, "Signatures")
	for _, s := range d.Signatures {
		var st struct {
			Name string `json:"signer_name"`
			At   string `json:"signed_at"`
		}
		_ = json.Unmarshal([]byte(s.Statement), &st)
		line("Signed by %s for %s on %s.", st.Name, strings.ToLower(strings.ReplaceAll(s.Discipline, "_", " ")), st.At)
	}
	return b.String()
}

// Check asks whether a report that someone holds is genuine.
type Check struct {
	ReportID       ids.ID `json:"report_id" schema:"required"`
	ManifestDigest string `json:"manifest_digest" schema:"required,min=64,max=64"`
}

// Verdict answers a verification without revealing the report.
type Verdict struct {
	Genuine   bool       `json:"genuine"`
	State     string     `json:"state"`
	Current   bool       `json:"current"`
	Kind      string     `json:"kind"`
	Revision  int        `json:"revision"`
	SignedAt  *time.Time `json:"signed_at"`
	Signers   []string   `json:"signers"`
	Integrity *Integrity `json:"integrity"`
}

func (m *Module) check(c *core.C, in Check) (Verdict, error) {
	list, err := core.All[Report](c, `reports WHERE id=$1 AND manifest_digest=$2 AND signed_at IS NOT NULL`, in.ReportID, in.ManifestDigest)
	if err != nil || len(list) == 0 { // the same answer for a wrong id and a wrong digest
		return Verdict{Signers: []string{}}, err
	}
	r := list[0]
	d, err := m.detail(c, r)
	if err != nil {
		return Verdict{}, err
	}
	out := Verdict{Genuine: d.Integrity.ContentIntact && d.Integrity.SignaturesValid, State: r.State, Current: r.Current(c.Now()), Kind: r.Kind, Revision: r.Revision, SignedAt: r.SignedAt, Signers: []string{}, Integrity: d.Integrity}
	for _, s := range d.Signatures {
		var st struct {
			Name string `json:"signer_name"`
		}
		_ = json.Unmarshal([]byte(s.Statement), &st)
		out.Signers = append(out.Signers, st.Name)
	}
	return out, nil
}

// Legacy is a report recorded before signatures existed. A ticked box is a
// declaration, not a signature, and is labelled so.
type Legacy struct {
	ID             ids.ID    `json:"id"`
	EngagementID   ids.ID    `json:"engagement_id"`
	Classification string    `json:"classification"`
	BodyDigest     string    `json:"body_digest"`
	CreatedAt      time.Time `json:"created_at"`
}

func (m *Module) legacy(c *core.C) (core.Page[Legacy], error) {
	return core.List[Legacy](c, `(SELECT u.id,u.engagement_id,'DECLARED_NOT_VERIFIABLE'::text AS classification,encode(sha256(convert_to(u.body::text,'UTF8')),'hex') AS body_digest,u.created_at FROM owner_engagement_updates u JOIN owner_engagements e ON e.id=u.engagement_id WHERE u.update_type='REPORT' AND e.professional_account_id=$1) legacy`, "true OR $1::uuid IS NULL", c.P.Account)
}

// Decide applies an Admin decision about a file or report. Admin can lock a
// report; it can neither sign one nor change a byte.
func (m *Module) decide(c *core.C, d evidence.Decision) (core.Ref, error) {
	id := ids.New()
	if _, err := c.Exec(`INSERT INTO integrity_decisions(id,subject_type,subject_id,action,reason,authority,decision_reference,decision_version) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, d.SubjectType, d.SubjectID, d.Action, d.Reason, string(c.P.Service), d.DecisionReference, d.DecisionVersion); err != nil {
		return core.Ref{}, err
	}
	c.Audit("integrity."+strings.ToLower(d.Action), strings.ToLower(d.SubjectType), d.SubjectID, map[string]any{"decision_reference": d.DecisionReference, "decision_version": d.DecisionVersion})
	if d.SubjectType == "EVIDENCE" {
		if err := evidence.Quarantine(c, d); err != nil {
			return core.Ref{}, err
		}
		if d.Action == "RESTORE" {
			return core.Ref{ID: id, State: d.Action}, nil
		}
		// Signed reports that rest on the file are locked with it.
		list, err := core.All[Report](c, `reports WHERE state='SIGNED' AND mandate_id=(SELECT mandate_id FROM evidence_items WHERE id=$1) AND position($2 in manifest)>0 ORDER BY id FOR UPDATE`, d.SubjectID, d.SubjectID.String())
		if err != nil {
			return core.Ref{}, err
		}
		for _, r := range list {
			if err = m.lock(c, r, "QUARANTINED", d); err != nil {
				return core.Ref{}, err
			}
		}
		return core.Ref{ID: id, State: d.Action}, nil
	}
	r, err := core.One[Report](c, "report", `reports WHERE id=$1 FOR UPDATE`, d.SubjectID)
	if err != nil {
		return core.Ref{}, err
	}
	to := "QUARANTINED"
	if d.Action == "RESTORE" {
		to = "SIGNED"
	}
	return core.Ref{ID: id, State: d.Action}, m.lock(c, r, to, d)
}

func (m *Module) lock(c *core.C, r Report, to string, d evidence.Decision) error {
	v, err := core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1`, r.MandateID)
	if err != nil {
		return err
	}
	if r, err = core.Transition[Report](c, "reports", r.Base, to, core.Set{"end_reason": "Decision " + d.DecisionReference}); err != nil {
		return err
	}
	if err = c.Notify(core.Notice{Kind: "REPORT", Account: r.AuthorID, Workspace: r.WorkspaceID, Title: "A decision affects one of your reports", Message: "Open the app for the reason and how to appeal.", LinkType: "report", Link: r.ID, Dedupe: "report-decision:" + d.DecisionReference + ":" + strconv.Itoa(d.DecisionVersion) + ":" + r.ID.String()}); err != nil {
		return err
	}
	if to == "SIGNED" {
		return changed(c, r, v)
	}
	return m.ended(c, r, v)
}

// Sweep announces reports that ran out, once.
func (m *Module) Sweep(c *core.C) error {
	return c.InTx(func() error {
		list, err := core.All[Report](c, `reports WHERE state='SIGNED' AND NOT expiry_notified AND valid_until<($1::timestamptz)::date ORDER BY id LIMIT 100 FOR UPDATE SKIP LOCKED`, c.Now())
		if err != nil {
			return err
		}
		for _, r := range list {
			if r, err = core.Update[Report](c, "reports", r.ID, r.Version, core.Set{"expiry_notified": true}); err != nil {
				return err
			}
			v, err := core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1`, r.MandateID)
			if err != nil {
				return err
			}
			if err = m.ended(c, r, v); err != nil {
				return err
			}
		}
		return nil
	})
}

// Routes declares the report API.
func (m *Module) Routes() []core.Route {
	own := core.Tagged("Reports",
		core.Get("/reports", "report.view", "Reports of mandates I work on", func(c *core.C) (core.Page[Row], error) {
			return core.List[Row](c, "reports", `workspace_id=$1 AND ($2='' OR state=$2) AND ($3='' OR kind=$3) AND ($4 OR EXISTS(SELECT 1 FROM mandate_members k WHERE k.mandate_id=reports.mandate_id AND k.account_id=$5 AND k.active))`, c.P.Workspace, c.Query("state"), c.Query("kind"), c.P.Can("engagement.view_all"), c.P.Account)
		}, core.Q("state", "Only this state."), core.Q("kind", "Only this kind."), core.Paging()),
		core.Post("/mandates/{id}/reports", "report.draft", "Draft a report", m.draft, core.Status(201)),
		core.Get("/reports/{id}", "report.view", "One report with signatures, reviews and integrity", func(c *core.C) (Detail, error) {
			r, _, err := m.load(c, false)
			if err != nil {
				return Detail{}, err
			}
			return m.detail(c, r)
		}),
		core.Put("/reports/{id}", "report.draft", "Change a draft", m.edit),
		core.PostX("/reports/{id}/submit", "report.draft", "Freeze the exact bytes and send them for review", m.checkFiles, m.submit),
		core.Post("/reports/{id}/review", "report.review", "Approve the frozen report or ask for changes", m.review),
		core.Post("/reports/{id}/reopen", "report.draft", "Return an unsigned report to draft", m.reopen),
		core.PostX("/reports/{id}/sign", "report.sign", "Sign the exact manifest with a current qualification and a second factor", m.presign, m.sign, core.MFA()),
		core.Post("/reports/{id}/deliver", "report.deliver", "Deliver a signed report to the client", m.deliver),
		core.Post("/reports/{id}/corrections", "report.draft", "Start a corrected revision; the old one stays in force until the new one is signed", m.correct, core.Status(201)),
		core.Post("/reports/{id}/withdraw", "report.withdraw", "Withdraw a report and tell those who rely on it", m.withdraw, core.StepUp()),
		core.Plain("POST", "/reports/{id}/files/{evidence_id}/download", "report.view", "Open an attachment; the access is recorded", func(c *core.C, in evidence.Purpose) (evidence.Open, error) {
			r, _, err := m.load(c, false)
			if err != nil {
				return evidence.Open{}, err
			}
			return fetch(c, r, c.P.Account.String(), c.P.Name, in.Purpose)
		}),
		core.Post("/reports/{id}/exports", "export.create", "Export the signed bytes, a marked redacted copy or accessible text", m.export, core.Status(201), core.StepUp()),
		core.Get("/reports/{id}/exports", "export.create", "Exports of a report", func(c *core.C) (core.Page[Export], error) {
			if _, _, err := m.load(c, false); err != nil {
				return core.Page[Export]{}, err
			}
			return core.List[Export](c, "report_exports", "report_id=$1", c.ID("id"))
		}, core.Paging()),
		core.Get("/mandates/{id}/prior-reports/{report_id}", "report.view", "A report that the client handed over from another professional", m.prior),
		core.Get("/reports/legacy", "report.view", "Reports from before verifiable signatures", m.legacy, core.Paging()),
		core.Plain("POST", "/reports/verify", "", "Check a report by its reference and digest", m.check, core.Anonymous()),
		core.Post("/professionals/integrity-decisions", "", "Lock or restore a file or report by decision", m.decide, core.From(platform.AdminService), core.Status(201)),
	)
	client := slices.Concat(
		engagements.Reads("/reports", "Reports delivered to me", func(c *core.C, p engagements.Party) (core.Page[Row], error) {
			cond, args := p.MatchMandates(1)
			return core.List[Row](c, "reports", `delivered_at IS NOT NULL AND mandate_id IN (SELECT id FROM mandates WHERE `+cond+`)`, args...)
		}, core.Paging()),
		engagements.Reads("/reports/{id}", "A delivered report with its proof; the reading is recorded", m.partyRead),
		engagements.Both("/reports/{id}/acknowledge", "Confirm receipt of exact bytes", m.acknowledge),
		engagements.Both("/reports/{id}/query", "Ask for a clarification or correction", m.query),
		evidence.Opens("/reports/{id}/files/{evidence_id}/download", "Open an attachment of a delivered report", func(c *core.C, p engagements.Party, in evidence.Purpose) (evidence.Open, error) {
			r, _, err := ForParty(c, p, c.ID("id"), false)
			if err != nil {
				return evidence.Open{}, err
			}
			if r.State == "QUARANTINED" {
				return evidence.Open{}, core.Denied("REPORT_QUARANTINED", "This report is locked by a decision.")
			}
			return fetch(c, r, p.Name(), "the client", in.Purpose)
		}),
	)
	return append(own, core.Tagged("Clients of professionals", client...)...)
}
