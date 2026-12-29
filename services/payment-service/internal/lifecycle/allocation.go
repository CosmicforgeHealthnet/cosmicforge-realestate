package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"math/big"
	"time"
)

type Authority struct {
	ID            ids.ID    `json:"authority_id"`
	Domain        string    `json:"domain"`
	BusinessRef   string    `json:"business_ref"`
	WalletID      *ids.ID   `json:"wallet_id,omitempty"`
	LegalPartyRef string    `json:"legal_party_ref"`
	Role          string    `json:"role"`
	Currency      string    `json:"currency"`
	LegalEntity   string    `json:"legal_entity"`
	Components    []string  `json:"components"`
	EvidenceRef   string    `json:"evidence_ref"`
	MandateRef    string    `json:"mandate_ref"`
	OwnershipBPS  int       `json:"ownership_bps"`
	MaxMinor      int64     `json:"max_minor"`
	ExpiresAt     time.Time `json:"expires_at"`
}

// AuthorityStatus is a source-scoped read of an existing entitlement. It grants
// no authority and does not bypass the current checks performed on allocation.
type AuthorityStatus struct {
	Authority
	Active               bool   `json:"active"`
	BeneficiaryDomain    string `json:"beneficiary_source_domain"`
	BeneficiaryAccountID ids.ID `json:"beneficiary_source_account_id"`
}

func (s *Service) AuthorityStatus(ctx context.Context, id ids.ID) (AuthorityStatus, error) {
	p, e := core.Caller(ctx)
	if e != nil {
		return AuthorityStatus{}, e
	}
	var out AuthorityStatus
	var data []byte
	var source string
	e = s.DB.QueryRow(ctx, `SELECT snapshot,source_service,expires_at>now() AND NOT revoked FROM beneficiary_authorities WHERE authority_id=$1`, id).Scan(&data, &source, &out.Active)
	if errors.Is(e, pgx.ErrNoRows) {
		return out, core.Fail(404, "AUTHORITY_NOT_FOUND")
	}
	if e != nil {
		return out, e
	}
	if e = decode(data, &out.Authority); e != nil {
		return out, e
	}
	if source != string(p.Service) && p.Service != platform.AdminService && p.Service != platform.PaymentService {
		var ownsBusiness bool
		e = s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM locked_quotes WHERE source_service=$1 AND business_ref=$2)`, p.Service, out.BusinessRef).Scan(&ownsBusiness)
		if e != nil {
			return AuthorityStatus{}, e
		}
		if !ownsBusiness {
			return AuthorityStatus{}, core.Fail(403, "AUTHORITY_SOURCE_REQUIRED")
		}
	}
	if out.WalletID != nil {
		if e = s.DB.QueryRow(ctx, `SELECT w.domain,b.account_id FROM wallets w JOIN identity_bindings b ON b.identity_id=w.identity_id AND b.domain=w.domain WHERE w.wallet_id=$1`, out.WalletID).Scan(&out.BeneficiaryDomain, &out.BeneficiaryAccountID); e != nil {
			return AuthorityStatus{}, e
		}
	}
	return out, nil
}

func (s *Service) PutAuthority(ctx context.Context, a Authority) (Authority, error) {
	p, e := core.Caller(ctx)
	if e != nil {
		return a, e
	}
	if a.Role == "PLATFORM" || a.Role == "REGULATED_PARTNER" {
		if e = core.Require(ctx, platform.AdminService); e != nil {
			return a, e
		}
	} else if e = core.DomainCaller(ctx, a.Domain); e != nil {
		return a, e
	}
	if a.ID.ValidateV7() != nil || a.BusinessRef == "" || a.EvidenceRef == "" || a.LegalPartyRef == "" || !core.ValidCurrency(a.Currency) || a.LegalEntity == "" || len(a.Components) == 0 || !a.ExpiresAt.After(time.Now()) || a.MaxMinor <= 0 || a.OwnershipBPS < 0 || a.OwnershipBPS > 10000 {
		return a, fail("BENEFICIARY_AUTHORITY_REQUIRED")
	}
	if has([]string{"OWNER", "CO_OWNER", "CORPORATE_OWNER"}, a.Role) && (a.OwnershipBPS == 0 || !has([]string{"individual-owner", "business-operations"}, a.Domain)) {
		return a, fail("VERIFIED_OWNERSHIP_REQUIRED")
	}
	if has([]string{"MANAGER", "MANAGEMENT_COMPANY"}, a.Role) {
		if a.MandateRef == "" || !has([]string{"individual-owner", "business-operations"}, a.Domain) {
			return a, fail("MANAGER_MANDATE_REQUIRED")
		}
		for _, c := range a.Components {
			if c != "MANAGER_FEE" && c != "INSPECTION" && c != "SERVICE" && c != "BOOKING" {
				return a, fail("MANAGER_FEE_ONLY")
			}
		}
	}
	if has([]string{"PROFESSIONAL", "PROFESSIONAL_FIRM"}, a.Role) && a.MandateRef == "" {
		return a, fail("PROFESSIONAL_MANDATE_REQUIRED")
	}
	if has([]string{"VENDOR", "VENDOR_COMPANY"}, a.Role) && (a.Domain != "artisan" || a.MandateRef == "") {
		return a, fail("VENDOR_MANDATE_REQUIRED")
	}
	if a.WalletID != nil {
		var ok bool
		e = s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM wallets w JOIN financial_identities i USING(identity_id) JOIN verification_refs v USING(identity_id) WHERE w.wallet_id=$1 AND EXISTS(SELECT 1 FROM wallet_roles wr WHERE wr.wallet_id=w.wallet_id AND wr.role=$2) AND w.currency=$3 AND w.legal_entity=$4 AND i.legal_party_ref=$5 AND i.state='ACTIVE' AND NOT EXISTS(SELECT 1 FROM wallet_controls c WHERE c.wallet_id=w.wallet_id AND c.state<>'ACTIVE') AND v.state='VERIFIED' AND v.expires_at>now())`, a.WalletID, a.Role, a.Currency, a.LegalEntity, a.LegalPartyRef).Scan(&ok)
		if e != nil {
			return a, e
		}
		if !ok {
			return a, core.Fail(403, "VERIFIED_BENEFICIARY_REQUIRED")
		}
	} else if a.Role != "PLATFORM" {
		return a, fail("BENEFICIARY_WALLET_REQUIRED")
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return a, e
	}
	defer tx.Rollback(ctx)
	if e = lock(ctx, tx, "authority:"+a.ID.String()); e != nil {
		return a, e
	}
	var prior Authority
	e = load(ctx, tx, `SELECT snapshot FROM beneficiary_authorities WHERE authority_id=$1`, a.ID, &prior)
	if e == nil {
		if core.Fingerprint(prior) != core.Fingerprint(a) {
			return a, core.Fail(409, "AUTHORITY_IMMUTABLE")
		}
		return prior, nil
	}
	_, e = tx.Exec(ctx, `INSERT INTO beneficiary_authorities(authority_id,source_service,business_ref,wallet_id,fingerprint,snapshot,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, a.ID, p.Service, a.BusinessRef, a.WalletID, core.Fingerprint(a), raw(a), a.ExpiresAt)
	if e != nil {
		return a, e
	}
	if e = s.Audit(ctx, tx, "beneficiary.authorized", a.ID.String(), a); e != nil {
		return a, e
	}
	return a, tx.Commit(ctx)
}
func (s *Service) RevokeAuthority(ctx context.Context, id ids.ID, evidence string) error {
	p, e := core.Caller(ctx)
	if e != nil {
		return e
	}
	if evidence == "" {
		return fail("REVOCATION_EVIDENCE_REQUIRED")
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	var source string
	if e = tx.QueryRow(ctx, `SELECT source_service FROM beneficiary_authorities WHERE authority_id=$1 FOR UPDATE`, id).Scan(&source); e != nil {
		return e
	}
	if source != string(p.Service) && p.Service != platform.AdminService {
		return core.Fail(403, "SOURCE_NOT_AUTHORIZED")
	}
	_, e = tx.Exec(ctx, `UPDATE beneficiary_authorities SET revoked=true WHERE authority_id=$1`, id)
	if e != nil {
		return e
	}
	if e = s.Audit(ctx, tx, "beneficiary.revoked", id.String(), map[string]string{"evidence_ref": evidence}); e != nil {
		return e
	}
	return tx.Commit(ctx)
}

type Component struct {
	Category           string  `json:"category_key,omitempty"`
	Beneficiary        *ids.ID `json:"beneficiary_authority_id,omitempty"`
	TaxBaseRef         string  `json:"tax_base_ref,omitempty"`
	FeeMinor           int64   `json:"fee_minor,omitempty"`
	Ref                string  `json:"component_ref"`
	Kind               string  `json:"kind"`
	AmountMinor        int64   `json:"amount_minor"`
	PayerRef           string  `json:"payer_ref"`
	Recurrence         string  `json:"recurrence"`
	ServiceEvidenceRef string  `json:"service_evidence_ref,omitempty"`
}
type Quote struct {
	Project          *domainkit.ProjectCharge `json:"project,omitempty"`
	ExpiresAt        *time.Time               `json:"expires_at,omitempty"`
	ID               ids.ID                   `json:"quote_id"`
	Domain           string                   `json:"domain"`
	BusinessRef      string                   `json:"business_ref"`
	PayerWalletID    ids.ID                   `json:"payer_wallet_id"`
	PayerType        string                   `json:"payer_type"`
	PayerConsentRef  string                   `json:"payer_consent_ref"`
	LegalPartyRef    string                   `json:"legal_party_ref"`
	QuoteVersion     string                   `json:"quote_version"`
	AgreementRef     string                   `json:"agreement_ref"`
	AgreementVersion string                   `json:"agreement_version"`
	PolicyID         ids.ID                   `json:"policy_id"`
	Currency         string                   `json:"currency"`
	Jurisdiction     string                   `json:"jurisdiction"`
	Schedule         string                   `json:"schedule"`
	AmountMinor      int64                    `json:"amount_minor"`
	Components       []Component              `json:"components"`
}

func (s *Service) validateQuoteWith(ctx context.Context, db query, q Quote) error {
	if e := core.DomainCaller(ctx, q.Domain); e != nil {
		return e
	}
	var p Policy
	e := load(ctx, db, `SELECT snapshot FROM financial_policies WHERE policy_id=$1`, q.PolicyID, &p)
	if e != nil {
		return e
	}
	if e = policyAt(p, time.Now()); e != nil {
		return e
	}
	var disabled bool
	e = db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM policy_deactivations WHERE policy_id=$1 AND effective_at<=now())`, p.ID).Scan(&disabled)
	if e != nil {
		return e
	}
	if disabled {
		return core.Fail(403, "POLICY_DISABLED_OR_NOT_EFFECTIVE")
	}
	if e = validateProjectQuote(ctx, db, p, q); e != nil {
		return e
	}
	f, _ := family(p.Key)
	if q.ID.ValidateV7() != nil || q.BusinessRef == "" || q.QuoteVersion == "" || q.AgreementRef == "" || q.AgreementVersion == "" || q.PayerConsentRef == "" || q.LegalPartyRef == "" || q.Currency != p.Currency || q.Jurisdiction != p.Jurisdiction || !has(p.Schedules, q.Schedule) || !has(f.Payers, q.PayerType) || len(q.Components) == 0 {
		return fail("LOCKED_QUOTE_REQUIRED")
	}
	if finance.CommerceCategory(p.Key) {
		if q.ExpiresAt == nil || !q.ExpiresAt.After(time.Now()) {
			return fail("COMMERCE_QUOTE_EXPIRED")
		}
		walletCtx := ctx
		if q.Project != nil && q.Project.Source == platform.DomainBusinessOperations {
			walletCtx = core.CompanyPurchaseContext(ctx, q.PayerWalletID)
		}
		if (p.Key == "COMMERCE_DELIVERY" && (q.Domain == "artisan" || q.PayerType == "VENDOR")) || (p.Key == "ARTISAN_MANPOWER" && (q.Domain == "artisan" || q.PayerType == "SERVICE_COMPANY" || p.ContractType == "APPROVED_TIMESHEET")) {
			if q.Domain != "artisan" || q.PayerType != "VENDOR" && q.PayerType != "SERVICE_COMPANY" || ctx.Value(payableApproval{}) != q.ID {
				return core.Fail(403, "SELLER_FREIGHT_AUTHORITY_REQUIRED")
			}
		}
		if p.Key == "VENDOR_RENTAL" && (q.Domain == "business-operations" || q.Domain == "individual-owner") {
			if p.ContractType != "EQUIPMENT" || p.Product != "RENTAL" || q.Domain == "business-operations" && q.PayerType != "BUSINESS" || q.Domain == "individual-owner" && q.PayerType != "OWNER" || q.BusinessRef != "property-rental:"+q.AgreementRef {
				return fail("PAYER_CONTEXT_MISMATCH")
			}
			if q.Domain == "business-operations" {
				walletCtx = core.CompanyPurchaseContext(ctx, q.PayerWalletID)
			}
		}
		if p.Key == "VENDOR_WHOLESALE" && q.Domain != "marketplace" {
			if q.Domain != "business-operations" || q.PayerType != "BUSINESS" || p.ContractType != "WHOLESALE" || p.Product != "GOODS" || q.BusinessRef != "property-supply:"+q.AgreementRef || len(q.QuoteVersion) != 64 || len(q.AgreementVersion) != 64 {
				return fail("PAYER_CONTEXT_MISMATCH")
			}
			walletCtx = core.CompanyPurchaseContext(ctx, q.PayerWalletID)
		}
		if p.Key == "VENDOR_GOODS" && q.Domain == "business-operations" {
			if q.PayerType != "BUSINESS" || p.ContractType != "READY_STOCK" || p.Product != "GOODS" {
				return fail("PAYER_CONTEXT_MISMATCH")
			}
			walletCtx = core.CompanyPurchaseContext(ctx, q.PayerWalletID)
		}
		w, err := s.OwnWalletWith(walletCtx, db, q.PayerWalletID)
		if err != nil {
			return err
		}
		if w.Domain != q.Domain || w.State != "ACTIVE" {
			return core.Fail(403, "PAYER_CONTEXT_MISMATCH")
		}
	}
	var party, currency, state string
	e = db.QueryRow(ctx, `SELECT i.legal_party_ref,w.currency,i.state FROM wallets w JOIN financial_identities i USING(identity_id) WHERE wallet_id=$1`, q.PayerWalletID).Scan(&party, &currency, &state)
	if e != nil {
		return e
	}
	if party != q.LegalPartyRef || currency != q.Currency || state != "ACTIVE" {
		return core.Fail(403, "PAYER_CONTEXT_MISMATCH")
	}
	seen := map[string]bool{}
	amounts := []int64{}
	for _, c := range q.Components {
		if c.Ref == "" || seen[c.Ref] || c.PayerRef != q.LegalPartyRef || (!has(f.Components, c.Kind) && !(projectDeposit(q) && c.Kind == "DEPOSIT")) || !has([]string{"ONE_TIME", "RECURRING", "EVENT_DRIVEN", "ACTUAL_SERVICE_ONLY", "REFUNDABLE_DEPOSIT", "ADJUSTMENT", "TAX", "PROVIDER_PROCESSING"}, c.Recurrence) {
			return fail("CATEGORY_COMPONENT_MISMATCH")
		}
		seen[c.Ref] = true
		if finance.CommerceCategory(p.Key) {
			if (c.Recurrence == "REFUNDABLE_DEPOSIT") != (c.Kind == "DEPOSIT") || c.Kind == "PLATFORM" {
				return fail("CATEGORY_COMPONENT_MISMATCH")
			}
		}
		expected, err := componentFee(p, c)
		if err != nil || expected != c.FeeMinor {
			return fail("COMPONENT_FEE_MISMATCH")
		}
		if c.Kind == "DEPOSIT" && c.Recurrence != "REFUNDABLE_DEPOSIT" {
			return fail("DEPOSIT_MUST_BE_SEPARATE")
		}
		if (c.Kind == "LEGAL" && (c.Recurrence != "ACTUAL_SERVICE_ONLY" || c.ServiceEvidenceRef == "")) || (has([]string{"ONBOARDING", "PLATFORM"}, c.Kind) && c.Recurrence != "ONE_TIME") {
			return fail("INITIAL_CHARGE_RECURRENCE_FORBIDDEN")
		}
		amounts = append(amounts, c.AmountMinor)
	}
	if finance.CommerceCategory(p.Key) {
		// External statements transfer no platform funds. Their independent
		// settlement proof must instead name the approved payer and payee.
		if q.Project == nil || q.Project.Mode == domainkit.ProjectInApp {
			if err := validateRecipients(ctx, db, p, q); err != nil {
				return err
			}
		}
		if err := validateTaxes(p, q.Components); err != nil {
			return err
		}
	}
	total, e := sum(amounts)
	if e != nil {
		return e
	}
	if total != q.AmountMinor {
		return fail("QUOTE_PAYABLE_MISMATCH")
	}
	return nil
}
func (s *Service) LockQuote(ctx context.Context, q Quote, key string) (Quote, error) {
	if key == "" || len(key) > 128 {
		return q, fail("IDEMPOTENCY_KEY_REQUIRED")
	}
	p, callerErr := core.Caller(ctx)
	if callerErr != nil {
		return q, callerErr
	}
	if err := core.DomainCaller(ctx, q.Domain); err != nil {
		return q, err
	}
	if q.Project != nil {
		if _, e := s.VerifyProjectApproval(ctx, *q.Project); e != nil {
			return q, e
		}
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return q, e
	}
	defer tx.Rollback(ctx)
	if e = lock(ctx, tx, "quote:"+string(p.Service)+key); e != nil {
		return q, e
	}
	if e = s.validateQuoteWith(ctx, tx, q); e != nil {
		return q, e
	}
	var id ids.ID
	var fp string
	e = tx.QueryRow(ctx, `SELECT quote_id,fingerprint FROM locked_quotes WHERE source_service=$1 AND operation_key=$2`, p.Service, key).Scan(&id, &fp)
	if e == nil {
		if fp != core.Fingerprint(q) {
			return q, core.Fail(409, "IDEMPOTENCY_CONFLICT")
		}
		return s.quote(ctx, tx, id)
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return q, e
	}
	if e = insertQuote(ctx, tx, q, key, string(p.Service)); e != nil {
		return q, e
	}
	if q.Project != nil {
		if e = reserveProject(ctx, tx, *q.Project); e != nil {
			return q, e
		}
	}
	if e = s.Audit(ctx, tx, "quote.locked", q.ID.String(), q); e != nil {
		return q, e
	}
	return q, tx.Commit(ctx)
}
func insertQuote(ctx context.Context, tx pgx.Tx, q Quote, key, source string) error {
	_, e := tx.Exec(ctx, `INSERT INTO locked_quotes(quote_id,source_service,source_domain,business_ref,operation_key,fingerprint,payer_wallet_id,policy_id,amount_minor,currency,snapshot) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, q.ID, source, q.Domain, q.BusinessRef, key, core.Fingerprint(q), q.PayerWalletID, q.PolicyID, q.AmountMinor, q.Currency, raw(q))
	var conflict *pgconn.PgError
	if q.Project != nil && errors.As(e, &conflict) && conflict.Code == "23505" {
		return core.Fail(409, "PROJECT_CHARGE_ALREADY_RESERVED")
	}
	return e
}
func (s *Service) quote(ctx context.Context, q query, id ids.ID) (x Quote, e error) {
	e = load(ctx, q, `SELECT snapshot FROM locked_quotes WHERE quote_id=$1`, id, &x)
	return
}
func (s *Service) Quote(ctx context.Context, id ids.ID) (Quote, error) {
	q, e := s.quote(ctx, s.DB, id)
	if e != nil {
		return q, e
	}
	p, e := core.Caller(ctx)
	if e != nil {
		return q, e
	}
	var source string
	e = s.DB.QueryRow(ctx, `SELECT source_service FROM locked_quotes WHERE quote_id=$1`, id).Scan(&source)
	if e != nil {
		return q, e
	}
	if q.Project != nil && p.Service != platform.PaymentService {
		if e = finance.ProjectPayer(ctx, *q.Project); e != nil {
			return Quote{}, e
		}
	}
	if string(p.Service) != source && p.Service != platform.PaymentService {
		if _, e = s.OwnWallet(ctx, q.PayerWalletID); e != nil {
			return Quote{}, e
		}
	}
	return q, nil
}

type AllocationInput struct {
	IntentID      ids.ID      `json:"intent_id"`
	Version       int         `json:"version"`
	SupersedesID  *ids.ID     `json:"supersedes_id,omitempty"`
	CorrectionRef string      `json:"correction_ref,omitempty"`
	Lines         []LineInput `json:"lines"`
}
type LineInput struct {
	AuthorityID  ids.ID `json:"authority_id"`
	ComponentRef string `json:"component_ref"`
	Kind         string `json:"kind"`
	AmountMinor  int64  `json:"amount_minor"`
	Currency     string `json:"currency"`
}
type AllocationLine struct {
	ID ids.ID `json:"line_id"`
	LineInput
	WalletID      *ids.ID `json:"wallet_id,omitempty"`
	State         string  `json:"state"`
	ReleasedMinor int64   `json:"released_minor"`
	ReservedMinor int64   `json:"reserved_minor"`
	PaidMinor     int64   `json:"paid_minor"`
	// RefundedMinor is what the provider confirmed returned to the payer from
	// this line. It is read back, never stored in the immutable snapshot.
	RefundedMinor int64 `json:"refunded_minor,omitempty"`
}
type Allocation struct {
	ID          ids.ID           `json:"allocation_id"`
	IntentID    ids.ID           `json:"intent_id"`
	Version     int              `json:"version"`
	QuoteID     ids.ID           `json:"quote_id"`
	PolicyID    ids.ID           `json:"policy_id"`
	PoolID      ids.ID           `json:"pool_id"`
	Currency    string           `json:"currency"`
	LegalEntity string           `json:"legal_entity"`
	Lines       []AllocationLine `json:"lines"`
}

func (s *Service) allocation(ctx context.Context, q query, id ids.ID) (a Allocation, e error) {
	e = load(ctx, q, `SELECT snapshot FROM allocation_snapshots WHERE allocation_id=$1`, id, &a)
	return
}
func (s *Service) Allocation(ctx context.Context, id ids.ID) (Allocation, error) {
	return s.publicAllocation(ctx, s.DB, id)
}
func (s *Service) publicAllocation(ctx context.Context, q query, id ids.ID) (Allocation, error) {
	a, e := s.allocation(ctx, q, id)
	if e != nil {
		return a, e
	}
	p, e := core.Caller(ctx)
	if e != nil {
		return a, e
	}
	if p.Service != platform.PaymentService {
		var source string
		var project *domainkit.ProjectCharge
		e = q.QueryRow(ctx, `SELECT p.source_service,l.snapshot->'project' FROM allocation_snapshots a JOIN payment_intents p USING(intent_id) LEFT JOIN locked_quotes l ON l.quote_id=p.locked_quote_id WHERE allocation_id=$1`, id).Scan(&source, &project)
		if e == nil && project != nil && string(p.Service) == source {
			if e = finance.ProjectPayer(ctx, *project); e != nil {
				return Allocation{}, e
			}
		}
		if e != nil {
			return a, e
		}
		if string(p.Service) != source {
			allowed := false
			for _, l := range a.Lines {
				if l.WalletID != nil {
					if _, err := s.OwnWallet(ctx, *l.WalletID); err == nil {
						allowed = true
					}
				}
			}
			if !allowed {
				return Allocation{}, core.Fail(403, "SOURCE_NOT_AUTHORIZED")
			}
			filtered := []AllocationLine{}
			for _, l := range a.Lines {
				if l.WalletID != nil {
					if _, err := s.OwnWallet(ctx, *l.WalletID); err == nil {
						filtered = append(filtered, l)
					}
				}
			}
			a.Lines = filtered
		}
	}
	for n := range a.Lines {
		l := &a.Lines[n]
		e = q.QueryRow(ctx, `SELECT state,released_minor,reserved_minor,paid_minor,
 coalesce((SELECT sum(r.amount_minor) FROM refund_attempts r WHERE r.line_id=l.line_id AND r.state='CONFIRMED_REFUNDED'
  AND NOT EXISTS(SELECT FROM financial_reversals v WHERE v.refund_id=r.refund_id)),0)::bigint
 FROM allocation_lines l WHERE line_id=$1`, l.ID).Scan(&l.State, &l.ReleasedMinor, &l.ReservedMinor, &l.PaidMinor, &l.RefundedMinor)
		if e != nil {
			return a, e
		}
	}
	return a, nil
}
func (s *Service) Allocate(ctx context.Context, in AllocationInput) (Allocation, error) {
	i, e := s.GetIntent(ctx, in.IntentID)
	if e != nil {
		return Allocation{}, e
	}
	p, _ := core.Caller(ctx)
	var source string
	var quoteID *ids.ID
	e = s.DB.QueryRow(ctx, `SELECT source_service,locked_quote_id FROM payment_intents WHERE intent_id=$1`, i.ID).Scan(&source, &quoteID)
	if e != nil {
		return Allocation{}, e
	}
	if source != string(p.Service) || quoteID == nil {
		return Allocation{}, core.Fail(403, "CANONICAL_QUOTE_SOURCE_REQUIRED")
	}
	q, e := s.quote(ctx, s.DB, *quoteID)
	if e != nil {
		return Allocation{}, e
	}
	policy, e := s.Policy(ctx, q.PolicyID)
	if e != nil {
		return Allocation{}, e
	}
	if q.Project != nil && (q.Project.Mode != domainkit.ProjectInApp || finance.ProjectPayer(ctx, *q.Project) != nil) {
		return Allocation{}, core.Fail(403, "PROJECT_PAYER_SCOPE_REQUIRED")
	}
	if in.Version < 1 || len(in.Lines) == 0 && !projectDeposit(q) && !platformFee(q, policy) || len(in.Lines) > 100 {
		return Allocation{}, fail("INVALID_ALLOCATION")
	}
	ctx = trusted(ctx)
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return Allocation{}, e
	}
	defer tx.Rollback(ctx)
	a, e := s.allocateTx(ctx, tx, i, q, policy, in, source)
	if e != nil {
		return a, e
	}
	return a, tx.Commit(ctx)
}

func (s *Service) allocateTx(ctx context.Context, tx pgx.Tx, i finance.Intent, q Quote, policy Policy, in AllocationInput, source string) (Allocation, error) {
	var e error
	if e = lock(ctx, tx, "allocate:"+i.ID.String()); e != nil {
		return Allocation{}, e
	}
	var existing ids.ID
	var fp string
	e = tx.QueryRow(ctx, `SELECT allocation_id,fingerprint FROM allocation_snapshots WHERE intent_id=$1 AND version=$2`, i.ID, in.Version).Scan(&existing, &fp)
	if e == nil {
		if fp != core.Fingerprint(in) {
			return Allocation{}, core.Fail(409, "IDEMPOTENCY_CONFLICT")
		}
		return s.allocation(ctx, tx, existing)
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return Allocation{}, e
	}
	var state string
	e = tx.QueryRow(ctx, `SELECT state FROM payment_intents WHERE intent_id=$1 FOR UPDATE`, i.ID).Scan(&state)
	if e != nil {
		return Allocation{}, e
	}
	if state != "VERIFIED_SUCCESS" {
		return Allocation{}, core.Fail(409, "PAYMENT_NOT_VERIFIED")
	}
	var versions int
	e = tx.QueryRow(ctx, `SELECT count(*) FROM allocation_snapshots WHERE intent_id=$1`, i.ID).Scan(&versions)
	if e != nil {
		return Allocation{}, e
	}
	if in.Version != versions+1 || (versions == 0) != (in.SupersedesID == nil) {
		return Allocation{}, core.Fail(409, "ALLOCATION_VERSION_CONFLICT")
	}
	if in.SupersedesID != nil {
		if in.CorrectionRef == "" || policy.AdjustmentRef == "" {
			return Allocation{}, fail("CORRECTION_AUTHORITY_REQUIRED")
		}
		old, e := s.allocation(ctx, tx, *in.SupersedesID)
		if e != nil {
			return old, e
		}
		if old.IntentID != i.ID || old.Version != in.Version-1 {
			return old, fail("CORRECTION_VERSION_MISMATCH")
		}
		var busy bool
		e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM allocation_lines WHERE allocation_id=$1 AND (released_minor>0 OR state IN ('DISPUTED','HELD','REVERSED','CORRECTED') OR EXISTS(SELECT 1 FROM financial_cases c WHERE c.line_id=allocation_lines.line_id) OR EXISTS(SELECT 1 FROM refund_attempts r WHERE r.line_id=allocation_lines.line_id)))`, old.ID).Scan(&busy)
		if e != nil {
			return old, e
		}
		if busy {
			return old, core.Fail(409, "RELEASED_OR_HELD_CORRECTION_REQUIRES_REVIEW")
		}
		if e = s.reverseAllocation(ctx, tx, old, in.CorrectionRef, policy.Version); e != nil {
			return old, e
		}
	}
	a := Allocation{ID: ids.New(), IntentID: i.ID, Version: in.Version, QuoteID: q.ID, PolicyID: q.PolicyID, PoolID: i.PoolID, Currency: i.Currency, LegalEntity: i.LegalEntity, Lines: []AllocationLine{}}
	comps := map[string]Component{}
	for _, c := range q.Components {
		comps[c.Ref] = c
	}
	totals := map[string]int64{}
	authorityTotals := map[ids.ID]int64{}
	owners := map[string][]struct {
		amount int64
		bps    int
	}{}
	entries := []core.Entry{}
	f, _ := family(policy.Key)
	pending, e := s.Account(ctx, tx, &i.WalletID, i.PoolID, "PAYMENT_PENDING", i.LegalEntity, i.Currency, "")
	if e != nil {
		return a, e
	}
	lines, e := s.policyCommission(ctx, tx, q, i, policy, in.Lines)
	if e != nil {
		return a, e
	}
	for _, l := range lines {
		c, ok := comps[l.ComponentRef]
		if !ok || l.AmountMinor <= 0 || l.Currency != i.Currency || !has([]string{"BENEFICIARY", "PLATFORM", "DEPOSIT", "RESERVE", "TAX", "PROCESSING"}, l.Kind) {
			return a, fail("ALLOCATION_COMPONENT_MISMATCH")
		}
		if l.AmountMinor > c.AmountMinor-totals[c.Ref] {
			return a, fail("OVER_ALLOCATION")
		}
		totals[c.Ref] += l.AmountMinor
		var auth Authority
		var b []byte
		var issuer string
		e = tx.QueryRow(ctx, `SELECT snapshot,source_service FROM beneficiary_authorities WHERE authority_id=$1 AND NOT revoked AND expires_at>now() FOR SHARE`, l.AuthorityID).Scan(&b, &issuer)
		if e != nil {
			return a, core.Fail(403, "CURRENT_BENEFICIARY_AUTHORITY_REQUIRED")
		}
		if e = decode(b, &auth); e != nil {
			return a, e
		}
		if issuer == "" || auth.BusinessRef != q.BusinessRef || auth.Currency != i.Currency || auth.LegalEntity != i.LegalEntity || l.AmountMinor > auth.MaxMinor || (!has(auth.Components, c.Kind) && !(c.Kind == "RENT" && has(auth.Components, "MANAGER_FEE"))) {
			return a, core.Fail(403, "BENEFICIARY_ENTITLEMENT_MISMATCH")
		}
		if l.AmountMinor > auth.MaxMinor-authorityTotals[auth.ID] {
			return a, core.Fail(403, "BENEFICIARY_ENTITLEMENT_LIMIT")
		}
		authorityTotals[auth.ID] += l.AmountMinor
		if finance.CommerceCategory(f.Key) && l.Kind == "BENEFICIARY" && (c.Beneficiary == nil || *c.Beneficiary != auth.ID) {
			return a, fail("COMMERCE_ENTITLEMENT_MISMATCH")
		}
		if finance.CommerceCategory(f.Key) && l.Kind == "PLATFORM" {
			if issuer != string(platform.PaymentService) || c.FeeMinor <= 0 || c.FeeMinor != l.AmountMinor {
				return a, fail("COMMISSION_IS_POLICY_DEFINED")
			}
		} else if !commerceEntitlement(f.Key, c.Kind, l.Kind, auth) {
			return a, fail("COMMERCE_ENTITLEMENT_MISMATCH")
		}
		if l.Kind == "BENEFICIARY" && !has(f.Roles, auth.Role) {
			return a, fail("CATEGORY_BENEFICIARY_MISMATCH")
		}
		if has([]string{"MANAGER", "MANAGEMENT_COMPANY"}, auth.Role) && l.Kind != "BENEFICIARY" {
			return a, fail("MANAGER_FEE_ONLY")
		}
		if auth.WalletID != nil {
			if e = s.currentWallet(ctx, tx, *auth.WalletID, auth.LegalPartyRef); e != nil {
				return a, e
			}
		}
		if has([]string{"OWNER", "CO_OWNER", "CORPORATE_OWNER"}, auth.Role) && l.Kind == "BENEFICIARY" {
			owners[c.Ref] = append(owners[c.Ref], struct {
				amount int64
				bps    int
			}{l.AmountMinor, auth.OwnershipBPS})
		}
		wallet := auth.WalletID
		kind := "PROTECTED"
		target := "AVAILABLE"
		switch l.Kind {
		case "PLATFORM":
			if auth.Role != "PLATFORM" {
				return a, fail("PLATFORM_FEE_AUTHORITY_REQUIRED")
			}
			wallet = nil
			kind = "SETTLEMENT_CONTROL"
			target = "REVENUE"
		case "DEPOSIT":
			if c.Recurrence != "REFUNDABLE_DEPOSIT" {
				return a, fail("DEPOSIT_MUST_BE_SEPARATE")
			}
			wallet = &i.WalletID
			kind = "DEPOSIT"
			target = ""
		case "RESERVE", "TAX":
			wallet = nil
			kind = "RESERVE"
			target = ""
		case "PROCESSING":
			if c.Kind != "PROCESSING" {
				return a, fail("PROCESSING_TREATMENT_MISMATCH")
			}
			wallet = nil
			kind = "PROCESSING_EXPENSE"
			target = ""
		}
		if c.Recurrence == "REFUNDABLE_DEPOSIT" && l.Kind != "DEPOSIT" {
			return a, fail("DEPOSIT_MUST_BE_SEPARATE")
		}
		if kind == "PROTECTED" && wallet == nil {
			return a, fail("BENEFICIARY_WALLET_REQUIRED")
		}
		line := AllocationLine{ID: ids.New(), LineInput: l, WalletID: wallet, State: "PROTECTED"}
		dimension := "allocation:" + line.ID.String()
		protected, e := s.Account(ctx, tx, wallet, i.PoolID, kind, i.LegalEntity, i.Currency, dimension)
		if e != nil {
			return a, e
		}
		var available *ids.ID
		if target != "" {
			id, e := s.Account(ctx, tx, wallet, i.PoolID, target, i.LegalEntity, i.Currency, dimension)
			if e != nil {
				return a, e
			}
			available = &id
		}
		_, e = tx.Exec(ctx, `INSERT INTO allocation_lines(line_id,allocation_id,authority_id,wallet_id,amount_minor,snapshot,protected_account_id,available_account_id,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'PROTECTED')`, line.ID, a.ID, l.AuthorityID, wallet, l.AmountMinor, raw(line), protected, available)
		// Header is inserted after posting; the FK is deferred within this transaction.
		if e != nil {
			return a, e
		}
		entries = append(entries, core.Entry{AccountID: protected, Side: "CREDIT", AmountMinor: l.AmountMinor})
		a.Lines = append(a.Lines, line)
	}
	for ref, c := range comps {
		if totals[ref] != c.AmountMinor {
			return a, fail("UNEXPLAINED_ALLOCATION_RESIDUAL")
		}
	}
	for _, xs := range owners {
		var total int64
		var bps int
		for _, x := range xs {
			total += x.amount
			bps += x.bps
		}
		if bps != 10000 {
			return a, fail("COOWNER_PERCENTAGES_NOT_RECONCILED")
		}
		for _, x := range xs {
			expected, e := mul(total, x.bps)
			if e != nil || expected != x.amount {
				return a, fail("COOWNER_SHARE_MISMATCH")
			}
		}
	}
	entries = append(entries, core.Entry{AccountID: pending, Side: "DEBIT", AmountMinor: i.AmountMinor})
	journal, e := s.PostTx(ctx, tx, core.Posting{OperationRef: "allocation:" + a.ID.String(), PoolID: i.PoolID, LegalEntity: i.LegalEntity, Currency: i.Currency, PolicyVersion: policy.Version, Authorization: map[string]string{"evidence_ref": q.BusinessRef + ":" + q.QuoteVersion, "approved_by": source}, Entries: entries})
	if e != nil {
		return a, e
	}
	_, e = tx.Exec(ctx, `INSERT INTO allocation_snapshots(allocation_id,intent_id,version,supersedes_id,fingerprint,snapshot,journal_id) VALUES($1,$2,$3,$4,$5,$6,$7)`, a.ID, i.ID, in.Version, in.SupersedesID, core.Fingerprint(in), raw(a), journal)
	if e != nil {
		return a, e
	}
	if e = s.Emit(ctx, tx, "finance.allocation_created.v1", "allocation", a.ID, a); e != nil {
		return a, e
	}
	var obligation ids.ID
	if err := tx.QueryRow(ctx, `SELECT obligation_id FROM rent_obligations WHERE quote_id=$1 AND stream='RENT'`, q.ID).Scan(&obligation); err == nil {
		if e = s.Emit(ctx, tx, "finance.rent_split_pending.v1", "rent_obligation", obligation, map[string]any{"obligation_id": obligation, "intent_id": i.ID, "allocation_id": a.ID, "amount_minor": i.AmountMinor, "currency": i.Currency}); e != nil {
			return a, e
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return a, err
	}
	if e = s.Audit(ctx, tx, "allocation.accepted", a.ID.String(), in); e != nil {
		return a, e
	}
	return a, nil
}
func decode(b []byte, v any) error { return json.Unmarshal(b, v) }
func (s *Service) currentWallet(ctx context.Context, tx pgx.Tx, id ids.ID, party string) error {
	var ok bool
	e := tx.QueryRow(ctx, `SELECT true FROM wallets w JOIN financial_identities i USING(identity_id) JOIN verification_refs v USING(identity_id) WHERE wallet_id=$1 AND i.legal_party_ref=$2 AND i.state='ACTIVE' AND NOT EXISTS(SELECT 1 FROM wallet_controls c WHERE c.wallet_id=w.wallet_id AND c.state<>'ACTIVE') AND v.state='VERIFIED' AND v.expires_at>now() FOR SHARE OF v`, id, party).Scan(&ok)
	if errors.Is(e, pgx.ErrNoRows) {
		return core.Fail(403, "VERIFIED_BENEFICIARY_REQUIRED")
	}
	if e != nil {
		return e
	}
	if !ok {
		return core.Fail(403, "VERIFIED_BENEFICIARY_REQUIRED")
	}
	return nil
}
func (s *Service) reverseAllocation(ctx context.Context, tx pgx.Tx, a Allocation, evidence, policy string) error {
	var journal ids.ID
	if e := tx.QueryRow(ctx, `SELECT journal_id FROM allocation_snapshots WHERE allocation_id=$1`, a.ID).Scan(&journal); e != nil {
		return e
	}
	rows, e := tx.Query(ctx, `SELECT account_id,CASE side WHEN 'DEBIT' THEN 'CREDIT' ELSE 'DEBIT' END,amount_minor FROM journal_entries WHERE journal_id=$1 ORDER BY entry_id`, journal)
	if e != nil {
		return e
	}
	entries := []core.Entry{}
	for rows.Next() {
		var x core.Entry
		if e = rows.Scan(&x.AccountID, &x.Side, &x.AmountMinor); e != nil {
			rows.Close()
			return e
		}
		entries = append(entries, x)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	_, e = s.PostTx(ctx, tx, core.Posting{OperationRef: "allocation-correction:" + a.ID.String(), PoolID: a.PoolID, LegalEntity: a.LegalEntity, Currency: a.Currency, PolicyVersion: policy, Authorization: map[string]string{"evidence_ref": evidence, "approved_by": "source-correction"}, Entries: entries, ReversesID: &journal})
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `UPDATE allocation_lines SET state='CORRECTED' WHERE allocation_id=$1`, a.ID)
	return e
}

// managerFeeComponents are the MANAGER_FEE family components a manager is
// paid for.
var managerFeeComponents = []string{"MANAGER_FEE", "INSPECTION", "BOOKING", "SERVICE"}

// professionalFeeComponents are the PROFESSIONAL_SERVICE fees a commission
// applies to. A recharged expense is cost, so it carries none.
var professionalFeeComponents = []string{"RETAINER", "APPOINTMENT", "MILESTONE", "REPORT", "VISIT"}

// commissioned are the fee components of a family whose commission is one
// policy-wide rate, or nothing.
func commissioned(family string) []string {
	switch family {
	case "MANAGER_FEE":
		return managerFeeComponents
	case "PROFESSIONAL_SERVICE":
		return professionalFeeComponents
	}
	return nil
}

// platformFee is a subscription fee owed to the platform itself. Its payer's
// service names no beneficiary; Payment posts the whole locked amount.
func platformFee(q Quote, p Policy) bool {
	for _, c := range q.Components {
		if c.Kind != "SUBSCRIPTION" || c.Beneficiary != nil {
			return false
		}
	}
	return p.Key == "PROMOTION_SUBSCRIPTION" && len(q.Components) > 0
}

// policyCommission applies locked commerce fees or adds the platform commission of a MANAGER_FEE
// allocation. The commission is the Admin-authored policy's
// owner_commission_bps of each fee component (rounded down, the remainder
// stays with the manager), never a caller-chosen amount: the caller
// allocates only the manager's share and payment-service posts the
// commission to a payment-service-issued PLATFORM authority scoped to the
// business. Without a configured commission the lines are unchanged.
func (s *Service) policyCommission(ctx context.Context, tx pgx.Tx, q Quote, i finance.Intent, policy Policy, in []LineInput) ([]LineInput, error) {
	commerce := finance.CommerceCategory(policy.Key)
	whole := len(in) == 0 && platformFee(q, policy)
	if !commerce && !whole && (commissioned(policy.Key) == nil || policy.CommissionBPS <= 0) {
		return in, nil
	}
	out := append([]LineInput(nil), in...)
	for _, l := range in {
		if l.Kind == "PLATFORM" || (commerce && l.Kind == "TAX") || ((policy.Key == "VENDOR_RENTAL" || projectDeposit(q)) && l.Kind == "DEPOSIT") {
			return nil, fail("COMMISSION_IS_POLICY_DEFINED")
		}
	}
	var authority ids.ID
	for _, c := range q.Components {
		kind := "PLATFORM"
		commission := c.FeeMinor
		// The payer deposit remains a segregated liability. Its amount comes only
		// from the immutable rental or project quote.
		if (policy.Key == "VENDOR_RENTAL" || projectDeposit(q)) && c.Kind == "DEPOSIT" {
			kind = "DEPOSIT"
			commission = c.AmountMinor
		}
		if commerce && c.Kind == "TAX" {
			kind = "TAX"
			commission = c.AmountMinor
		}
		if whole {
			commission = c.AmountMinor
		} else if !commerce {
			if !has(commissioned(policy.Key), c.Kind) {
				continue
			}
			x := new(big.Int).Mul(big.NewInt(c.AmountMinor), big.NewInt(int64(policy.CommissionBPS)))
			x.Quo(x, big.NewInt(10000))
			commission = x.Int64()
		}
		if commission <= 0 {
			continue
		}
		if authority.IsZero() {
			var err error
			if authority, err = s.platformAuthority(ctx, tx, policy.Key, q, i, commerce); err != nil {
				return nil, err
			}
		}
		out = append(out, LineInput{AuthorityID: authority, ComponentRef: c.Ref, Kind: kind, AmountMinor: commission, Currency: q.Currency})
	}
	return out, nil
}

// platformAuthority returns (creating once) the payment-service-issued
// PLATFORM authority for a business's policy-defined commission.
func (s *Service) platformAuthority(ctx context.Context, tx pgx.Tx, family string, q Quote, i finance.Intent, commerce bool) (ids.ID, error) {
	var id ids.ID
	evidence := "policy:" + q.PolicyID.String()
	components := commissioned(family)
	if family == "PROMOTION_SUBSCRIPTION" {
		components = []string{"SUBSCRIPTION"}
	}
	if commerce {
		evidence = "quote:" + q.ID.String()
		components = nil
		for _, c := range q.Components {
			if c.FeeMinor > 0 || c.Kind == "TAX" || c.Kind == "DEPOSIT" {
				components = append(components, c.Kind)
			}
		}
	}
	err := tx.QueryRow(ctx, `SELECT authority_id FROM beneficiary_authorities WHERE source_service=$1 AND business_ref=$2 AND NOT revoked AND snapshot->>'role'='PLATFORM' AND snapshot->>'evidence_ref'=$3`, string(platform.PaymentService), q.BusinessRef, evidence).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	a := Authority{ID: ids.New(), Domain: q.Domain, BusinessRef: q.BusinessRef, LegalPartyRef: "platform:" + i.LegalEntity, Role: "PLATFORM", Currency: q.Currency,
		LegalEntity: i.LegalEntity, Components: components, EvidenceRef: evidence, MaxMinor: q.AmountMinor, ExpiresAt: time.Now().AddDate(1, 0, 0)}
	if _, err = tx.Exec(ctx, `INSERT INTO beneficiary_authorities(authority_id,source_service,business_ref,wallet_id,fingerprint,snapshot,expires_at) VALUES($1,$2,$3,NULL,$4,$5,$6)`,
		a.ID, string(platform.PaymentService), a.BusinessRef, core.Fingerprint(a), raw(a), a.ExpiresAt); err != nil {
		return id, err
	}
	return a.ID, s.Audit(ctx, tx, "beneficiary.platform_commission_authorized", a.ID.String(), a)
}
