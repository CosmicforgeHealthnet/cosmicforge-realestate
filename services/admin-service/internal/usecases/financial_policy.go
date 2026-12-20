package usecases

// Financial-policy authoring for the Payment Service.
//
// Authority split: Admin owns the governed authoring workflow (drafts,
// versioning, maker-checker approval with TOTP step-up, activation and
// revocation requests, immutable history, audit and events). The Payment
// Service is the sole authority that records, applies and enforces policy:
// Admin never writes Payment's database. Every effect is a signed Payment
// API call (PutPolicy / deactivation) followed by an authoritative readback,
// and a version is marked ACTIVE, SUPERSEDED or REVOKED only when that
// readback confirms it. An unknown outcome (timeout, 5xx, Payment down)
// leaves the version in a *_PENDING_READBACK state that the worker sweep
// reconciles by readback; success is never assumed.
//
// The Admin version id is the Payment policy_id, and the exact Payment
// payload is frozen before the first call, so every retry (the same
// request, a concurrent activator or the sweep) is byte-identical and
// Payment records at most one version (PutPolicy is idempotent per id).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Financial-policy roles (granted by a supervisor with MFA or by bootstrap).
const (
	RoleFinancePolicyAuthor   = "FINANCE_POLICY_AUTHOR"
	RoleFinancePolicyApprover = "FINANCE_POLICY_APPROVER"
)

// Financial-policy states.
const (
	fpDraft              = "DRAFT"
	fpPendingApproval    = "PENDING_APPROVAL"
	fpRejected           = "REJECTED"
	fpApproved           = "APPROVED"
	fpActivationPending  = "ACTIVATION_PENDING_READBACK"
	fpActive             = "ACTIVE"
	fpActivationFailed   = "ACTIVATION_FAILED"
	fpSuperseded         = "SUPERSEDED"
	fpRevocationApproval = "REVOCATION_PENDING_APPROVAL"
	fpRevocationPending  = "REVOCATION_PENDING_READBACK"
	fpRevoked            = "REVOKED"
)

const eventFinancialPolicy = "admin.financial_policy.updated.v1"

// maxThresholdMinor bounds money thresholds (well inside int64 and JSON
// exact-integer range).
const maxThresholdMinor = int64(1_000_000_000_000_000)

var (
	codePattern         = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,63}$`)
	jurisdictionPattern = regexp.MustCompile(`^[A-Z]{2}(-[A-Za-z0-9]{1,16})?$`)
	refPattern          = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._:/@+-]{0,199}$`)
)

type ComponentFee struct {
	Categories  []domainkit.CategoryRate `json:"category_rates,omitempty"`
	Component   string                   `json:"component"`
	Bearer      string                   `json:"bearer"`
	Base        string                   `json:"base"`
	Rate        money.Rate               `json:"rate"`
	ContractRef string                   `json:"contract_ref"`
}

// PolicyTerms are the Payment policy terms authored in Admin.
type PolicyTerms struct {
	CancellationRef        string         `json:"cancellation_policy_ref"`
	RefundRef              string         `json:"refund_policy_ref"`
	DisputeRef             string         `json:"dispute_policy_ref"`
	AdjustmentRef          string         `json:"adjustment_policy_ref"`
	Conditions             []string       `json:"release_conditions"`
	EvidenceServices       []string       `json:"evidence_services"`
	Schedules              []string       `json:"schedules"`
	RequiresCustody        bool           `json:"requires_custody"`
	HumanReview            bool           `json:"human_review"`
	PartnerApprovalRef     string         `json:"partner_approval_ref"`
	ComponentTaxes         []ComponentFee `json:"component_taxes,omitempty"`
	ComponentFees          []ComponentFee `json:"component_fees,omitempty"`
	CommissionBPS          int            `json:"owner_commission_bps"`
	CommissionContractRef  string         `json:"commission_contract_ref"`
	WithdrawalLimitMinor   int64          `json:"withdrawal_limit_minor"`
	DualApprovalAboveMinor int64          `json:"dual_approval_above_minor"`
	AllowSelfCertification bool           `json:"allow_self_certification"`
}

// paymentPolicy mirrors the Payment Service Policy contract
// (contracts/internal/openapi/payment-service.yaml#/components/schemas/Policy).
type paymentPolicy struct {
	AllowSelfCertification bool           `json:"allow_self_certification"`
	ID                     ids.ID         `json:"policy_id"`
	Key                    string         `json:"policy_key"`
	Version                string         `json:"version"`
	Jurisdiction           string         `json:"jurisdiction"`
	Currency               string         `json:"currency"`
	ContractType           string         `json:"contract_type"`
	Product                string         `json:"product"`
	EffectiveFrom          time.Time      `json:"effective_from"`
	EffectiveUntil         *time.Time     `json:"effective_until,omitempty"`
	Active                 bool           `json:"active"`
	ApprovalRef            string         `json:"approval_ref"`
	CancellationRef        string         `json:"cancellation_policy_ref"`
	RefundRef              string         `json:"refund_policy_ref"`
	DisputeRef             string         `json:"dispute_policy_ref"`
	AdjustmentRef          string         `json:"adjustment_policy_ref"`
	Conditions             []string       `json:"release_conditions"`
	EvidenceServices       []string       `json:"evidence_services"`
	Schedules              []string       `json:"schedules"`
	RequiresCustody        bool           `json:"requires_custody"`
	HumanReview            bool           `json:"human_review"`
	PartnerApprovalRef     string         `json:"partner_approval_ref"`
	ComponentTaxes         []ComponentFee `json:"component_taxes,omitempty"`
	ComponentFees          []ComponentFee `json:"component_fees,omitempty"`
	CommissionBPS          int            `json:"owner_commission_bps"`
	CommissionContractRef  string         `json:"commission_contract_ref"`
	WithdrawalLimitMinor   int64          `json:"withdrawal_limit_minor"`
	DualApprovalAboveMinor int64          `json:"dual_approval_above_minor"`
	SupersedesPolicyID     *ids.ID        `json:"supersedes_policy_id,omitempty"`
}

// normalized returns a comparable JSON form (UTC instants).
func (p paymentPolicy) normalized() string {
	p.EffectiveFrom = p.EffectiveFrom.UTC()
	if p.EffectiveUntil != nil {
		u := p.EffectiveUntil.UTC()
		p.EffectiveUntil = &u
	}
	for _, s := range []*[]string{&p.Conditions, &p.EvidenceServices, &p.Schedules} {
		if *s == nil {
			*s = []string{}
		}
	}
	b, _ := json.Marshal(p)
	return string(b)
}

type paymentDeactivation struct {
	ID          ids.ID    `json:"decision_id"`
	PolicyID    ids.ID    `json:"policy_id"`
	EffectiveAt time.Time `json:"effective_at"`
	EvidenceRef string    `json:"evidence_ref"`
}

// paymentFamily is the Payment policy-family readback.
type paymentFamily struct {
	FeeComponents []string `json:"fee_components,omitempty"`
	Key           string   `json:"policy_key"`
	Conditions    []string `json:"release_conditions"`
	Regulated     bool     `json:"regulated_partner_required"`
	Enabled       bool     `json:"enabled"`
}

// FinancialPolicy is one authored policy version.
type FinancialPolicy struct {
	ID                    ids.ID         `json:"id"`
	PolicyKey             string         `json:"policy_key"`
	Jurisdiction          string         `json:"jurisdiction"`
	Currency              string         `json:"currency"`
	ContractType          string         `json:"contract_type"`
	Product               string         `json:"product"`
	VersionLabel          string         `json:"version_label"`
	EffectiveFrom         time.Time      `json:"effective_from"`
	EffectiveUntil        *time.Time     `json:"effective_until"`
	Terms                 PolicyTerms    `json:"terms"`
	ContentDigest         string         `json:"content_digest"`
	State                 string         `json:"state"`
	CreatedBy             ids.ID         `json:"created_by"`
	LastEditedBy          ids.ID         `json:"last_edited_by"`
	SubmittedBy           *ids.ID        `json:"submitted_by"`
	SubmittedVersion      *int64         `json:"submitted_version"`
	ApprovalID            *ids.ID        `json:"approval_id"`
	ApprovedBy            *ids.ID        `json:"approved_by"`
	DecidedAt             *time.Time     `json:"decided_at"`
	DecisionRationale     *string        `json:"decision_rationale"`
	SupersedesID          *ids.ID        `json:"supersedes_id"`
	ActivationPayload     *paymentPolicy `json:"activation_payload"`
	ActivationStartedAt   *time.Time     `json:"activation_started_at"`
	ActivationAttempts    int            `json:"activation_attempts"`
	LastPaymentError      *string        `json:"last_payment_error"`
	ActivatedAt           *time.Time     `json:"activated_at"`
	SupersededBy          *ids.ID        `json:"superseded_by"`
	SupersededEffectiveAt *time.Time     `json:"superseded_effective_at"`
	RevocationRequestedBy *ids.ID        `json:"revocation_requested_by"`
	RevocationReason      *string        `json:"revocation_reason"`
	RevocationRequestedAt *time.Time     `json:"revocation_requested_at"`
	RevocationRequestedEf *time.Time     `json:"revocation_requested_effective_at"`
	RevocationApprovalID  *ids.ID        `json:"revocation_approval_id"`
	RevocationApprovedBy  *ids.ID        `json:"revocation_approved_by"`
	RevocationDecisionID  *ids.ID        `json:"revocation_decision_id"`
	RevocationEffectiveAt *time.Time     `json:"revocation_effective_at"`
	RevokedAt             *time.Time     `json:"revoked_at"`
	Version               int64          `json:"version"`
	CreatedAt             time.Time      `json:"created_at"`
	UpdatedAt             time.Time      `json:"updated_at"`
}

const fpColumns = `id,policy_key,jurisdiction,currency,contract_type,product,version_label,effective_from,effective_until,terms,content_digest,state,created_by,last_edited_by,submitted_by,submitted_version,approval_id,approved_by,decided_at,decision_rationale,supersedes_id,activation_payload,activation_started_at,activation_attempts,last_payment_error,activated_at,superseded_by,superseded_effective_at,revocation_requested_by,revocation_reason,revocation_requested_at,revocation_requested_effective_at,revocation_approval_id,revocation_approved_by,revocation_decision_id,revocation_effective_at,revoked_at,version,created_at,updated_at`

func scanFP(row pgx.Row) (FinancialPolicy, error) {
	var x FinancialPolicy
	var terms, payload []byte
	err := row.Scan(&x.ID, &x.PolicyKey, &x.Jurisdiction, &x.Currency, &x.ContractType, &x.Product, &x.VersionLabel, &x.EffectiveFrom, &x.EffectiveUntil, &terms, &x.ContentDigest, &x.State,
		&x.CreatedBy, &x.LastEditedBy, &x.SubmittedBy, &x.SubmittedVersion, &x.ApprovalID, &x.ApprovedBy, &x.DecidedAt, &x.DecisionRationale, &x.SupersedesID, &payload, &x.ActivationStartedAt,
		&x.ActivationAttempts, &x.LastPaymentError, &x.ActivatedAt, &x.SupersededBy, &x.SupersededEffectiveAt, &x.RevocationRequestedBy, &x.RevocationReason, &x.RevocationRequestedAt,
		&x.RevocationRequestedEf, &x.RevocationApprovalID, &x.RevocationApprovedBy, &x.RevocationDecisionID, &x.RevocationEffectiveAt, &x.RevokedAt, &x.Version, &x.CreatedAt, &x.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return x, apperrors.NotFound("FINANCIAL_POLICY_NOT_FOUND", "Financial policy version not found.")
	}
	if err != nil {
		return x, err
	}
	if err = json.Unmarshal(terms, &x.Terms); err != nil {
		return x, err
	}
	if len(payload) > 0 {
		var p paymentPolicy
		if err = json.Unmarshal(payload, &p); err != nil {
			return x, err
		}
		x.ActivationPayload = &p
	}
	return x, nil
}

func (s *svc) loadFP(ctx context.Context, q database.Querier, id ids.ID, lock bool) (FinancialPolicy, error) {
	sql := `SELECT ` + fpColumns + ` FROM financial_policy_versions WHERE id=$1`
	if lock {
		sql += ` FOR UPDATE`
	}
	return scanFP(q.QueryRow(ctx, sql, id))
}

// --- Payment client -----------------------------------------------------------

func (s *svc) payment() (*httpx.Client, error) {
	if s.deps.Payment == nil {
		return nil, apperrors.Unavailable("The Payment Service is not configured; financial policy authoring is disabled.")
	}
	return s.deps.Payment, nil
}

// definitive reports a Payment response that certainly had no effect
// (a 4xx refusal other than timeout/throttling).
func definitive(err error) bool {
	var re *httpx.RemoteError
	return errors.As(err, &re) && re.Status >= 400 && re.Status < 500 && re.Status != 408 && re.Status != 429
}

func notFound(err error) bool {
	var re *httpx.RemoteError
	return errors.As(err, &re) && re.Status == http.StatusNotFound
}

func describe(err error) string {
	var re *httpx.RemoteError
	if errors.As(err, &re) {
		return fmt.Sprintf("payment-service %d %s", re.Status, re.Code)
	}
	if errors.Is(err, httpx.ErrUnknownOutcome) {
		return "payment-service outcome unknown"
	}
	return "payment-service unavailable"
}

func (s *svc) families(ctx context.Context) ([]paymentFamily, error) {
	c, err := s.payment()
	if err != nil {
		return nil, err
	}
	var out struct {
		Data []paymentFamily `json:"data"`
	}
	if err := c.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/financial-policy-families"}, &out); err != nil {
		return nil, httpx.ToAppError(err)
	}
	return out.Data, nil
}

// readPolicy is the authoritative Payment readback of a policy id.
func (s *svc) readPolicy(ctx context.Context, id ids.ID) (paymentPolicy, bool, error) {
	var out struct {
		Data paymentPolicy `json:"data"`
	}
	c, err := s.payment()
	if err != nil {
		return out.Data, false, err
	}
	err = c.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/financial-policies/" + id.String()}, &out)
	if notFound(err) {
		return out.Data, false, nil
	}
	return out.Data, err == nil, err
}

func (s *svc) readDeactivation(ctx context.Context, id ids.ID) (paymentDeactivation, bool, error) {
	var out struct {
		Data paymentDeactivation `json:"data"`
	}
	c, err := s.payment()
	if err != nil {
		return out.Data, false, err
	}
	err = c.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/financial-policy-deactivations/" + id.String()}, &out)
	if notFound(err) {
		return out.Data, false, nil
	}
	return out.Data, err == nil, err
}

// effective resolves the Payment-effective policy of a scope now (nil when
// Payment has none).
func (s *svc) effective(ctx context.Context, key, jurisdiction, currency, contractType, product string) (*paymentPolicy, error) {
	c, err := s.payment()
	if err != nil {
		return nil, err
	}
	var out struct {
		Data paymentPolicy `json:"data"`
	}
	err = c.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/financial-policies/resolve", Body: map[string]any{"policy_key": key, "jurisdiction": jurisdiction, "currency": currency, "contract_type": contractType, "product": product, "effective_at": s.rt.Now().UTC()}}, &out)
	var re *httpx.RemoteError
	if errors.As(err, &re) && re.Status == http.StatusForbidden && re.Code == "APPROVED_POLICY_PACK_REQUIRED" {
		return nil, nil
	}
	if err != nil {
		return nil, httpx.ToAppError(err)
	}
	return &out.Data, nil
}

// --- Validation ------------------------------------------------------------------

type draftInput struct {
	PolicyKey      string     `json:"policy_key"`
	Jurisdiction   string     `json:"jurisdiction"`
	Currency       string     `json:"currency"`
	ContractType   string     `json:"contract_type"`
	Product        string     `json:"product"`
	VersionLabel   string     `json:"version"`
	EffectiveFrom  time.Time  `json:"effective_from"`
	EffectiveUntil *time.Time `json:"effective_until"`
	Terms          PolicyTerms
	// ExpectedVersion is required when editing a draft.
	ExpectedVersion int64 `json:"expected_version"`
}

// UnmarshalJSON flattens the terms into the draft body (one flat document
// matching the Payment policy fields).
func (d *draftInput) UnmarshalJSON(b []byte) error {
	type scope struct {
		PolicyKey       string     `json:"policy_key"`
		Jurisdiction    string     `json:"jurisdiction"`
		Currency        string     `json:"currency"`
		ContractType    string     `json:"contract_type"`
		Product         string     `json:"product"`
		VersionLabel    string     `json:"version"`
		EffectiveFrom   time.Time  `json:"effective_from"`
		EffectiveUntil  *time.Time `json:"effective_until"`
		ExpectedVersion int64      `json:"expected_version"`
		PolicyTerms
	}
	var v scope
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return err
	}
	*d = draftInput{PolicyKey: v.PolicyKey, Jurisdiction: v.Jurisdiction, Currency: v.Currency, ContractType: v.ContractType, Product: v.Product, VersionLabel: v.VersionLabel,
		EffectiveFrom: v.EffectiveFrom, EffectiveUntil: v.EffectiveUntil, ExpectedVersion: v.ExpectedVersion, Terms: v.PolicyTerms}
	return nil
}

// normalize canonicalises times (UTC, whole seconds: stable through the
// database and byte-identical across activation retries) and lists.
func (d *draftInput) normalize() {
	d.EffectiveFrom = d.EffectiveFrom.UTC().Truncate(time.Second)
	if d.EffectiveUntil != nil {
		u := d.EffectiveUntil.UTC().Truncate(time.Second)
		d.EffectiveUntil = &u
	}
	for _, l := range []*[]string{&d.Terms.Conditions, &d.Terms.EvidenceServices, &d.Terms.Schedules} {
		v := slices.Clone(*l)
		for i := range v {
			v[i] = strings.TrimSpace(v[i])
		}
		slices.Sort(v)
		*l = slices.Compact(v)
		if *l == nil {
			*l = []string{}
		}
	}
}

func (d draftInput) digest() string {
	b, _ := json.Marshal(map[string]any{"policy_key": d.PolicyKey, "jurisdiction": d.Jurisdiction, "currency": d.Currency, "contract_type": d.ContractType, "product": d.Product,
		"version": d.VersionLabel, "effective_from": d.EffectiveFrom, "effective_until": d.EffectiveUntil, "terms": d.Terms})
	return security.SHA256Hex(b)
}

func fromPolicy(x FinancialPolicy) draftInput {
	return draftInput{PolicyKey: x.PolicyKey, Jurisdiction: x.Jurisdiction, Currency: x.Currency, ContractType: x.ContractType, Product: x.Product, VersionLabel: x.VersionLabel,
		EffectiveFrom: x.EffectiveFrom.UTC(), EffectiveUntil: x.EffectiveUntil, Terms: x.Terms}
}

// Match Payment's release evidence authorities. Recognizing a transport
// issuer (including Property Operations) cannot grant financial authority.
func releaseEvidenceService(service string) bool {
	switch platform.Service(service) {
	case platform.IndividualOwnerService, platform.BusinessOperationsService, platform.MarketplaceService,
		platform.PropertyManagerService, platform.ArtisanService, platform.ProfessionalServicesService,
		platform.AdminService, platform.VerificationService:
		return true
	}
	return false
}

// validate checks a draft against Payment's family readback and the
// Payment policy rules, returning every problem (empty = valid).
func validate(d draftInput, families []paymentFamily) []apperrors.Detail {
	var out []apperrors.Detail
	add := func(field, code, msg string) {
		out = append(out, apperrors.Detail{Field: field, Code: code, Message: msg})
	}
	var fam *paymentFamily
	for i := range families {
		if families[i].Key == d.PolicyKey {
			fam = &families[i]
		}
	}
	if fam == nil {
		add("policy_key", "UNKNOWN_POLICY_FAMILY", "The policy key is not a Payment policy family.")
	}
	if !jurisdictionPattern.MatchString(d.Jurisdiction) {
		add("jurisdiction", "INVALID_JURISDICTION", "Jurisdiction must be an ISO 3166-1 alpha-2 code, optionally with a region suffix.")
	}
	if _, err := money.ParseCurrency(d.Currency); err != nil || d.Currency != strings.ToUpper(d.Currency) {
		add("currency", "INVALID_CURRENCY", "Currency must be an ISO 4217 code.")
	}
	if !codePattern.MatchString(d.ContractType) {
		add("contract_type", "INVALID_CONTRACT_TYPE", "Contract type must be an upper-case code.")
	}
	if !codePattern.MatchString(d.Product) {
		add("product", "INVALID_PRODUCT", "Product must be an upper-case code.")
	}
	if l := len(d.VersionLabel); l < 1 || l > 64 || !refPattern.MatchString(d.VersionLabel) {
		add("version", "INVALID_VERSION_LABEL", "A version label of 1-64 safe characters is required.")
	}
	if d.EffectiveFrom.IsZero() || d.EffectiveFrom.Year() < 2000 {
		add("effective_from", "EFFECTIVE_FROM_REQUIRED", "An effective-from instant is required.")
	}
	if d.EffectiveUntil != nil && !d.EffectiveUntil.After(d.EffectiveFrom) {
		add("effective_until", "INVALID_POLICY_WINDOW", "Effective-until must be after effective-from.")
	}
	t := d.Terms
	for field, v := range map[string]string{"cancellation_policy_ref": t.CancellationRef, "refund_policy_ref": t.RefundRef, "dispute_policy_ref": t.DisputeRef, "adjustment_policy_ref": t.AdjustmentRef} {
		if !refPattern.MatchString(v) {
			add(field, "POLICY_REFERENCE_REQUIRED", "An approved policy reference is required.")
		}
	}
	if len(t.Conditions) == 0 || len(t.Conditions) > 20 {
		add("release_conditions", "RELEASE_CONDITIONS_REQUIRED", "1-20 release conditions are required.")
	}
	for _, c := range t.Conditions {
		if fam != nil && !slices.Contains(fam.Conditions, c) {
			add("release_conditions", "CATEGORY_CONDITION_MISMATCH", "Condition "+c+" is not permitted for "+fam.Key+".")
		}
	}
	if len(t.EvidenceServices) == 0 || len(t.EvidenceServices) > 10 {
		add("evidence_services", "EVIDENCE_SERVICES_REQUIRED", "1-10 evidence services are required.")
	}
	for _, e := range t.EvidenceServices {
		if !releaseEvidenceService(e) {
			add("evidence_services", "BUSINESS_EVIDENCE_SERVICE_REQUIRED", "Service "+e+" cannot attest release evidence.")
		}
		if e == string(platform.BusinessOperationsService) && slices.Contains(t.Conditions, "INDEPENDENT_CERTIFICATION") && !t.AllowSelfCertification {
			add("evidence_services", "INDEPENDENT_CERTIFIER_REQUIRED", "Independent certification cannot be self-certified by Business.")
		}
	}
	if len(t.Schedules) == 0 || len(t.Schedules) > 10 {
		add("schedules", "SCHEDULES_REQUIRED", "1-10 schedules are required.")
	}
	for _, sc := range t.Schedules {
		if !codePattern.MatchString(sc) {
			add("schedules", "INVALID_SCHEDULE", "Schedules must be upper-case codes.")
		}
	}
	if fam != nil && fam.Regulated && !refPattern.MatchString(t.PartnerApprovalRef) {
		add("partner_approval_ref", "PARTNER_APPROVAL_REQUIRED", "A regulated family requires a partner approval reference.")
	}
	if t.PartnerApprovalRef != "" && !refPattern.MatchString(t.PartnerApprovalRef) {
		add("partner_approval_ref", "INVALID_REFERENCE", "Invalid partner approval reference.")
	}
	if fam != nil && len(fam.FeeComponents) > 0 && t.CommissionBPS != 0 {
		add("owner_commission_bps", "COMPONENT_FEE_REQUIRED", "Use component fees for commerce.")
	}
	seenFees := map[string]bool{}
	for _, fee := range t.ComponentFees {
		_, rateErr := fee.Rate.Apply(0)
		if fam == nil || rateErr != nil || fee.Rate.BPS == 0 || !refPattern.MatchString(fee.ContractRef) || fee.Bearer != "BENEFICIARY" || fee.Base != "COMPONENT_GROSS" || !slices.Contains(fam.FeeComponents, fee.Component) || seenFees[fee.Component] || !domainkit.ValidCategoryRates(d.PolicyKey, d.ContractType, d.Product, fee.Component, fee.Categories) {
			add("component_fees", "INVALID_COMPONENT_FEE", "Each eligible component needs a single valid, contracted beneficiary rate on gross.")
		}
		seenFees[fee.Component] = true
	}
	seenTaxes := map[string]bool{}
	for _, fee := range t.ComponentTaxes {
		_, rateErr := fee.Rate.Apply(0)
		if fam == nil || rateErr != nil || !refPattern.MatchString(fee.ContractRef) || fee.Bearer != "PAYER" || fee.Base != "COMPONENT_GROSS" || !slices.Contains(fam.FeeComponents, fee.Component) || seenTaxes[fee.Component] || !domainkit.ValidCategoryRates(d.PolicyKey, d.ContractType, d.Product, fee.Component, fee.Categories) {
			add("component_taxes", "INVALID_COMPONENT_TAX", "Each eligible component needs a single valid, contracted payer tax rate on gross.")
		}
		seenTaxes[fee.Component] = true
	}
	if t.CommissionBPS < 0 || t.CommissionBPS > 10000 {
		add("owner_commission_bps", "COMMISSION_BPS_OUT_OF_RANGE", "Commission must be 0-10000 basis points.")
	}
	if t.CommissionBPS > 0 && !refPattern.MatchString(t.CommissionContractRef) {
		add("commission_contract_ref", "COMMISSION_CONTRACT_REQUIRED", "A commission needs its contract reference.")
	}
	if t.CommissionBPS == 0 && t.CommissionContractRef != "" {
		add("commission_contract_ref", "COMMISSION_CONTRACT_WITHOUT_COMMISSION", "A commission contract reference needs a commission.")
	}
	if t.WithdrawalLimitMinor < 0 || t.WithdrawalLimitMinor > maxThresholdMinor {
		add("withdrawal_limit_minor", "WITHDRAWAL_LIMIT_OUT_OF_RANGE", "The withdrawal limit must be 0 (withdrawals disabled) or a positive minor-unit amount.")
	}
	if t.DualApprovalAboveMinor < 0 || t.DualApprovalAboveMinor > maxThresholdMinor {
		add("dual_approval_above_minor", "DUAL_APPROVAL_OUT_OF_RANGE", "The dual-approval threshold must be 0 (none) or a positive minor-unit amount.")
	}
	if t.WithdrawalLimitMinor > 0 && t.DualApprovalAboveMinor > t.WithdrawalLimitMinor {
		add("dual_approval_above_minor", "DUAL_APPROVAL_ABOVE_LIMIT", "A dual-approval threshold above the withdrawal limit could never apply.")
	}
	return out
}

func invalid(problems []apperrors.Detail) error {
	return apperrors.New(http.StatusUnprocessableEntity, "FINANCIAL_POLICY_INVALID", "The financial policy is not valid.").WithDetails(problems...)
}

// --- Events and audit ---------------------------------------------------------------

func (s *svc) fpChange(ctx context.Context, tx pgx.Tx, id ids.ID, action, operation string, meta map[string]any) (domainkit.Change, error) {
	x, err := s.loadFP(ctx, tx, id, false)
	if err != nil {
		return domainkit.Change{}, err
	}
	ev, err := s.rt.Event(ctx, eventFinancialPolicy, "financial_policy", id, map[string]any{"policy_version_id": x.ID, "payment_policy_id": x.ID, "policy_key": x.PolicyKey, "jurisdiction": x.Jurisdiction,
		"currency": x.Currency, "contract_type": x.ContractType, "product": x.Product, "version_label": x.VersionLabel, "state": x.State, "operation": operation, "version": x.Version,
		"content_digest": x.ContentDigest, "approval_id": x.ApprovalID, "supersedes_id": x.SupersedesID, "superseded_by": x.SupersededBy})
	if err != nil {
		return domainkit.Change{}, err
	}
	return domainkit.Change{Body: x, Audit: &audit.Event{Action: action, TargetType: "financial_policy", TargetID: id, Changes: map[string]any{"state": x.State, "version": x.Version}, Metadata: meta},
		Events: []events.Envelope{ev}}, nil
}

// commitChange records audit and outbox of a change built inside tx.
func (s *svc) commitChange(ctx context.Context, tx pgx.Tx, id ids.ID, action, operation string, meta map[string]any) (FinancialPolicy, error) {
	ch, err := s.fpChange(ctx, tx, id, action, operation, meta)
	if err != nil {
		return FinancialPolicy{}, err
	}
	if err = s.rt.Commit(ctx, tx, ch); err != nil {
		return FinancialPolicy{}, err
	}
	return ch.Body.(FinancialPolicy), nil
}

func actorOrNil(ctx context.Context) *ids.ID {
	if a, ok := domainkit.AccountFrom(ctx); ok {
		return &a.ID
	}
	return nil
}

// --- Reads ---------------------------------------------------------------------

func (s *svc) listFinancialPolicies(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT `+fpColumns+` FROM financial_policy_versions WHERE ($1='' OR state=$1) AND ($2='' OR policy_key=$2) AND ($3='' OR jurisdiction=$3) ORDER BY created_at DESC LIMIT 200`, q.Get("state"), q.Get("policy_key"), q.Get("jurisdiction"))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (FinancialPolicy, error) { return scanFP(row) })
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items})
}

func (s *svc) financialPolicyFamilies(w http.ResponseWriter, r *http.Request) {
	f, err := s.families(r.Context())
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": f, "source": string(platform.PaymentService)})
}

// effectiveFinancialPolicy is the Payment readback of the policy currently
// effective for a scope, with the Admin version that authored it (if any).
func (s *svc) effectiveFinancialPolicy(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p, err := s.effective(r.Context(), q.Get("policy_key"), q.Get("jurisdiction"), q.Get("currency"), q.Get("contract_type"), q.Get("product"))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	out := map[string]any{"payment_policy": p, "admin_version": nil, "managed": false}
	if p != nil {
		if x, err := s.loadFP(r.Context(), s.rt.Pool, p.ID, false); err == nil {
			out["admin_version"], out["managed"] = x, true
		}
	}
	domainkit.Data(w, http.StatusOK, out)
}

func (s *svc) getFinancialPolicy(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	var x FinancialPolicy
	if err == nil {
		x, err = s.loadFP(r.Context(), s.rt.Pool, id, false)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	type approval struct {
		ID            ids.ID    `json:"id"`
		Action        string    `json:"action"`
		Decision      string    `json:"decision"`
		DecidedBy     ids.ID    `json:"decided_by"`
		MakerID       ids.ID    `json:"maker_id"`
		RowVersion    int64     `json:"row_version"`
		ContentDigest string    `json:"content_digest"`
		StepUp        bool      `json:"mfa_step_up"`
		Rationale     string    `json:"rationale"`
		CreatedAt     time.Time `json:"created_at"`
	}
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT id,action,decision,decided_by,maker_id,row_version,content_digest,mfa_step IS NOT NULL,rationale,created_at FROM financial_policy_approvals WHERE policy_version_id=$1 ORDER BY created_at`, id)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	approvals, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (approval, error) {
		var a approval
		return a, row.Scan(&a.ID, &a.Action, &a.Decision, &a.DecidedBy, &a.MakerID, &a.RowVersion, &a.ContentDigest, &a.StepUp, &a.Rationale, &a.CreatedAt)
	})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	out := map[string]any{"policy": x, "approvals": approvals}
	// Payment readback (read-only, best effort: the authoritative record).
	if x.ActivationPayload != nil {
		if p, found, err := s.readPolicy(r.Context(), x.ID); err != nil {
			out["payment_readback_error"] = describe(err)
		} else if found {
			out["payment_policy"] = p
		} else {
			out["payment_policy"] = nil
		}
	}
	domainkit.Data(w, http.StatusOK, out)
}

func (s *svc) financialPolicyHistory(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err == nil {
		_, err = s.loadFP(r.Context(), s.rt.Pool, id, false)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	type entry struct {
		RowVersion int64           `json:"row_version"`
		FromState  *string         `json:"from_state"`
		ToState    string          `json:"to_state"`
		ActorID    *ids.ID         `json:"actor_id"`
		Snapshot   json.RawMessage `json:"snapshot"`
		OccurredAt time.Time       `json:"occurred_at"`
	}
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT row_version,from_state,to_state,actor_id,snapshot,occurred_at FROM financial_policy_history WHERE policy_version_id=$1 ORDER BY id`, id)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (entry, error) {
		var e entry
		var snap []byte
		err := row.Scan(&e.RowVersion, &e.FromState, &e.ToState, &e.ActorID, &snap, &e.OccurredAt)
		e.Snapshot = snap
		return e, err
	})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items})
}

type diffEntry struct {
	Field  string `json:"field"`
	Active any    `json:"active"`
	Draft  any    `json:"draft"`
}

func policyFields(p paymentPolicy) map[string]any {
	m := map[string]any{}
	b, _ := json.Marshal(p)
	_ = json.Unmarshal(b, &m)
	for _, k := range []string{"policy_id", "active", "approval_ref", "supersedes_policy_id"} {
		delete(m, k)
	}
	return m
}

// previewFinancialPolicy is read-only: validation against Payment's family
// readback and a field diff against the Payment-effective policy.
func (s *svc) previewFinancialPolicy(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	var x FinancialPolicy
	if err == nil {
		x, err = s.loadFP(r.Context(), s.rt.Pool, id, false)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	fams, err := s.families(r.Context())
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	d := fromPolicy(x)
	problems := validate(d, fams)
	if problems == nil {
		problems = []apperrors.Detail{}
	}
	active, err := s.effective(r.Context(), x.PolicyKey, x.Jurisdiction, x.Currency, x.ContractType, x.Product)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	draft := policyFields(s.paymentPayload(x, "", nil, x.EffectiveFrom))
	diff := []diffEntry{}
	var activeVersion *FinancialPolicy
	managed := false
	if active != nil {
		cur := policyFields(*active)
		keys := map[string]bool{}
		for k := range draft {
			keys[k] = true
		}
		for k := range cur {
			keys[k] = true
		}
		names := make([]string, 0, len(keys))
		for k := range keys {
			names = append(names, k)
		}
		slices.Sort(names)
		for _, k := range names {
			a, _ := json.Marshal(cur[k])
			b, _ := json.Marshal(draft[k])
			if string(a) != string(b) {
				diff = append(diff, diffEntry{Field: k, Active: cur[k], Draft: draft[k]})
			}
		}
		if v, err := s.loadFP(r.Context(), s.rt.Pool, active.ID, false); err == nil {
			activeVersion, managed = &v, true
		}
	} else {
		for k, v := range draft {
			diff = append(diff, diffEntry{Field: k, Draft: v})
		}
		slices.SortFunc(diff, func(a, b diffEntry) int { return strings.Compare(a.Field, b.Field) })
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"policy_version_id": x.ID, "state": x.State, "version": x.Version, "content_digest": x.ContentDigest,
		"validation": map[string]any{"valid": len(problems) == 0, "problems": problems}, "payment_active_policy": active, "active_admin_version": activeVersion,
		"unmanaged_active_policy": active != nil && !managed, "diff": diff})
}

// --- Draft authoring ---------------------------------------------------------------

func (s *svc) createFinancialPolicy(w http.ResponseWriter, r *http.Request) {
	var in draftInput
	pre := func(ctx context.Context) error {
		in.normalize()
		fams, err := s.families(ctx)
		if err != nil {
			return err
		}
		if p := validate(in, fams); len(p) > 0 {
			return invalid(p)
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "financial_policy.create", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.ExpectedVersion != 0 {
			return domainkit.Change{}, apperrors.InvalidRequest("expected_version applies to edits only.")
		}
		me := domainkit.ActorID(ctx)
		terms, _ := json.Marshal(in.Terms)
		id := ids.New()
		_, err := tx.Exec(ctx, `INSERT INTO financial_policy_versions(id,policy_key,jurisdiction,currency,contract_type,product,version_label,effective_from,effective_until,terms,content_digest,state,created_by,last_edited_by,last_actor)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'DRAFT',$12,$12,$12)`, id, in.PolicyKey, in.Jurisdiction, in.Currency, in.ContractType, in.Product, in.VersionLabel, in.EffectiveFrom, in.EffectiveUntil, terms, in.digest(), me)
		if database.IsUniqueViolation(err, "") {
			return domainkit.Change{}, apperrors.Conflict("POLICY_VERSION_EXISTS", "This version label already exists for the scope.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		ch, err := s.fpChange(ctx, tx, id, "financial_policy.draft_created", "CREATE", nil)
		ch.Status = http.StatusCreated
		return ch, err
	})
}

func (s *svc) editFinancialPolicy(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in draftInput
	pre := func(ctx context.Context) error {
		in.normalize()
		fams, err := s.families(ctx)
		if err != nil {
			return err
		}
		if p := validate(in, fams); len(p) > 0 {
			return invalid(p)
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "financial_policy.edit", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		x, err := s.loadFP(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		switch {
		case x.State != fpDraft:
			return domainkit.Change{}, apperrors.Conflict("POLICY_VERSION_IMMUTABLE", "Only a draft can be edited; submitted content is immutable.")
		case in.ExpectedVersion != x.Version:
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The draft version has changed.")
		}
		me := domainkit.ActorID(ctx)
		terms, _ := json.Marshal(in.Terms)
		_, err = tx.Exec(ctx, `UPDATE financial_policy_versions SET policy_key=$2,jurisdiction=$3,currency=$4,contract_type=$5,product=$6,version_label=$7,effective_from=$8,effective_until=$9,terms=$10,content_digest=$11,last_edited_by=$12,last_actor=$12,version=version+1,updated_at=now() WHERE id=$1`,
			id, in.PolicyKey, in.Jurisdiction, in.Currency, in.ContractType, in.Product, in.VersionLabel, in.EffectiveFrom, in.EffectiveUntil, terms, in.digest(), me)
		if database.IsUniqueViolation(err, "") {
			return domainkit.Change{}, apperrors.Conflict("POLICY_VERSION_EXISTS", "This version label already exists for the scope.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		return s.fpChange(ctx, tx, id, "financial_policy.draft_edited", "EDIT", nil)
	})
}

type fpDecisionInput struct {
	Version       int64      `json:"version"`
	ContentDigest string     `json:"content_digest"`
	Rationale     string     `json:"rationale"`
	Reason        string     `json:"reason"`
	EffectiveAt   *time.Time `json:"effective_at"`
}

func (s *svc) submitFinancialPolicy(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in fpDecisionInput
	pre := func(ctx context.Context) error {
		x, err := s.loadFP(ctx, s.rt.Pool, id, false)
		if err != nil {
			return err
		}
		fams, err := s.families(ctx)
		if err != nil {
			return err
		}
		if p := validate(fromPolicy(x), fams); len(p) > 0 {
			return invalid(p)
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "financial_policy.submit", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		x, err := s.loadFP(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		switch {
		case x.State != fpDraft:
			return domainkit.Change{}, apperrors.Conflict("INVALID_TRANSITION", "Only a draft can be submitted.")
		case in.Version != x.Version:
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The draft version has changed.")
		}
		me := domainkit.ActorID(ctx)
		if _, err = tx.Exec(ctx, `UPDATE financial_policy_versions SET state='PENDING_APPROVAL',submitted_by=$2,submitted_version=version+1,last_actor=$2,version=version+1,updated_at=now() WHERE id=$1`, id, me); err != nil {
			return domainkit.Change{}, err
		}
		return s.fpChange(ctx, tx, id, "financial_policy.submitted", "SUBMIT", nil)
	})
}

// makers are the accounts that shaped the content (never its checker).
func (x FinancialPolicy) makers() []ids.ID {
	m := []ids.ID{x.CreatedBy, x.LastEditedBy}
	if x.SubmittedBy != nil {
		m = append(m, *x.SubmittedBy)
	}
	return m
}

// approveFinancialPolicy is the checker step: a different admin holding the
// approver role, with a fresh TOTP step-up, approves the exact row version
// (and content digest) they reviewed.
func (s *svc) approveFinancialPolicy(w http.ResponseWriter, r *http.Request) {
	s.decideFinancialPolicy(w, r, true)
}

func (s *svc) rejectFinancialPolicy(w http.ResponseWriter, r *http.Request) {
	s.decideFinancialPolicy(w, r, false)
}

func (s *svc) decideFinancialPolicy(w http.ResponseWriter, r *http.Request, approve bool) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in fpDecisionInput
	var step int64
	check := func(ctx context.Context, x FinancialPolicy) error {
		me := domainkit.ActorID(ctx)
		switch {
		case x.State != fpPendingApproval:
			return apperrors.Conflict("INVALID_TRANSITION", "Only a version pending approval can be decided.")
		case in.Version != x.Version:
			return apperrors.Conflict("VERSION_CONFLICT", "The approval is bound to a version that is no longer current.")
		case in.ContentDigest != "" && in.ContentDigest != x.ContentDigest:
			return apperrors.Conflict("CONTENT_DIGEST_MISMATCH", "The reviewed content digest does not match the submitted content.")
		case slices.Contains(x.makers(), me):
			return apperrors.PermissionDenied("The author or submitter cannot decide the same policy version (maker-checker).")
		case len(strings.TrimSpace(in.Rationale)) < 10 || len(in.Rationale) > 4000:
			return apperrors.InvalidRequest("A decision rationale of 10-4000 characters is required.")
		}
		return nil
	}
	pre := func(ctx context.Context) error {
		x, err := s.loadFP(ctx, s.rt.Pool, id, false)
		if err != nil {
			return err
		}
		if err = check(ctx, x); err != nil {
			return err
		}
		if approve {
			step, err = s.stepUpStep(ctx, r)
		}
		return err
	}
	scope, action := "financial_policy.approve", "financial_policy.approved"
	if !approve {
		scope, action = "financial_policy.reject", "financial_policy.rejected"
	}
	s.rt.CommandWithPre(w, r, scope, &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		x, err := s.loadFP(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = check(ctx, x); err != nil {
			return domainkit.Change{}, err
		}
		me := domainkit.ActorID(ctx)
		aid := ids.New()
		decision, state := "APPROVED", fpApproved
		var mfa *int64
		if approve {
			mfa = &step
		} else {
			decision, state = "REJECTED", fpRejected
		}
		if _, err = tx.Exec(ctx, `INSERT INTO financial_policy_approvals(id,policy_version_id,action,decision,decided_by,maker_id,row_version,content_digest,mfa_step,rationale) VALUES($1,$2,'ACTIVATE',$3,$4,$5,$6,$7,$8,$9)`,
			aid, id, decision, me, *x.SubmittedBy, x.Version, x.ContentDigest, mfa, strings.TrimSpace(in.Rationale)); err != nil {
			if database.IsUniqueViolation(err, "financial_policy_one_approval") {
				return domainkit.Change{}, apperrors.Conflict("ALREADY_APPROVED", "The version is already approved.")
			}
			return domainkit.Change{}, err
		}
		var tag interface{ RowsAffected() int64 }
		if approve {
			tag, err = tx.Exec(ctx, `UPDATE financial_policy_versions SET state=$2,approval_id=$3,approved_by=$4,decided_at=now(),decision_rationale=$5,last_actor=$4,version=version+1,updated_at=now() WHERE id=$1 AND version=$6 AND state='PENDING_APPROVAL'`,
				id, state, aid, me, strings.TrimSpace(in.Rationale), x.Version)
		} else {
			tag, err = tx.Exec(ctx, `UPDATE financial_policy_versions SET state=$2,decided_at=now(),decision_rationale=$4,last_actor=$3,version=version+1,updated_at=now() WHERE id=$1 AND version=$5 AND state='PENDING_APPROVAL'`,
				id, state, me, strings.TrimSpace(in.Rationale), x.Version)
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() == 0 {
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The version changed while it was being decided.")
		}
		return s.fpChange(ctx, tx, id, action, strings.ToUpper(strings.TrimPrefix(action, "financial_policy.")), map[string]any{"approval_id": aid, "row_version": x.Version, "content_digest": x.ContentDigest, "mfa_step_up": approve})
	})
}

// --- Activation ------------------------------------------------------------------

// paymentPayload builds the exact Payment PutPolicy body of a version.
func (s *svc) paymentPayload(x FinancialPolicy, approvalRef string, supersedes *ids.ID, effectiveFrom time.Time) paymentPolicy {
	t := x.Terms
	return paymentPolicy{AllowSelfCertification: t.AllowSelfCertification, ID: x.ID, Key: x.PolicyKey, Version: x.VersionLabel, Jurisdiction: x.Jurisdiction, Currency: x.Currency,
		ContractType: x.ContractType, Product: x.Product, EffectiveFrom: effectiveFrom.UTC(), EffectiveUntil: x.EffectiveUntil, Active: true, ApprovalRef: approvalRef,
		CancellationRef: t.CancellationRef, RefundRef: t.RefundRef, DisputeRef: t.DisputeRef, AdjustmentRef: t.AdjustmentRef, Conditions: t.Conditions, EvidenceServices: t.EvidenceServices,
		Schedules: t.Schedules, RequiresCustody: t.RequiresCustody, HumanReview: t.HumanReview, PartnerApprovalRef: t.PartnerApprovalRef, ComponentTaxes: t.ComponentTaxes, ComponentFees: t.ComponentFees, CommissionBPS: t.CommissionBPS,
		CommissionContractRef: t.CommissionContractRef, WithdrawalLimitMinor: t.WithdrawalLimitMinor, DualApprovalAboveMinor: t.DualApprovalAboveMinor, SupersedesPolicyID: supersedes}
}

// freezeActivation moves an APPROVED version to ACTIVATION_PENDING_READBACK
// and freezes the Payment payload (exactly once, under the row lock). It
// makes no Payment call, so a Payment outage cannot lose the request.
func (s *svc) freezeActivation(ctx context.Context, id ids.ID) error {
	if _, err := s.payment(); err != nil {
		return err
	}
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		x, err := s.loadFP(ctx, tx, id, true)
		if err != nil {
			return err
		}
		switch x.State {
		case fpActivationPending, fpActive, fpSuperseded, fpRevocationApproval, fpRevocationPending, fpRevoked, fpActivationFailed:
			return nil // already frozen: the caller drives or reports it
		case fpApproved:
		default:
			return apperrors.Conflict("POLICY_NOT_APPROVED", "Only an approved policy version can be activated.")
		}
		now := s.rt.Now().UTC().Truncate(time.Second)
		ef := x.EffectiveFrom.UTC()
		var pred *FinancialPolicy
		p, err := scanFP(tx.QueryRow(ctx, `SELECT `+fpColumns+` FROM financial_policy_versions WHERE policy_key=$1 AND jurisdiction=$2 AND currency=$3 AND contract_type=$4 AND product=$5 AND state IN ('ACTIVE','REVOCATION_PENDING_APPROVAL','REVOCATION_PENDING_READBACK') FOR UPDATE`,
			x.PolicyKey, x.Jurisdiction, x.Currency, x.ContractType, x.Product))
		switch {
		case err == nil:
			pred = &p
		case apperrors.CodeOf(err) != "FINANCIAL_POLICY_NOT_FOUND":
			return err
		}
		var supersedes *ids.ID
		if pred != nil {
			if pred.State == fpRevocationPending {
				return apperrors.Conflict("PREDECESSOR_REVOCATION_IN_PROGRESS", "The active version of this scope is being revoked; activate after it is confirmed.")
			}
			// A replacement is never retroactive: it takes effect at the
			// approved instant or now, whichever is later.
			if ef.Before(now) {
				ef = now
			}
			if pred.ActivationPayload == nil || !ef.After(pred.ActivationPayload.EffectiveFrom) {
				return apperrors.Conflict("SUPERSESSION_BEFORE_PREDECESSOR", "The new version must take effect after the version it replaces.")
			}
			supersedes = &pred.ID
		}
		if x.EffectiveUntil != nil && !x.EffectiveUntil.After(ef) || x.EffectiveUntil != nil && !x.EffectiveUntil.After(now) {
			return apperrors.Conflict("POLICY_WINDOW_ELAPSED", "The approved effective window has already ended.")
		}
		payload := s.paymentPayload(x, x.ApprovalID.String(), supersedes, ef)
		raw, _ := json.Marshal(payload)
		if _, err = tx.Exec(ctx, `UPDATE financial_policy_versions SET state='ACTIVATION_PENDING_READBACK',activation_payload=$2,activation_started_at=now(),supersedes_id=$3,last_actor=$4,version=version+1,updated_at=now() WHERE id=$1`, id, raw, supersedes, actorOrNil(ctx)); err != nil {
			if database.IsUniqueViolation(err, "financial_policy_one_activation") {
				return apperrors.Conflict("ACTIVATION_IN_PROGRESS", "Another version of this scope is being activated.")
			}
			return err
		}
		_, err = s.commitChange(ctx, tx, id, "financial_policy.activation_started", "ACTIVATION_STARTED", map[string]any{"supersedes_id": supersedes, "effective_from": ef})
		return err
	})
}

type outcome int

const (
	outcomeUnknown outcome = iota
	outcomeConfirmed
	outcomeFailed
)

// driveActivation calls Payment with the frozen payload and decides by the
// authoritative readback only. It is safe to run concurrently and repeatedly.
func (s *svc) driveActivation(ctx context.Context, id ids.ID) (FinancialPolicy, error) {
	x, err := s.loadFP(ctx, s.rt.Pool, id, false)
	if err != nil || x.State != fpActivationPending {
		return x, err
	}
	c, err := s.payment()
	if err != nil {
		return x, err
	}
	payload := *x.ActivationPayload
	putErr := c.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/financial-policies", Body: payload, IdempotencyKey: "admin-financial-policy:" + id.String()}, nil)
	res, detail := outcomeUnknown, ""
	rb, found, rbErr := s.readPolicy(ctx, id)
	switch {
	case rbErr != nil:
		detail = "readback: " + describe(rbErr)
	case found && rb.normalized() != payload.normalized():
		res, detail = outcomeFailed, "PAYMENT_READBACK_MISMATCH"
	case found && payload.SupersedesPolicyID != nil:
		d, ok, err := s.readDeactivation(ctx, id)
		switch {
		case err != nil:
			detail = "supersession readback: " + describe(err)
		case !ok || d.PolicyID != *payload.SupersedesPolicyID || !d.EffectiveAt.Equal(payload.EffectiveFrom):
			res, detail = outcomeFailed, "PAYMENT_SUPERSESSION_READBACK_MISMATCH"
		default:
			res = outcomeConfirmed
		}
	case found:
		res = outcomeConfirmed
	case putErr != nil && definitive(putErr):
		res, detail = outcomeFailed, describe(putErr)
	case putErr != nil:
		detail = describe(putErr) + "; policy not readable yet"
	default:
		detail = "payment accepted but readback found no policy"
	}
	return s.finishActivation(ctx, id, res, detail)
}

func (s *svc) finishActivation(ctx context.Context, id ids.ID, res outcome, detail string) (FinancialPolicy, error) {
	var out FinancialPolicy
	err := database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		x, err := s.loadFP(ctx, tx, id, true)
		if err != nil {
			return err
		}
		out = x
		if x.State != fpActivationPending {
			return nil // finished concurrently
		}
		actor := actorOrNil(ctx)
		switch res {
		case outcomeConfirmed:
			if x.SupersedesID != nil {
				if _, err = s.loadFP(ctx, tx, *x.SupersedesID, true); err != nil {
					return err
				}
				if _, err = tx.Exec(ctx, `UPDATE financial_policy_versions SET state='SUPERSEDED',superseded_by=$2,superseded_effective_at=$3,last_actor=$4,version=version+1,updated_at=now() WHERE id=$1 AND state IN ('ACTIVE','REVOCATION_PENDING_APPROVAL')`,
					*x.SupersedesID, id, x.ActivationPayload.EffectiveFrom, actor); err != nil {
					return err
				}
				if _, err = s.commitChange(ctx, tx, *x.SupersedesID, "financial_policy.superseded", "SUPERSEDED", map[string]any{"superseded_by": id, "payment_readback": "CONFIRMED"}); err != nil {
					return err
				}
			}
			if _, err = tx.Exec(ctx, `UPDATE financial_policy_versions SET state='ACTIVE',activated_at=now(),activation_attempts=activation_attempts+1,last_payment_error=NULL,last_actor=$2,version=version+1,updated_at=now() WHERE id=$1`, id, actor); err != nil {
				return err
			}
			out, err = s.commitChange(ctx, tx, id, "financial_policy.activated", "ACTIVATED", map[string]any{"payment_readback": "CONFIRMED", "supersedes_id": x.SupersedesID})
		case outcomeFailed:
			if _, err = tx.Exec(ctx, `UPDATE financial_policy_versions SET state='ACTIVATION_FAILED',activation_attempts=activation_attempts+1,last_payment_error=$2,last_actor=$3,version=version+1,updated_at=now() WHERE id=$1`, id, truncate(detail, 500), actor); err != nil {
				return err
			}
			out, err = s.commitChange(ctx, tx, id, "financial_policy.activation_failed", "ACTIVATION_FAILED", map[string]any{"payment": detail})
		default:
			if _, err = tx.Exec(ctx, `UPDATE financial_policy_versions SET activation_attempts=activation_attempts+1,last_payment_error=$2,last_actor=$3,version=version+1,updated_at=now() WHERE id=$1`, id, truncate(detail, 500), actor); err != nil {
				return err
			}
			var ch domainkit.Change
			if ch, err = s.fpChange(ctx, tx, id, "financial_policy.activation_readback_pending", "ACTIVATION_PENDING_READBACK", map[string]any{"payment": detail}); err != nil {
				return err
			}
			ch.Events = nil // progress only; no state change to publish
			if err = s.rt.Commit(ctx, tx, ch); err != nil {
				return err
			}
			out = ch.Body.(FinancialPolicy)
		}
		return err
	})
	return out, err
}

type emptyInput struct{}

// activateFinancialPolicy activates an APPROVED version exactly once. The
// response is 200 with ACTIVE only after Payment readback confirms it; an
// unknown Payment outcome answers 202 ACTIVATION_PENDING_READBACK (the
// worker reconciles); a definitive Payment refusal answers 200 with
// ACTIVATION_FAILED and the Payment code.
func (s *svc) activateFinancialPolicy(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in emptyInput
	var result FinancialPolicy
	pre := func(ctx context.Context) error {
		if err := s.freezeActivation(ctx, id); err != nil {
			return err
		}
		var err error
		result, err = s.driveActivation(ctx, id)
		return err
	}
	s.rt.CommandWithPre(w, r, "financial_policy.activate", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		status := http.StatusOK
		if result.State == fpActivationPending || result.State == fpRevocationPending {
			status = http.StatusAccepted
		}
		return domainkit.Change{Status: status, Body: result}, nil
	})
}

// --- Revocation ----------------------------------------------------------------

func (s *svc) requestRevocation(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in fpDecisionInput
	s.rt.Command(w, r, "financial_policy.revocation_request", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		x, err := s.loadFP(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		switch {
		case x.State != fpActive:
			return domainkit.Change{}, apperrors.Conflict("INVALID_TRANSITION", "Only an active policy version can be revoked.")
		case in.Version != x.Version:
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The policy version has changed.")
		case len(strings.TrimSpace(in.Reason)) < 10 || len(in.Reason) > 1000:
			return domainkit.Change{}, apperrors.InvalidRequest("A revocation reason of 10-1000 characters is required.")
		}
		var at *time.Time
		if in.EffectiveAt != nil {
			v := in.EffectiveAt.UTC().Truncate(time.Second)
			at = &v
		}
		me := domainkit.ActorID(ctx)
		if _, err = tx.Exec(ctx, `UPDATE financial_policy_versions SET state='REVOCATION_PENDING_APPROVAL',revocation_requested_by=$2,revocation_reason=$3,revocation_requested_at=now(),revocation_requested_effective_at=$4,last_actor=$2,version=version+1,updated_at=now() WHERE id=$1`,
			id, me, strings.TrimSpace(in.Reason), at); err != nil {
			return domainkit.Change{}, err
		}
		return s.fpChange(ctx, tx, id, "financial_policy.revocation_requested", "REVOCATION_REQUESTED", map[string]any{"reason": strings.TrimSpace(in.Reason)})
	})
}

func (s *svc) approveRevocation(w http.ResponseWriter, r *http.Request) {
	s.decideRevocation(w, r, true)
}

func (s *svc) rejectRevocation(w http.ResponseWriter, r *http.Request) {
	s.decideRevocation(w, r, false)
}

// decideRevocation: a different approver with fresh step-up approves the
// revocation; Payment records the deactivation (frozen decision id and
// effective instant) and Admin marks REVOKED only on readback.
func (s *svc) decideRevocation(w http.ResponseWriter, r *http.Request, approve bool) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in fpDecisionInput
	var step int64
	var result FinancialPolicy
	check := func(ctx context.Context, x FinancialPolicy) error {
		switch {
		case x.State != fpRevocationApproval:
			return apperrors.Conflict("INVALID_TRANSITION", "No revocation is pending approval.")
		case in.Version != x.Version:
			return apperrors.Conflict("VERSION_CONFLICT", "The approval is bound to a version that is no longer current.")
		case x.RevocationRequestedBy != nil && *x.RevocationRequestedBy == domainkit.ActorID(ctx):
			return apperrors.PermissionDenied("The requester cannot decide the same revocation (maker-checker).")
		case len(strings.TrimSpace(in.Rationale)) < 10 || len(in.Rationale) > 4000:
			return apperrors.InvalidRequest("A decision rationale of 10-4000 characters is required.")
		}
		return nil
	}
	pre := func(ctx context.Context) error {
		x, err := s.loadFP(ctx, s.rt.Pool, id, false)
		if err != nil {
			return err
		}
		if err = check(ctx, x); err != nil {
			return err
		}
		if !approve {
			return nil
		}
		if _, err = s.payment(); err != nil {
			return err
		}
		if step, err = s.stepUpStep(ctx, r); err != nil {
			return err
		}
		err = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			x, err := s.loadFP(ctx, tx, id, true)
			if err != nil {
				return err
			}
			if err = check(ctx, x); err != nil {
				return err
			}
			var busy bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM financial_policy_versions WHERE policy_key=$1 AND jurisdiction=$2 AND currency=$3 AND contract_type=$4 AND product=$5 AND state='ACTIVATION_PENDING_READBACK')`,
				x.PolicyKey, x.Jurisdiction, x.Currency, x.ContractType, x.Product).Scan(&busy); err != nil {
				return err
			}
			if busy {
				return apperrors.Conflict("ACTIVATION_IN_PROGRESS", "A replacement version of this scope is being activated.")
			}
			me := domainkit.ActorID(ctx)
			aid, decision := ids.New(), ids.New()
			at := s.rt.Now().UTC().Truncate(time.Second)
			if x.RevocationRequestedEf != nil && x.RevocationRequestedEf.After(at) {
				at = x.RevocationRequestedEf.UTC()
			}
			if _, err = tx.Exec(ctx, `INSERT INTO financial_policy_approvals(id,policy_version_id,action,decision,decided_by,maker_id,row_version,content_digest,mfa_step,rationale) VALUES($1,$2,'REVOKE','APPROVED',$3,$4,$5,$6,$7,$8)`,
				aid, id, me, *x.RevocationRequestedBy, x.Version, x.ContentDigest, step, strings.TrimSpace(in.Rationale)); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `UPDATE financial_policy_versions SET state='REVOCATION_PENDING_READBACK',revocation_approval_id=$2,revocation_approved_by=$3,revocation_decision_id=$4,revocation_effective_at=$5,last_actor=$3,version=version+1,updated_at=now() WHERE id=$1`,
				id, aid, me, decision, at); err != nil {
				return err
			}
			_, err = s.commitChange(ctx, tx, id, "financial_policy.revocation_approved", "REVOCATION_APPROVED", map[string]any{"approval_id": aid, "row_version": x.Version, "mfa_step_up": true, "effective_at": at})
			return err
		})
		if err != nil {
			return err
		}
		result, err = s.driveRevocation(ctx, id)
		return err
	}
	scope := "financial_policy.revocation_approve"
	if !approve {
		scope = "financial_policy.revocation_reject"
	}
	s.rt.CommandWithPre(w, r, scope, &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if approve {
			status := http.StatusOK
			if result.State == fpRevocationPending {
				status = http.StatusAccepted
			}
			return domainkit.Change{Status: status, Body: result}, nil
		}
		x, err := s.loadFP(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = check(ctx, x); err != nil {
			return domainkit.Change{}, err
		}
		me := domainkit.ActorID(ctx)
		if _, err = tx.Exec(ctx, `INSERT INTO financial_policy_approvals(id,policy_version_id,action,decision,decided_by,maker_id,row_version,content_digest,rationale) VALUES($1,$2,'REVOKE','REJECTED',$3,$4,$5,$6,$7)`,
			ids.New(), id, me, *x.RevocationRequestedBy, x.Version, x.ContentDigest, strings.TrimSpace(in.Rationale)); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE financial_policy_versions SET state='ACTIVE',revocation_requested_by=NULL,revocation_reason=NULL,revocation_requested_at=NULL,revocation_requested_effective_at=NULL,last_actor=$2,version=version+1,updated_at=now() WHERE id=$1`, id, me); err != nil {
			return domainkit.Change{}, err
		}
		return s.fpChange(ctx, tx, id, "financial_policy.revocation_rejected", "REVOCATION_REJECTED", nil)
	})
}

func (s *svc) driveRevocation(ctx context.Context, id ids.ID) (FinancialPolicy, error) {
	x, err := s.loadFP(ctx, s.rt.Pool, id, false)
	if err != nil || x.State != fpRevocationPending {
		return x, err
	}
	c, err := s.payment()
	if err != nil {
		return x, err
	}
	body := paymentDeactivation{ID: *x.RevocationDecisionID, PolicyID: x.ID, EffectiveAt: x.RevocationEffectiveAt.UTC(), EvidenceRef: "admin-financial-policy-revocation:" + x.RevocationApprovalID.String()}
	putErr := c.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/financial-policy-deactivations", Body: body, IdempotencyKey: "admin-financial-policy-revocation:" + body.ID.String()}, nil)
	d, found, rbErr := s.readDeactivation(ctx, body.ID)
	res, detail := outcomeUnknown, ""
	switch {
	case rbErr != nil:
		detail = "readback: " + describe(rbErr)
	case found && d.PolicyID == body.PolicyID && d.EffectiveAt.Equal(body.EffectiveAt):
		res = outcomeConfirmed
	case found:
		detail = "PAYMENT_READBACK_MISMATCH"
	case putErr != nil:
		// Revocation never reverts to ACTIVE on its own: a refusal stays
		// pending with the Payment code for operator follow-up.
		detail = describe(putErr) + "; deactivation not readable yet"
	default:
		detail = "payment accepted but readback found no deactivation"
	}
	var out FinancialPolicy
	err = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		x, err := s.loadFP(ctx, tx, id, true)
		if err != nil {
			return err
		}
		out = x
		if x.State != fpRevocationPending {
			return nil
		}
		actor := actorOrNil(ctx)
		if res == outcomeConfirmed {
			if _, err = tx.Exec(ctx, `UPDATE financial_policy_versions SET state='REVOKED',revoked_at=now(),last_payment_error=NULL,last_actor=$2,version=version+1,updated_at=now() WHERE id=$1`, id, actor); err != nil {
				return err
			}
			out, err = s.commitChange(ctx, tx, id, "financial_policy.revoked", "REVOKED", map[string]any{"payment_readback": "CONFIRMED", "decision_id": body.ID, "effective_at": body.EffectiveAt})
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE financial_policy_versions SET last_payment_error=$2,last_actor=$3,version=version+1,updated_at=now() WHERE id=$1`, id, truncate(detail, 500), actor); err != nil {
			return err
		}
		ch, err := s.fpChange(ctx, tx, id, "financial_policy.revocation_readback_pending", "REVOCATION_PENDING_READBACK", map[string]any{"payment": detail})
		if err != nil {
			return err
		}
		ch.Events = nil
		if err = s.rt.Commit(ctx, tx, ch); err != nil {
			return err
		}
		out = ch.Body.(FinancialPolicy)
		return nil
	})
	return out, err
}

// SweepFinancialPolicies reconciles every version whose Payment outcome is
// unknown, by readback (worker). Nothing is assumed: a version stays
// pending until Payment confirms or definitively refuses.
func (s *svc) SweepFinancialPolicies(ctx context.Context) error {
	if s.deps.Payment == nil {
		return nil
	}
	rows, err := s.rt.Pool.Query(ctx, `SELECT id,state FROM financial_policy_versions WHERE state IN ('ACTIVATION_PENDING_READBACK','REVOCATION_PENDING_READBACK') ORDER BY updated_at LIMIT 50`)
	if err != nil {
		return err
	}
	type item struct {
		id    ids.ID
		state string
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (item, error) {
		var i item
		return i, row.Scan(&i.id, &i.state)
	})
	if err != nil {
		return err
	}
	var errs []error
	for _, i := range items {
		if i.state == fpActivationPending {
			_, err = s.driveActivation(ctx, i.id)
		} else {
			_, err = s.driveRevocation(ctx, i.id)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("financial policy %s: %w", i.id, err))
		}
	}
	return errors.Join(errs...)
}

// FinancialPolicySweep exposes the reconciliation sweep (tests run it
// directly; the worker runs it periodically).
func FinancialPolicySweep(rt *domainkit.Runtime, d Deps) func(ctx context.Context) error {
	return (&svc{rt: rt, deps: d}).SweepFinancialPolicies
}
