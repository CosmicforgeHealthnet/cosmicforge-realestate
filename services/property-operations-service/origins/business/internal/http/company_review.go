package businesshttp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/verification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/organisation"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/workforce"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

const reviewAction = "ORGANISATION_STATE_CHANGE"

type lifecycleInput struct {
	State      organisation.State `json:"state"`
	Version    int64              `json:"version"`
	Reason     string             `json:"reason"`
	ApprovalID ids.ID             `json:"approval_id,omitempty"`
	Review     *companyCitation   `json:"company_review,omitempty"`
}

// Only the optional citation path uses the review. The independently approved
// operation includes the reference and the exact company mapping. The review
// case does not exist when the Business approver signs that operation.
type companyReviewBasis struct {
	Review    ids.ID  `json:"review_id"`
	Workspace *ids.ID `json:"workspace_id,omitempty"`
	Party     *ids.ID `json:"party_id,omitempty"`
}
type companyCitation struct {
	companyReviewBasis
	Case        *ids.ID `json:"case_id,omitempty"`
	CaseVersion int64   `json:"case_version,omitempty"`
	Digest      string  `json:"evidence_digest,omitempty"`
}

func (in lifecycleInput) approvalOperation(s reviewSource) any {
	basis := in.Review.companyReviewBasis
	basis.Workspace, basis.Party = &s.Workspace, &s.Party
	return map[string]any{"state": in.State, "version": in.Version, "reason": in.Reason, "company_review": basis}
}
func (in lifecycleInput) validReview(intake bool) bool {
	m := in.Review
	if m == nil || in.State != organisation.Suspended || in.Version < 1 || !validStaffReason(in.Reason) || in.ApprovalID.ValidateV7() != nil || !m.validBasis() {
		return false
	}
	if intake {
		return m.Case == nil && m.CaseVersion == 0 && m.Digest == ""
	}
	return m.Case != nil && m.Case.ValidateV7() == nil && m.CaseVersion > 0 && len(m.Digest) == 64
}

func reviewChanged() error {
	return apperrors.Conflict("COMPANY_REVIEW_CHANGED", "Refresh the approved company operation and the representative's review.")
}

type reviewSource struct {
	Account, Org, Member, KYB, Workspace, Party ids.ID
}

// Bind the independent Business approval to the actual legal party without
// exposing a general-purpose legal-party lookup. Preserve the submitted
// operation verbatim for all other commands.
func bindCompanyApproval(ctx context.Context, q database.Querier, t tenant, in approvalCommand) (json.RawMessage, error) {
	if in.Action != reviewAction {
		return in.Operation, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(in.Operation, &fields); err != nil {
		return nil, err
	}
	if _, present := fields["company_review"]; !present {
		return in.Operation, nil
	}
	var cmd lifecycleInput
	if json.Unmarshal(in.Operation, &cmd) != nil || cmd.State != organisation.Suspended || cmd.Version < 1 || cmd.Review == nil || !cmd.Review.validBasis() || cmd.Review.Case != nil || cmd.Review.CaseVersion != 0 || cmd.Review.Digest != "" || len(fields) != 4 || in.ScopeKind != "COMPANY" {
		return nil, reviewChanged()
	}
	s, err := mappedCompany(ctx, q, t, cmd)
	if err != nil {
		return nil, err
	}
	return json.Marshal(cmd.approvalOperation(s))
}

func (m companyReviewBasis) validBasis() bool {
	return m.Review.ValidateV7() == nil && (m.Workspace == nil && m.Party == nil || m.Workspace != nil && m.Party != nil && m.Workspace.ValidateV7() == nil && m.Party.ValidateV7() == nil)
}

func mappedCompany(ctx context.Context, q database.Querier, t tenant, in lifecycleInput) (reviewSource, error) {
	var s reviewSource
	if t.Account != t.Representative || t.State != "ACTIVE" {
		return s, apperrors.PermissionDenied("Current active company representative required.")
	}
	s.Account, s.Org, s.Member = t.Account, t.Organisation, t.Member
	err := q.QueryRow(ctx, `SELECT p.verification_ref,w.id,p.id FROM organisations o
 JOIN verification_links v ON v.organisation_id=o.id AND v.purpose='KYB'
 JOIN property_operations.workspaces w ON w.legacy_organisation_id=o.id AND w.kind='BUSINESS' AND w.state='ACTIVE'
 JOIN property_operations.legal_parties p ON p.id=w.party_id AND p.kind='BUSINESS' AND p.state='VERIFIED' AND p.verification_ref=v.case_id
 JOIN property_operations.memberships m ON m.workspace_id=w.id AND m.source_origin='BUSINESS'
    AND m.source_organisation_id=o.id AND m.source_account_id=$2 AND m.source_membership_id=$3 AND m.role='REPRESENTATIVE' AND m.state='ACTIVE'
 JOIN property_operations.account_origins a ON a.origin=m.source_origin AND a.source_account_id=m.source_account_id AND a.account_id=m.account_id AND a.state='LINKED'
 JOIN property_operations.accounts u ON u.id=m.account_id AND u.state='ACTIVE'
 WHERE o.id=$1 AND o.representative_account_id=$2 AND o.version=$4
    AND (m.expires_at IS NULL OR m.expires_at>statement_timestamp())
    AND (p.verification_expires_at IS NULL OR p.verification_expires_at>statement_timestamp())
    AND property_operations.live_workspace_source('BUSINESS',$2,o.id,$3,'REPRESENTATIVE',v.case_id)
 FOR SHARE OF w,p,v,m,a,u`, t.Organisation, t.Account, t.Member, in.Version).Scan(&s.KYB, &s.Workspace, &s.Party)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, reviewChanged()
	}
	if err != nil {
		return s, err
	}
	if in.Review.Workspace != nil && (*in.Review.Workspace != s.Workspace || in.Review.Party == nil || *in.Review.Party != s.Party) {
		return s, reviewChanged()
	}
	return s, nil
}

// The request remains unspent throughout intake. The lifecycle transaction
// repeats these checks and consumes it atomically with the state change.
func (h *Handler) reviewSource(ctx context.Context, tx pgx.Tx, t tenant, in lifecycleInput) (reviewSource, error) {
	s, err := mappedCompany(ctx, tx, t, in)
	if err != nil {
		return s, err
	}
	digest, err := operationDigest(reviewAction, in.approvalOperation(s))
	if err != nil {
		return s, err
	}
	var approved bool
	err = tx.QueryRow(ctx, `SELECT true FROM approval_requests r
 WHERE r.organisation_id=$1 AND r.id=$2 AND r.requester_id=$3 AND r.action='ORGANISATION_STATE_CHANGE'
    AND r.scope_kind='COMPANY' AND r.scope_id=$1 AND r.channel='' AND r.state='APPROVED' AND r.operation_digest=$4
    AND r.consumed_at IS NULL AND r.deadline>statement_timestamp() AND r.amount_minor IS NULL
 FOR SHARE OF r`, t.Organisation, in.ApprovalID, t.Account, digest).Scan(&approved)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, reviewChanged()
	}
	return s, err
}

func (h *Handler) currentReviewSource(ctx context.Context, in lifecycleInput) (reviewSource, error) {
	var s reviewSource
	err := database.WithTx(ctx, h.Auth.Service.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		t, _, err := h.authorize(ctx, tx, "organisation:read", "COMPANY", ids.Nil, true)
		if err != nil {
			return err
		}
		s, err = h.reviewSource(ctx, tx, t, in)
		return err
	})
	return s, err
}

func (s reviewSource) attributes(in lifecycleInput, ref string) map[string]string {
	attrs := map[string]string{"organisation_id": s.Org.String(), "workspace_id": s.Workspace.String(), "party_id": s.Party.String(), "representative_account_id": s.Account.String(),
		"membership_id": s.Member.String(), "kyb_case_id": s.KYB.String(), "evidence_id": in.ApprovalID.String(), "source_version": strconv.FormatInt(in.Version, 10), "reason_code": "PROTECTIVE_REVIEW_REQUEST"}
	lines := []string{"company-workspace-v1", ref}
	for _, key := range []string{"organisation_id", "workspace_id", "party_id", "representative_account_id", "membership_id", "kyb_case_id", "evidence_id", "source_version", "reason_code"} {
		lines = append(lines, attrs[key])
	}
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	attrs["digest"] = hex.EncodeToString(sum[:])
	return attrs
}

// Private case evidence and reviewer identities stay out of public responses,
// lifecycle history, notifications and idempotent command receipts.
type companyDecision struct {
	Case       ids.ID            `json:"id"`
	Version    int64             `json:"version"`
	Kind       string            `json:"kind"`
	ReviewOnly bool              `json:"review_only"`
	Service    string            `json:"source_service"`
	Reference  string            `json:"source_reference"`
	Org        ids.ID            `json:"organisation_id"`
	Attributes map[string]string `json:"attributes"`
	State      string            `json:"state"`
	Reviewer   *ids.ID           `json:"proposed_by"`
	Supervisor *ids.ID           `json:"decided_by"`
	Proposed   string            `json:"proposed_outcome"`
	Outcome    string            `json:"outcome"`
	Decided    *time.Time        `json:"decided_at"`
}

func (d companyDecision) decided(now time.Time) bool {
	return d.State == "DECIDED" && d.Reviewer != nil && d.Supervisor != nil && d.Reviewer.ValidateV7() == nil && d.Supervisor.ValidateV7() == nil && *d.Reviewer != *d.Supervisor &&
		d.Decided != nil && !d.Decided.IsZero() && !d.Decided.After(now) && d.Proposed == d.Outcome && (d.Outcome == "SUPPORTED" || d.Outcome == "DECLINED")
}

func (h *Handler) readCompanyReview(ctx context.Context, in lifecycleInput, intake bool) (reviewSource, companyDecision, error) {
	var env struct {
		Data companyDecision `json:"data"`
	}
	var s reviewSource
	if h.CompanyReviews == nil || h.Verification == nil {
		return s, env.Data, apperrors.Unavailable("Company review unavailable.")
	}
	s, err := h.currentReviewSource(ctx, in)
	if err != nil {
		return s, env.Data, err
	}
	v, err := h.Verification.Get(ctx, s.KYB)
	if err != nil {
		return s, env.Data, apperrors.Unavailable("Company verification unavailable.")
	}
	if v.VerificationID != s.KYB || v.Type != verification.TypeBusiness || v.Subject.Type != verification.SubjectBusiness || v.Subject.ID != s.Org || v.Subject.Domain != string(platform.DomainBusinessOperations) || v.Status != "VERIFIED" || v.ExpiresAt != nil && !h.Auth.Service.Now().Before(*v.ExpiresAt) {
		return s, env.Data, reviewChanged()
	}
	ref := "company-workspace:" + in.Review.Review.String()
	attrs := s.attributes(in, ref)
	if intake {
		// A retry after an unknown result uses the same source operation and key.
		body := map[string]any{"kind": "COMPANY_WORKSPACE", "title": "Company workspace review", "source_reference": ref, "attributes": attrs}
		if err = h.CompanyReviews.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/cases", IdempotencyKey: ref, Body: body}, nil); err != nil {
			return s, env.Data, apperrors.Unavailable("Unable to confirm the review. Retry with the same reference.")
		}
	}
	q := url.Values{"kind": {"COMPANY_WORKSPACE"}, "reference": {ref}}
	if err = h.CompanyReviews.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/cases/by-source", Query: q}, &env); err != nil {
		return s, env.Data, apperrors.Unavailable("Unable to confirm the review. Retry with the same reference.")
	}
	c := env.Data
	if !c.ReviewOnly || c.Kind != "COMPANY_WORKSPACE" || c.Service != string(platform.BusinessOperationsService) || c.Org != s.Org || c.Reference != ref || c.Case.ValidateV7() != nil || c.Version < 1 || !maps.Equal(c.Attributes, attrs) {
		return s, c, reviewChanged()
	}
	if intake && (c.State == "OPEN" || c.State == "IN_REVIEW" || c.State == "PROPOSED") && c.Outcome == "" && c.Decided == nil {
		return s, c, nil
	}
	if !c.decided(h.Auth.Service.Now()) || !intake && (c.Outcome != "SUPPORTED" || *in.Review.Case != c.Case || in.Review.CaseVersion != c.Version || in.Review.Digest != attrs["digest"]) {
		return s, c, reviewChanged()
	}
	return s, c, nil
}

func (h *Handler) requestCompanyReview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in lifecycleInput
	if !decode(w, r, &in) {
		return
	}
	if !in.validReview(true) {
		reply(w, r, 0, nil, reviewChanged())
		return
	}
	s, c, err := h.readCompanyReview(r.Context(), in, true)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	// Never return a review to a replaced representative. The approved request
	// must still be unused after both remote reads.
	current, err := h.currentReviewSource(r.Context(), in)
	if err == nil && s != current {
		err = reviewChanged()
	}
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	in.Review.Case, in.Review.CaseVersion, in.Review.Digest = &c.Case, c.Version, c.Attributes["digest"]
	reply(w, r, 200, map[string]any{"company_review": in.Review, "review_only": true, "state": c.State, "outcome": c.Outcome}, nil)
}

// A completed same-key replay can return its original local receipt after
// suspension even though the workspace is no longer an active review source.
// On every new invocation of the transaction a fresh proof is mandatory.
func (h *Handler) citedSuspension(ctx context.Context, t tenant, in lifecycleInput) (reviewSource, error) {
	if !in.validReview(false) || t.Account != t.Representative {
		return reviewSource{}, reviewChanged()
	}
	if t.State == "SUSPENDED" {
		return reviewSource{}, nil
	}
	s, _, err := h.readCompanyReview(ctx, in, false)
	return s, err
}

func (h *Handler) consumeCitedSuspension(ctx context.Context, tx pgx.Tx, t tenant, in lifecycleInput, s reviewSource) error {
	if s.Account.IsZero() {
		return reviewChanged()
	}
	current, err := h.reviewSource(ctx, tx, t, in)
	if err != nil {
		return err
	}
	if current != s {
		return reviewChanged()
	}
	scope := workforce.Scope{Organisation: t.Organisation, Kind: "COMPANY", ID: t.Organisation}
	if err = h.requirePrivilegeChange(ctx, tx, t, reviewAction, scope, in.ApprovalID, in.approvalOperation(current)); err != nil {
		return err
	}
	// Distinguish the voluntary source action from Admin enforcement. The
	// established lifecycle trigger and restriction category remain unchanged.
	return audit(ctx, tx, t, "VOLUNTARY_SUSPENSION_REVIEW_CITED", "organisation", t.Organisation, map[string]any{
		"company_review": in.Review, "approval_id": in.ApprovalID, "source_version": in.Version, "review_only": true,
	})
}
