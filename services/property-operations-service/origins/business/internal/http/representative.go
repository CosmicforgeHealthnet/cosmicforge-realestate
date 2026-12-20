package businesshttp

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/verification"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

func representativeDenied() error {
	return apperrors.PermissionDenied("A current verified company and its verified successor are required.")
}

func representativePurpose(org, kyb ids.ID) string {
	return "representative:" + org.String() + ":" + kyb.String()
}

func validApplicant(c verification.Case, org, account, kyb ids.ID) bool {
	return c.VerificationID.ValidateV7() == nil && c.Type == verification.TypeIdentity &&
		c.Subject.Type == verification.SubjectUser && c.Subject.ID == account &&
		c.Subject.Domain == string(platform.DomainBusinessOperations) &&
		c.RequestedByService == string(platform.BusinessOperationsService) && c.OrganizationID == org &&
		c.CallerRef == representativePurpose(org, kyb)
}

// Check the original Business KYB even if the local consumer still has a
// VERIFIED projection. A successor case is valid only for this KYB generation.
func (h *Handler) representativeKYB(ctx context.Context, t tenant) (verification.Case, error) {
	var empty verification.Case
	if _, delegated := managerActingFrom(ctx); delegated || t.State != "ACTIVE" || h.Verification == nil {
		return empty, representativeDenied()
	}
	var id ids.ID
	if err := h.Auth.Service.Pool.QueryRow(ctx, `SELECT case_id FROM verification_links WHERE organisation_id=$1 AND purpose='KYB'
 AND provider_status='VERIFIED' AND expires_at>now()`, t.Organisation).Scan(&id); err != nil {
		return empty, representativeDenied()
	}
	c, err := h.Verification.Get(ctx, id)
	if err != nil {
		return empty, apperrors.Unavailable("Company verification is unavailable.")
	}
	if c.VerificationID != id || c.Type != verification.TypeBusiness || c.Subject.Type != verification.SubjectBusiness ||
		c.Subject.ID != t.Organisation || c.Subject.Domain != string(platform.DomainBusinessOperations) ||
		c.RequestedByService != string(platform.BusinessOperationsService) || !c.OrganizationID.IsZero() && c.OrganizationID != t.Organisation ||
		c.Status != "VERIFIED" || c.ExpiresAt == nil || !h.Auth.Service.Now().Before(*c.ExpiresAt) {
		return empty, representativeDenied()
	}
	return c, nil
}

// Only the prospective successor can submit their identity evidence. Source
// idempotency keys isolate the four remote writes from each other and are
// stable across a lost response. No document is copied into the company.
func (h *Handler) verifyRepresentative(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Media ids.ID `json:"media_id"`
	}
	if !decode(w, r, &in) {
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if !requestcontext.ValidIdempotencyKey(key) || in.Media.ValidateV7() != nil {
		reply(w, r, 0, nil, apperrors.InvalidRequest("A media ID and Idempotency-Key are required."))
		return
	}
	ctx := r.Context()
	t, _, err := h.authorize(ctx, h.Auth.Service.Pool, "organisation:read", "COMPANY", ids.Nil, true)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	if t.Account == t.Representative {
		reply(w, r, 0, nil, representativeDenied())
		return
	}
	kyb, err := h.representativeKYB(ctx, t)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	ref := representativePurpose(t.Organisation, kyb.VerificationID)
	prefix := fmt.Sprintf("representative:%x:", sha256.Sum256([]byte(t.Organisation.String()+":"+t.Account.String()+":"+key)))
	v := h.Verification
	subject := verification.Subject{Type: verification.SubjectUser, Domain: string(platform.DomainBusinessOperations), ID: t.Account}
	c, err := v.Create(ctx, verification.TypeIdentity, subject, ref, prefix+"create")
	if err != nil {
		reply(w, r, 0, nil, apperrors.Unavailable("Representative verification is unavailable."))
		return
	}
	if !validApplicant(c, t.Organisation, t.Account, kyb.VerificationID) {
		reply(w, r, 0, nil, representativeDenied())
		return
	}
	id := c.VerificationID
	evidence, err := v.AttachEvidence(ctx, id, in.Media, "IDENTITY_DOCUMENT", prefix+"evidence")
	if err != nil || evidence.MediaID != in.Media || evidence.EvidenceType != "IDENTITY_DOCUMENT" {
		reply(w, r, 0, nil, apperrors.Unprocessable("REPRESENTATIVE_EVIDENCE_REQUIRED", "A private identity document owned by the successor is required."))
		return
	}
	if _, err = v.Submit(ctx, id, prefix+"submit"); err == nil {
		_, err = v.Process(ctx, id, prefix+"process")
	}
	if err == nil {
		c, err = v.Get(ctx, id)
	}
	if err != nil {
		reply(w, r, 0, nil, apperrors.Unavailable("Representative verification is unavailable."))
		return
	}
	if c.VerificationID != id || !validApplicant(c, t.Organisation, t.Account, kyb.VerificationID) {
		reply(w, r, 0, nil, representativeDenied())
		return
	}
	h.execute(w, r, "organisation:representative-verification", in, "organisation:read", "COMPANY", ids.Nil, true, func(ctx context.Context, tx pgx.Tx) (int, any, error) {
		current, _, e := h.authorize(ctx, tx, "organisation:read", "COMPANY", ids.Nil, true)
		if e != nil {
			return 0, nil, e
		}
		if current.Account != t.Account || current.Organisation != t.Organisation || current.Account == current.Representative || current.State != "ACTIVE" {
			return 0, nil, representativeDenied()
		}
		out := map[string]any{"verification_id": id, "status": c.Status}
		return 200, out, audit(ctx, tx, current, "REPRESENTATIVE_IDENTITY_SUBMITTED", "verification", id, out)
	})
}

// An identity decision cannot confer any organisation permissions. The
// direct handover still requires the representative's exact approved intent.
func (h *Handler) representativeProof(ctx context.Context, t tenant, account, id ids.ID) (verification.Case, time.Time, error) {
	kyb, err := h.representativeKYB(ctx, t)
	if err != nil {
		return kyb, time.Time{}, err
	}
	c, err := h.Verification.Get(ctx, id)
	if err != nil {
		return kyb, time.Time{}, apperrors.Unavailable("Representative verification is unavailable.")
	}
	if !validApplicant(c, t.Organisation, account, kyb.VerificationID) || c.VerificationID != id ||
		c.Status != "VERIFIED" || c.DecidedAt == nil || c.ExpiresAt == nil || h.Auth.Service.Now().Before(*c.DecidedAt) || !h.Auth.Service.Now().Before(*c.ExpiresAt) {
		return kyb, time.Time{}, representativeDenied()
	}
	return kyb, *c.ExpiresAt, nil
}

func (h *Handler) lockRepresentative(ctx context.Context, tx pgx.Tx, t tenant, account ids.ID, kyb verification.Case, expiry time.Time) error {
	now := h.Auth.Service.Now()
	if t.State != "ACTIVE" || !now.Before(*kyb.ExpiresAt) || !now.Before(expiry) {
		return representativeDenied()
	}
	var id ids.ID
	err := tx.QueryRow(ctx, `SELECT m.id FROM staff_memberships m
 JOIN business_accounts a ON a.id=m.account_id
 JOIN role_templates r ON r.id=m.role_id AND r.organisation_id=m.organisation_id
 JOIN verification_links v ON v.organisation_id=m.organisation_id AND v.case_id=$3 AND v.purpose='KYB'
 WHERE m.organisation_id=$1 AND m.account_id=$2 AND m.status='ACTIVE' AND a.status='ACTIVE' AND r.active
 AND m.effective_at<=now() AND (m.expires_at IS NULL OR m.expires_at>now())
 AND v.provider_status='VERIFIED' AND v.expires_at>now() FOR SHARE OF m,a,r,v`, t.Organisation, account, kyb.VerificationID).Scan(&id)
	if err != nil {
		return representativeDenied()
	}
	return nil
}
