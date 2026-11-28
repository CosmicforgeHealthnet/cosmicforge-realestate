package usecases

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/verification-service/internal/domain"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/verification-service/internal/integrations/payment"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// Financial attestations (payment-service is the financial authority; it
// accepts identity verification and payout account references only from
// verification-service). A domain service that requested a verification asks
// verification-service to attest that a payment financial identity - and
// optionally a payout account reference of one of its wallets - belongs to
// the VERIFIED subject. The attestation lives no longer than the
// verification: when it expires the attestation is withdrawn at payment.

// PaymentClient is the payment-service subset verification-service uses.
type PaymentClient interface {
	RecordVerification(ctx context.Context, identity ids.ID, ref, state string, expires time.Time) error
	RecordPayoutReference(ctx context.Context, wallet ids.ID, beneficiaryRef, verificationRef, jurisdiction string, expires time.Time) (payment.PayoutReference, error)
}

// SetPayment wires the payment-service client (nil: attestations unavailable).
func (s *Service) SetPayment(p PaymentClient) { s.payment = p }

// AttestInput requests a financial attestation.
type AttestInput struct {
	VerificationID      ids.ID  `json:"verification_id"`
	FinancialIdentityID ids.ID  `json:"financial_identity_id"`
	WalletID            *ids.ID `json:"wallet_id,omitempty"`
	BeneficiaryRef      *string `json:"beneficiary_ref,omitempty"`
	Jurisdiction        *string `json:"jurisdiction,omitempty"`
}

// AttestationView is a recorded attestation.
type AttestationView struct {
	AttestationID       ids.ID    `json:"attestation_id"`
	VerificationID      ids.ID    `json:"verification_id"`
	FinancialIdentityID ids.ID    `json:"financial_identity_id"`
	WalletID            *ids.ID   `json:"wallet_id"`
	PayoutAccountID     *ids.ID   `json:"payout_account_id"`
	State               string    `json:"state"`
	ExpiresAt           time.Time `json:"expires_at"`
}

const attestationColumns = `attestation_id,verification_id,financial_identity_id,wallet_id,payout_account_id,state,expires_at`

func scanAttestation(row pgx.Row) (AttestationView, error) {
	var v AttestationView
	err := row.Scan(&v.AttestationID, &v.VerificationID, &v.FinancialIdentityID, &v.WalletID, &v.PayoutAccountID, &v.State, &v.ExpiresAt)
	return v, err
}

// Attest records the attestation at payment-service and here. Only the
// service that requested the verification, for a subject of its own domain,
// may ask; the verification must be a current IDENTITY or BUSINESS decision.
func (s *Service) Attest(ctx context.Context, caller platform.Service, in AttestInput) (AttestationView, error) {
	if s.payment == nil {
		return AttestationView{}, apperrors.Unavailable("Financial attestation needs payment-service, which is not configured.")
	}
	if in.VerificationID.IsZero() || in.FinancialIdentityID.IsZero() {
		return AttestationView{}, apperrors.InvalidRequest("verification_id and financial_identity_id are required.")
	}
	payout := in.BeneficiaryRef != nil || in.Jurisdiction != nil
	if payout && (in.BeneficiaryRef == nil || in.Jurisdiction == nil || in.WalletID == nil || len(*in.Jurisdiction) != 2 || *in.BeneficiaryRef == "" || len(*in.BeneficiaryRef) > 128) {
		return AttestationView{}, apperrors.InvalidRequest("A payout reference needs wallet_id, beneficiary_ref and a two-letter jurisdiction.")
	}
	c, err := s.q.GetCase(ctx, s.db, in.VerificationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return AttestationView{}, domain.ErrNotFound()
	}
	if err != nil {
		return AttestationView{}, err
	}
	d, ok := platform.DomainForService(caller)
	if c.RequestedByService != string(caller) || !ok || string(d) != c.SubjectDomain {
		return AttestationView{}, domain.ErrNotFound()
	}
	if c.VerificationType != string(domain.TypeIdentity) && c.VerificationType != string(domain.TypeBusiness) {
		return AttestationView{}, apperrors.Unprocessable("VERIFICATION_TYPE_NOT_FINANCIAL", "Only identity or business verification can back a financial identity.")
	}
	now := s.now()
	if c.Status != string(domain.StatusVerified) || c.ExpiresAt == nil || !c.ExpiresAt.After(now) {
		return AttestationView{}, apperrors.Conflict("VERIFICATION_NOT_CURRENT", "The verification is not currently VERIFIED.")
	}
	existing, err := scanAttestation(s.db.QueryRow(ctx, `SELECT `+attestationColumns+` FROM financial_attestations WHERE verification_id=$1 AND financial_identity_id=$2`, c.VerificationID, in.FinancialIdentityID))
	if err == nil && existing.State == "ATTESTED" && (!payout || existing.PayoutAccountID != nil) {
		return existing, nil
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return AttestationView{}, err
	}
	ref := c.VerificationID.String()
	if err := s.payment.RecordVerification(ctx, in.FinancialIdentityID, ref, "VERIFIED", *c.ExpiresAt); err != nil {
		s.log.WarnContext(ctx, "financial attestation not recorded", "verification_id", c.VerificationID, "error", err)
		return AttestationView{}, apperrors.Unavailable("payment-service did not record the verification; retry later.")
	}
	var payoutID *ids.ID
	if payout {
		p, err := s.payment.RecordPayoutReference(ctx, *in.WalletID, *in.BeneficiaryRef, ref, *in.Jurisdiction, *c.ExpiresAt)
		if err != nil {
			s.log.WarnContext(ctx, "payout reference not recorded", "verification_id", c.VerificationID, "error", err)
			return AttestationView{}, apperrors.Unavailable("payment-service did not record the payout reference; retry later.")
		}
		payoutID = &p.ID
	}
	v, err := scanAttestation(s.db.QueryRow(ctx, `INSERT INTO financial_attestations (attestation_id,verification_id,requested_by_service,subject_domain,subject_id,financial_identity_id,wallet_id,beneficiary_ref,jurisdiction,payout_account_id,state,expires_at,created_at,updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'ATTESTED',$11,$12,$12)
		ON CONFLICT (verification_id, financial_identity_id) DO UPDATE SET wallet_id=coalesce(EXCLUDED.wallet_id,financial_attestations.wallet_id),
		  beneficiary_ref=coalesce(EXCLUDED.beneficiary_ref,financial_attestations.beneficiary_ref), jurisdiction=coalesce(EXCLUDED.jurisdiction,financial_attestations.jurisdiction),
		  payout_account_id=coalesce(EXCLUDED.payout_account_id,financial_attestations.payout_account_id), state='ATTESTED', updated_at=EXCLUDED.updated_at
		RETURNING `+attestationColumns, ids.New(), c.VerificationID, string(caller), c.SubjectDomain, c.SubjectID, in.FinancialIdentityID, in.WalletID,
		in.BeneficiaryRef, in.Jurisdiction, payoutID, *c.ExpiresAt, now))
	if err != nil {
		return v, err
	}
	_, err = s.audit.Record(ctx, s.db, audit.Event{Action: "verification.financial_attested", TargetType: "verification", TargetID: c.VerificationID,
		Metadata: map[string]any{"financial_identity_id": in.FinancialIdentityID.String(), "payout_reference": payout}})
	return v, err
}

// markAttestationsForWithdrawal is called in the expiry transaction.
func markAttestationsForWithdrawal(ctx context.Context, tx pgx.Tx, verification ids.ID, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE financial_attestations SET state='WITHDRAWAL_PENDING', updated_at=$2 WHERE verification_id=$1 AND state='ATTESTED'`, verification, now)
	return err
}

// WithdrawExpiredAttestations tells payment-service that attestations whose
// verification ended are no longer valid (retried until delivered).
func (s *Service) WithdrawExpiredAttestations(ctx context.Context, batch int) (int, error) {
	if s.payment == nil {
		return 0, nil
	}
	ctx = requestcontext.Job(ctx, "financial-attestation-withdrawal")
	rows, err := s.db.Query(ctx, `SELECT attestation_id,verification_id,financial_identity_id FROM financial_attestations WHERE state='WITHDRAWAL_PENDING' ORDER BY updated_at LIMIT $1`, batch)
	if err != nil {
		return 0, err
	}
	type item struct{ id, verification, identity ids.ID }
	var items []item
	for rows.Next() {
		var x item
		if err := rows.Scan(&x.id, &x.verification, &x.identity); err != nil {
			rows.Close()
			return 0, err
		}
		items = append(items, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	n := 0
	for _, x := range items {
		if err := s.payment.RecordVerification(ctx, x.identity, x.verification.String(), "EXPIRED", s.now()); err != nil {
			s.log.WarnContext(ctx, "attestation withdrawal deferred", "attestation_id", x.id, "error", err)
			continue
		}
		if _, err := s.db.Exec(ctx, `UPDATE financial_attestations SET state='WITHDRAWN', updated_at=$2 WHERE attestation_id=$1 AND state='WITHDRAWAL_PENDING'`, x.id, s.now()); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
