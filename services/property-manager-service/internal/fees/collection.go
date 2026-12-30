package fees

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/admincases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/pricing"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Fee collection (approved design): the appointing owner or business pays
// inside CosmicForge. Its source service locks the payment-service quote
// (MANAGER_FEE family, payer OWNER/BUSINESS), collects through the existing
// wallet or provider checkout and allocates the manager's entitlement and
// any Admin-policy platform commission to authorities it issues. PM keeps
// the obligation and settles it only from payment-service's own allocation,
// read back as the beneficiary. Component reference of a fee in the quote:
// ComponentRef(obligation).

// ComponentRef is the quote component reference of an obligation.
func ComponentRef(obligation ids.ID) string { return "manager_fee:" + obligation.String() }

// PaymentTermsDays is the default number of days after the period start a
// fee is due (agreements without explicit payment terms).
const PaymentTermsDays = 7

// overdueReminderEvery spaces payer reminders for an overdue fee.
const overdueReminderEvery = 3 * 24 * time.Hour

// lineSettled are payment-service allocation line states in which the
// manager's entitlement is earned (released to the wallet or paid out).
var lineSettled = []string{"RELEASED", "AVAILABLE", "WITHDRAWAL_RESERVED", "PAID_OUT"}

// lineReversed are line states in which the entitlement no longer exists.
var lineReversed = []string{"REVERSED", "CORRECTED"}

// SetVerification wires verification-service attestation.
func (m *Module) SetVerification(v Verification) { m.verification = v }

// ---- beneficiary ----

type beneficiaryInput struct {
	FirmID         *ids.ID `json:"firm_id,omitempty"`
	Currency       string  `json:"currency" schema:"required,pattern=^[A-Z]{3}$"`
	BeneficiaryRef *string `json:"beneficiary_ref,omitempty" schema:"min=1,max=128" doc:"Payout recipient reference already verified at the payment provider (never bank details)"`
	Jurisdiction   *string `json:"jurisdiction,omitempty" schema:"pattern=^[A-Z]{2}$"`
}

// Beneficiary is the holder's payment-service earnings wallet.
type Beneficiary struct {
	ID                  ids.ID    `json:"id"`
	OwnerType           string    `json:"owner_type"`
	OwnerID             ids.ID    `json:"owner_id"`
	Role                string    `json:"role"`
	WalletID            ids.ID    `json:"wallet_id"`
	FinancialIdentityID ids.ID    `json:"financial_identity_id"`
	Currency            string    `json:"currency"`
	VerificationID      *ids.ID   `json:"verification_id"`
	PayoutAccountID     *ids.ID   `json:"payout_account_id"`
	State               string    `json:"state"`
	Version             int64     `json:"version"`
	UpdatedAt           time.Time `json:"updated_at"`
}

const bcols = `id,owner_type,owner_id,role,wallet_id,financial_identity_id,currency,verification_id,payout_account_id,state,version,updated_at`

func scanBeneficiary(row pgx.Row) (Beneficiary, error) {
	var b Beneficiary
	err := row.Scan(&b.ID, &b.OwnerType, &b.OwnerID, &b.Role, &b.WalletID, &b.FinancialIdentityID, &b.Currency, &b.VerificationID, &b.PayoutAccountID, &b.State, &b.Version, &b.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return b, apperrors.NotFound("BENEFICIARY_NOT_FOUND", "No payout beneficiary is registered.")
	}
	return b, err
}

// holderFor resolves the acting holder: the account itself, or a firm whose
// finance the actor manages (firm.manage).
func (m *Module) holderFor(ctx context.Context, firm *ids.ID, capability string) (Holder, error) {
	actor := domainkit.ActorID(ctx)
	if firm == nil {
		return Holder{Type: "ACCOUNT", ID: actor}, nil
	}
	mem, err := firms.LiveMember(ctx, m.rt.Pool, *firm, actor, m.rt.Now())
	if errors.Is(err, firms.ErrNotMember) {
		return Holder{}, apperrors.NotFound("FIRM_NOT_FOUND", "Firm not found.")
	}
	if err != nil {
		return Holder{}, err
	}
	if !mem.Has(capability) {
		return Holder{}, apperrors.PermissionDenied("This needs " + capability + " in the firm.")
	}
	return Holder{Type: "FIRM", ID: *firm}, nil
}

func (m *Module) currentVerification(ctx context.Context, h Holder) (ids.ID, error) {
	var id ids.ID
	var err error
	if h.Type == "FIRM" {
		err = m.rt.Pool.QueryRow(ctx, `SELECT verification_id FROM verification_refs WHERE firm_id=$1 AND verification_type='BUSINESS' AND status='VERIFIED' AND expires_at>now() ORDER BY decided_at DESC LIMIT 1`, h.ID).Scan(&id)
	} else {
		err = m.rt.Pool.QueryRow(ctx, `SELECT verification_id FROM verification_refs WHERE account_id=$1 AND verification_type='IDENTITY' AND status='VERIFIED' AND expires_at>now() ORDER BY decided_at DESC LIMIT 1`, h.ID).Scan(&id)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return id, apperrors.Unprocessable("VERIFICATION_REQUIRED", "A current verified identity (or firm KYB) is required before earnings can be paid.")
	}
	return id, err
}

// registerBeneficiary ensures the holder's payment-service wallet and, when
// the holder is verified, has verification-service attest it (and the
// payout reference) to payment-service.
func (m *Module) registerBeneficiary(w http.ResponseWriter, r *http.Request) {
	var in beneficiaryInput
	if err := httpx.DecodeJSON(w, r, &in, domainkit.MaxBody); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	b, err := m.ensureBeneficiary(ctx, in)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, b)
}

func (m *Module) ensureBeneficiary(ctx context.Context, in beneficiaryInput) (Beneficiary, error) {
	if !validCurrency(in.Currency) || (in.BeneficiaryRef == nil) != (in.Jurisdiction == nil) || in.Jurisdiction != nil && len(*in.Jurisdiction) != 2 {
		return Beneficiary{}, apperrors.InvalidRequest("currency is required; beneficiary_ref and jurisdiction go together.")
	}
	h, err := m.holderFor(ctx, in.FirmID, firms.CapFirmManage)
	if err != nil {
		return Beneficiary{}, err
	}
	if m.payment == nil {
		return Beneficiary{}, apperrors.Unavailable("Earnings need payment-service, which is not configured.")
	}
	wallet, err := m.payment.EnsureWallet(ctx, h, in.Currency, "pm-beneficiary:"+h.Type+":"+h.ID.String()+":"+in.Currency)
	if err != nil {
		return Beneficiary{}, downstream(err)
	}
	if wallet.WalletID.IsZero() || wallet.IdentityID.IsZero() {
		return Beneficiary{}, apperrors.Unavailable("payment-service did not return the wallet.")
	}
	state, verification := "REGISTERED", (*ids.ID)(nil)
	var payoutAccount *ids.ID
	if v, verr := m.currentVerification(ctx, h); verr == nil && m.verification != nil {
		a, err := m.verification.Attest(ctx, v, wallet.IdentityID, &wallet.WalletID, in.BeneficiaryRef, in.Jurisdiction)
		if err != nil {
			return Beneficiary{}, downstream(err)
		}
		state, verification, payoutAccount = "VERIFIED", &v, a.PayoutAccountID
		if payoutAccount != nil {
			state = "PAYOUT_READY"
		}
	}
	return scanBeneficiary(m.rt.Pool.QueryRow(ctx, `INSERT INTO fee_beneficiaries(id,owner_type,owner_id,role,wallet_id,financial_identity_id,currency,verification_id,payout_account_id,state)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (owner_type,owner_id,currency) DO UPDATE SET wallet_id=EXCLUDED.wallet_id,financial_identity_id=EXCLUDED.financial_identity_id,
		  verification_id=coalesce(EXCLUDED.verification_id,fee_beneficiaries.verification_id),payout_account_id=coalesce(EXCLUDED.payout_account_id,fee_beneficiaries.payout_account_id),
		  state=CASE WHEN EXCLUDED.state='PAYOUT_READY' OR fee_beneficiaries.state='PAYOUT_READY' THEN 'PAYOUT_READY' WHEN EXCLUDED.state='VERIFIED' THEN 'VERIFIED' ELSE fee_beneficiaries.state END,
		  version=fee_beneficiaries.version+1,updated_at=now()
		RETURNING `+bcols, ids.New(), h.Type, h.ID, h.Role(), wallet.WalletID, wallet.IdentityID, in.Currency, verification, payoutAccount, state))
}

func validCurrency(c string) bool {
	if len(c) != 3 {
		return false
	}
	for _, r := range c {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

func downstream(err error) error {
	var re *httpx.RemoteError
	if errors.As(err, &re) && re.Status >= 400 && re.Status < 500 {
		return apperrors.New(re.Status, re.Code, re.Message)
	}
	return apperrors.Unavailable("A financial service did not respond; retry later.")
}

func firmParam(r *http.Request) (*ids.ID, error) {
	s := r.URL.Query().Get("firm_id")
	if s == "" {
		return nil, nil
	}
	id, err := ids.ParseV7(s)
	if err != nil {
		return nil, apperrors.InvalidRequest("firm_id must be a canonical id.")
	}
	return &id, nil
}

func (m *Module) getBeneficiary(w http.ResponseWriter, r *http.Request) {
	firm, err := firmParam(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	h, err := m.holderFor(r.Context(), firm, firms.CapFinanceView)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT `+bcols+` FROM fee_beneficiaries WHERE owner_type=$1 AND owner_id=$2 ORDER BY currency`, h.Type, h.ID)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Beneficiary{}
	for rows.Next() {
		b, err := scanBeneficiary(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, b)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

// earnings: the holder's settled fees and payment-service balances (Payment
// is the authority; nothing here is money held by PM).
func (m *Module) earnings(w http.ResponseWriter, r *http.Request) {
	firm, err := firmParam(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	h, err := m.holderFor(ctx, firm, firms.CapFinanceView)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	type summary struct {
		Currency        string `json:"currency"`
		State           string `json:"state"`
		Count           int64  `json:"count"`
		GrossMinor      int64  `json:"gross_minor"`
		NetMinor        int64  `json:"net_minor"`
		CommissionMinor int64  `json:"commission_minor"`
	}
	rows, err := m.rt.Pool.Query(ctx, `SELECT currency,state,count(*),sum(amount_minor),coalesce(sum((collection->>'net_minor')::bigint),0),coalesce(sum((collection->>'commission_minor')::bigint),0)
		FROM fee_obligations WHERE manager_owner_type=$1 AND manager_owner_id=$2 AND state IN ('VERIFIED','SETTLED','REVERSED','REFUNDED') GROUP BY 1,2 ORDER BY 1,2`, h.Type, h.ID)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	lines := []summary{}
	for rows.Next() {
		var s summary
		if err = rows.Scan(&s.Currency, &s.State, &s.Count, &s.GrossMinor, &s.NetMinor, &s.CommissionMinor); err != nil {
			rows.Close()
			domainkit.Fail(w, r, err)
			return
		}
		lines = append(lines, s)
	}
	rows.Close()
	balances := map[string]json.RawMessage{}
	brows, err := m.rt.Pool.Query(ctx, `SELECT currency,wallet_id FROM fee_beneficiaries WHERE owner_type=$1 AND owner_id=$2`, h.Type, h.ID)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	type wl struct {
		currency string
		wallet   ids.ID
	}
	var ws []wl
	for brows.Next() {
		var x wl
		if err = brows.Scan(&x.currency, &x.wallet); err != nil {
			brows.Close()
			domainkit.Fail(w, r, err)
			return
		}
		ws = append(ws, x)
	}
	brows.Close()
	status := "AVAILABLE"
	for _, x := range ws {
		if m.payment == nil {
			status = "PAYMENT_NOT_CONFIGURED"
			break
		}
		b, err := m.payment.Balances(ctx, h, x.wallet)
		if err != nil {
			status = "PAYMENT_UNAVAILABLE"
			continue
		}
		balances[x.currency] = b
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"holder": map[string]any{"type": h.Type, "id": h.ID}, "fees": lines, "balances": balances, "balances_status": status,
		"authority": "payment-service holds and pays earnings; PM shows obligations and reads balances back."})
}

// ---- additional services (approved by the payer) ----

type serviceInput struct {
	ExpectedVersionID *ids.ID `json:"expected_version_id,omitempty" doc:"Active agreement version reviewed when requesting the service fee."`
	AgreementID       ids.ID  `json:"agreement_id" schema:"required"`
	Description       string  `json:"description" schema:"required,min=3,max=300"`
	AmountMinor       int64   `json:"amount_minor" schema:"required,min=1"`
	Currency          string  `json:"currency" schema:"required,pattern=^[A-Z]{3}$"`
	FirmID            *ids.ID `json:"firm_id,omitempty"`
}

func (m *Module) requestService(w http.ResponseWriter, r *http.Request) {
	var in serviceInput
	m.rt.Command(w, r, "fees.service_request", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		h, err := m.holderFor(ctx, in.FirmID, firms.CapFinanceView)
		if err != nil {
			return domainkit.Change{}, err
		}
		var source, version, currency string
		var party ids.ID
		if err = tx.QueryRow(ctx, `SELECT a.source,a.source_party_id,v.id::text,q.currency FROM management_agreements a JOIN agreement_versions v ON v.id=a.current_version_id AND v.agreement_id=a.id
			JOIN fee_quotes q ON q.id=v.quote_id
			WHERE a.id=$1 AND a.manager_owner_type=$2 AND a.manager_owner_id=$3 AND a.state='ACTIVE' FOR SHARE OF a`, in.AgreementID, h.Type, h.ID).Scan(&source, &party, &version, &currency); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, apperrors.NotFound("AGREEMENT_NOT_FOUND", "No active agreement of yours.")
			}
			return domainkit.Change{}, err
		}
		if in.ExpectedVersionID != nil && (in.ExpectedVersionID.String() != version || in.Currency != currency) {
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The active agreement or quoted currency changed. Review the current terms.")
		}
		if in.AmountMinor <= 0 || !validCurrency(in.Currency) || len(strings.TrimSpace(in.Description)) < 3 {
			return domainkit.Change{}, apperrors.InvalidRequest("A description, a positive amount and a currency are required.")
		}
		id, now := ids.New(), m.rt.Now().UTC()
		basis, _ := json.Marshal(map[string]any{"description": in.Description, "requested_by": domainkit.ActorID(ctx)})
		_, err = tx.Exec(ctx, `INSERT INTO fee_obligations(id,agreement_id,agreement_version_id,source,source_party_id,manager_owner_type,manager_owner_id,charge_type,charge_instance,period_start,period_end,
				currency,amount_minor,basis,idempotency_key,state,due_on,description) VALUES($1,$2,$3,$4,$5,$6,$7,'ADDITIONAL_SERVICE',$8,$9,$10,$11,$12,$13,$14,'AWAITING_APPROVAL',$15,$16)`,
			id, in.AgreementID, version, source, party, h.Type, h.ID, id.String(), now, now.AddDate(0, 0, 1), in.Currency, in.AmountMinor, basis, "pm-fee-service:"+id.String(), now.AddDate(0, 0, PaymentTermsDays), in.Description)
		if err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO fee_obligation_history(id,obligation_id,to_state,actor) VALUES($1,$2,'AWAITING_APPROVAL','MANAGER')`, ids.New(), id); err != nil {
			return domainkit.Change{}, err
		}
		o, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM fee_obligations WHERE id=$1`, id))
		if err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.feeEvent(ctx, o, "AWAITING_APPROVAL")
		return domainkit.Change{Status: http.StatusCreated, Body: o, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "fee.service_requested", TargetType: "fee_obligation", TargetID: id}}, err
	})
}

func (m *Module) feeEvent(ctx context.Context, o Obligation, state string) (events.Envelope, error) {
	return m.rt.Event(ctx, "property_manager.fee.updated.v1", "fee_obligation", o.ID, map[string]any{"obligation_id": o.ID, "agreement_id": o.AgreementID, "source": o.Source,
		"source_party_id": o.SourcePartyID, "charge_type": o.ChargeType, "period_start": o.PeriodStart, "currency": o.Currency, "amount_minor": o.AmountMinor, "state": state,
		"due_on": o.DueOn})
}

// ---- source (payer) side ----

// SourceInvoice is the payer's view of one fee: what to pay, to whom (the
// manager's payment-service wallet) and how it is collected.
type SourceInvoice struct {
	Obligation   Obligation       `json:"obligation"`
	ComponentRef string           `json:"component_ref"`
	Beneficiary  *SourceRecipient `json:"beneficiary"`
	Payable      bool             `json:"payable"`
	Reason       string           `json:"reason,omitempty"`
}

// SourceRecipient is the beneficiary a payer's authority must name.
type SourceRecipient struct {
	Role      string `json:"role"`
	Domain    string `json:"domain"`
	AccountID ids.ID `json:"account_id"`
	WalletID  ids.ID `json:"wallet_id"`
	State     string `json:"state"`
}

func (m *Module) sourceObligation(ctx context.Context, q database.Querier, id ids.ID, lock bool) (Obligation, error) {
	source, party, err := sourceParty(ctx)
	if err != nil {
		return Obligation{}, err
	}
	sql := `SELECT ` + cols + ` FROM fee_obligations WHERE id=$1 AND source=$2 AND source_party_id=$3`
	if lock {
		sql += ` FOR UPDATE`
	}
	return scan(q.QueryRow(ctx, sql, id, source, party))
}

func (m *Module) invoice(ctx context.Context, o Obligation) (SourceInvoice, error) {
	inv := SourceInvoice{Obligation: o, ComponentRef: ComponentRef(o.ID)}
	b, err := scanBeneficiary(m.rt.Pool.QueryRow(ctx, `SELECT `+bcols+` FROM fee_beneficiaries WHERE owner_type=$1 AND owner_id=$2 AND currency=$3`, o.ownerType, o.ownerID, o.Currency))
	switch {
	case err == nil:
		inv.Beneficiary = &SourceRecipient{Role: b.Role, Domain: string(platform.DomainPropertyManager), AccountID: b.OwnerID, WalletID: b.WalletID, State: b.State}
	case apperrors.CodeOf(err) != "BENEFICIARY_NOT_FOUND":
		return inv, err
	}
	switch {
	case !slices.Contains([]string{"DUE", "OVERDUE", "FAILED"}, o.State):
		inv.Reason = "STATE_" + o.State
	case o.ChargeType == "PRORATION_CREDIT":
		inv.Reason = "CREDIT_NOT_PAYABLE"
	case inv.Beneficiary == nil || inv.Beneficiary.State == "REGISTERED":
		inv.Reason = "BENEFICIARY_NOT_VERIFIED"
	default:
		inv.Payable = true
	}
	return inv, nil
}

func pathObligation(r *http.Request) (ids.ID, error) {
	id, err := ids.ParseV7(chi.URLParam(r, "obligation_id"))
	if err != nil {
		return id, apperrors.InvalidRequest("A canonical obligation_id is required.")
	}
	return id, nil
}

func (m *Module) sourceGet(w http.ResponseWriter, r *http.Request) {
	id, err := pathObligation(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	o, err := m.sourceObligation(r.Context(), m.rt.Pool, id, false)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	inv, err := m.invoice(r.Context(), o)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, inv)
}

type collectionInput struct {
	IntentID ids.ID `json:"intent_id" schema:"required"`
	QuoteID  ids.ID `json:"quote_id" schema:"required"`
}

// sourceCollection: the payer's service started a payment-service
// collection for this fee (the outcome is read back, never assumed).
func (m *Module) sourceCollection(w http.ResponseWriter, r *http.Request) {
	id, err := pathObligation(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in collectionInput
	m.rt.Command(w, r, "fees.collection", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		o, err := m.sourceObligation(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if in.IntentID.IsZero() || in.QuoteID.IsZero() {
			return domainkit.Change{}, apperrors.InvalidRequest("intent_id and quote_id are required.")
		}
		if o.State == "COLLECTION_PENDING" && o.collectionString("intent_id") == in.IntentID.String() {
			return domainkit.Change{Body: o}, nil
		}
		inv, err := m.invoice(ctx, o)
		if err != nil {
			return domainkit.Change{}, err
		}
		if !inv.Payable {
			return domainkit.Change{}, apperrors.Conflict("FEE_NOT_PAYABLE", "This fee cannot be collected now: "+inv.Reason+".")
		}
		if _, err = tx.Exec(ctx, `UPDATE fee_obligations SET collection=collection||jsonb_build_object('intent_id',$2::text,'quote_id',$3::text) WHERE id=$1`, id, in.IntentID, in.QuoteID); err != nil {
			return domainkit.Change{}, err
		}
		evs, err := m.move(ctx, tx, o, "COLLECTION_PENDING", "", in.IntentID.String(), "SOURCE", time.Hour)
		if err != nil {
			return domainkit.Change{}, err
		}
		o, err = scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM fee_obligations WHERE id=$1`, id))
		return domainkit.Change{Body: o, Events: evs, Audit: &audit.Event{Action: "fee.collection_started", TargetType: "fee_obligation", TargetID: id,
			Metadata: map[string]any{"intent_id": in.IntentID, "quote_id": in.QuoteID}}}, err
	})
}

type failedInput struct {
	ReasonCode string `json:"reason_code" schema:"required,pattern=^[A-Z][A-Z0-9_]{1,63}$"`
}

// sourceFailed: payment-service reported the collection failed or was
// cancelled; the fee is payable again (OVERDUE when past due).
func (m *Module) sourceFailed(w http.ResponseWriter, r *http.Request) {
	id, err := pathObligation(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in failedInput
	m.rt.Command(w, r, "fees.collection_failed", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		o, err := m.sourceObligation(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if o.State != "COLLECTION_PENDING" && o.State != "PENDING_READBACK" {
			return domainkit.Change{}, apperrors.Conflict("FEE_NOT_COLLECTING", "The fee is "+o.State+".")
		}
		to := "DUE"
		if o.DueOn < m.rt.Now().UTC().Format(time.DateOnly) {
			to = "OVERDUE"
		}
		evs, err := m.move(ctx, tx, o, to, in.ReasonCode, "", "SOURCE", time.Hour)
		if err != nil {
			return domainkit.Change{}, err
		}
		o, err = scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM fee_obligations WHERE id=$1`, id))
		return domainkit.Change{Body: o, Events: evs}, err
	})
}

type readbackInput struct {
	AllocationID ids.ID `json:"allocation_id" schema:"required"`
}

// sourceReadback: the payer's service allocated the collected fee; PM reads
// the allocation from payment-service as the beneficiary and settles from
// payment-service's own line state only.
func (m *Module) sourceReadback(w http.ResponseWriter, r *http.Request) {
	id, err := pathObligation(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in readbackInput
	if err := httpx.DecodeJSON(w, r, &in, domainkit.MaxBody); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	o, err := m.sourceObligation(ctx, m.rt.Pool, id, false)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if !slices.Contains([]string{"COLLECTION_PENDING", "PENDING_READBACK", "VERIFIED", "SETTLED"}, o.State) {
		domainkit.Fail(w, r, apperrors.Conflict("FEE_NOT_COLLECTING", "The fee is "+o.State+"."))
		return
	}
	if cur := o.collectionString("allocation_id"); cur != "" && cur != in.AllocationID.String() {
		domainkit.Fail(w, r, apperrors.Conflict("ALLOCATION_MISMATCH", "Another allocation already settles this fee."))
		return
	}
	o, err = m.readback(ctx, o, in.AllocationID, "SOURCE")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, o)
}

// managerReadback lets the manager ask for an immediate readback of its own
// fee's known allocation (nothing is read before the payer allocated).
func (m *Module) managerReadback(w http.ResponseWriter, r *http.Request) {
	ownerType, ownerID, err := m.subject(r)
	var id ids.ID
	if err == nil {
		id, err = pathObligation(r)
	}
	var o Obligation
	if err == nil {
		o, err = scan(m.rt.Pool.QueryRow(r.Context(), `SELECT `+cols+` FROM fee_obligations WHERE id=$1 AND manager_owner_type=$2 AND manager_owner_id=$3`, id, ownerType, ownerID))
		if errors.Is(err, pgx.ErrNoRows) {
			err = apperrors.NotFound("FEE_NOT_FOUND", "Fee obligation not found.")
		}
	}
	if err == nil {
		alloc := o.collectionString("allocation_id")
		var aid ids.ID
		if alloc != "" {
			aid, err = ids.ParseV7(alloc)
		}
		switch {
		case err != nil:
		case alloc == "":
			err = apperrors.Conflict("NO_ALLOCATION_YET", "The payer has not allocated this fee yet; there is nothing to read back.")
		default:
			o, err = m.readback(r.Context(), o, aid, "MANAGER")
		}
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, o)
}

// readback reads the allocation and moves the fee from payment-service's
// line state.
func (m *Module) readback(ctx context.Context, o Obligation, allocation ids.ID, actor string) (Obligation, error) {
	if m.payment == nil {
		return o, apperrors.Unavailable("payment-service is not configured.")
	}
	b, err := scanBeneficiary(m.rt.Pool.QueryRow(ctx, `SELECT `+bcols+` FROM fee_beneficiaries WHERE owner_type=$1 AND owner_id=$2 AND currency=$3`, o.ownerType, o.ownerID, o.Currency))
	if err != nil {
		return o, err
	}
	h := Holder{Type: o.ownerType, ID: o.ownerID}
	a, err := m.payment.Allocation(ctx, h, allocation)
	if err != nil {
		return o, downstream(err)
	}
	var line *AllocationLine
	for i := range a.Lines {
		l := &a.Lines[i]
		if l.ComponentRef == ComponentRef(o.ID) && l.WalletID != nil && *l.WalletID == b.WalletID && l.Kind == "BENEFICIARY" {
			line = l
		}
	}
	if line == nil || line.Currency != o.Currency || line.AmountMinor <= 0 || line.AmountMinor > o.AmountMinor {
		return o, apperrors.Unprocessable("ALLOCATION_NOT_FOR_THIS_FEE", "The allocation does not credit this fee to the manager's wallet.")
	}
	if ref := o.collectionString("intent_id"); ref != "" && ref != a.IntentID.String() {
		return o, apperrors.Unprocessable("ALLOCATION_NOT_FOR_THIS_FEE", "The allocation belongs to another collection.")
	}
	to := "VERIFIED"
	switch {
	case line.RefundedMinor >= line.AmountMinor:
		to = "REFUNDED" // the provider confirmed the return to the payer
	case slices.Contains(lineSettled, line.State):
		to = "SETTLED"
	case slices.Contains(lineReversed, line.State):
		to = "REVERSED"
	}
	collection, _ := json.Marshal(map[string]any{"allocation_id": a.ID, "intent_id": a.IntentID, "quote_id": a.QuoteID, "line_id": line.ID, "net_minor": line.AmountMinor,
		"commission_minor": o.AmountMinor - line.AmountMinor, "line_state": line.State, "released_minor": line.ReleasedMinor, "reserved_minor": line.ReservedMinor, "paid_minor": line.PaidMinor, "refunded_minor": line.RefundedMinor, "read_at": m.rt.Now().UTC()})
	err = database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		cur, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM fee_obligations WHERE id=$1 FOR UPDATE`, o.ID))
		if err != nil {
			return err
		}
		if cur.State == "DISPUTED" && to != "REVERSED" && to != "REFUNDED" {
			to = "DISPUTED" // a held fee keeps its hold; the readback is still recorded
		}
		if _, err = tx.Exec(ctx, `UPDATE fee_obligations SET collection=collection||$2::jsonb WHERE id=$1`, o.ID, collection); err != nil {
			return err
		}
		evs, err := m.move(ctx, tx, cur, to, "", a.IntentID.String(), actor, 30*time.Minute)
		if err != nil {
			return err
		}
		return m.rt.Commit(ctx, tx, domainkit.Change{Events: evs})
	})
	if err != nil {
		return o, err
	}
	return scan(m.rt.Pool.QueryRow(ctx, `SELECT `+cols+` FROM fee_obligations WHERE id=$1`, o.ID))
}

type decisionInput struct {
	Decision   string  `json:"decision" schema:"required,enum=APPROVE|REJECT"`
	ReasonCode *string `json:"reason_code,omitempty" schema:"pattern=^[A-Z][A-Z0-9_]{1,63}$"`
}

// sourceApproveService: the payer approves (DUE) or rejects (CANCELLED) an
// additional service fee the manager requested.
func (m *Module) sourceApproveService(w http.ResponseWriter, r *http.Request) {
	id, err := pathObligation(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in decisionInput
	m.rt.Command(w, r, "fees.service_decision", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		o, err := m.sourceObligation(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if o.State != "AWAITING_APPROVAL" {
			return domainkit.Change{}, apperrors.Conflict("FEE_NOT_AWAITING_APPROVAL", "The fee is "+o.State+".")
		}
		to, reason := "DUE", ""
		if in.Decision == "REJECT" {
			to, reason = "CANCELLED", "REJECTED_BY_PAYER"
			if in.ReasonCode != nil {
				reason = *in.ReasonCode
			}
		}
		evs, err := m.move(ctx, tx, o, to, reason, "", "SOURCE", time.Hour)
		if err != nil {
			return domainkit.Change{}, err
		}
		o, err = scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM fee_obligations WHERE id=$1`, id))
		return domainkit.Change{Body: o, Events: evs, Audit: &audit.Event{Action: "fee.service_" + strings.ToLower(in.Decision), TargetType: "fee_obligation", TargetID: id}}, err
	})
}

// ---- admin remedies and payout approvals ----

type remedyInput struct {
	Action     string `json:"action" schema:"required,enum=WAIVE|HOLD|RELEASE_HOLD|RECORD_REFUND"`
	ReasonCode string `json:"reason_code" schema:"required,pattern=^[A-Z][A-Z0-9_]{1,63}$"`
	CaseRef    string `json:"case_ref" schema:"required,min=3,max=120"`
}

// adminRemedy applies an admin-service fee dispute decision: waive the fee
// (CANCELLED, only before collection), hold it (DISPUTED), release the hold
// (back to DUE), or record a refund (REFUNDED) that payment-service has already
// confirmed on the manager's line; a claimed refund is refused.
func (m *Module) adminRemedy(w http.ResponseWriter, r *http.Request) {
	id, err := pathObligation(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in remedyInput
	m.rt.Command(w, r, "fees.admin_remedy", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if _, err := domainkit.RequireCaller(ctx, platform.AdminService); err != nil {
			return domainkit.Change{}, err
		}
		o, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM fee_obligations WHERE id=$1 FOR UPDATE`, id))
		if err != nil {
			return domainkit.Change{}, err
		}
		to := ""
		switch in.Action {
		case "WAIVE":
			if slices.Contains([]string{"DUE", "OVERDUE", "DISPUTED", "AWAITING_APPROVAL", "FAILED"}, o.State) {
				to = "CANCELLED"
			}
		case "HOLD":
			if !final[o.State] && o.State != "DISPUTED" {
				to = "DISPUTED"
			}
		case "RELEASE_HOLD":
			if o.State == "DISPUTED" {
				to = "DUE"
				if o.collectionString("allocation_id") != "" {
					to = "VERIFIED" // re-read from payment by the sweep
				}
			}
		case "RECORD_REFUND":
			if slices.Contains([]string{"VERIFIED", "SETTLED", "DISPUTED"}, o.State) && o.collectionString("allocation_id") != "" {
				var c struct {
					Net      int64 `json:"net_minor"`
					Refunded int64 `json:"refunded_minor"`
				}
				_ = json.Unmarshal(o.Collection, &c)
				if c.Net <= 0 || c.Refunded < c.Net {
					return domainkit.Change{}, apperrors.Conflict("REFUND_NOT_CONFIRMED", "payment-service has not confirmed a full refund of this fee.")
				}
				to = "REFUNDED"
			}
		}
		if to == "" {
			return domainkit.Change{}, apperrors.Conflict("REMEDY_NOT_APPLICABLE", in.Action+" does not apply to a "+o.State+" fee.")
		}
		evs, err := m.move(ctx, tx, o, to, in.ReasonCode, "", "ADMIN", time.Minute)
		if err != nil {
			return domainkit.Change{}, err
		}
		o, err = scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM fee_obligations WHERE id=$1`, id))
		return domainkit.Change{Body: o, Events: evs, Audit: &audit.Event{Action: "fee.admin_remedy", TargetType: "fee_obligation", TargetID: id,
			Metadata: map[string]any{"action": in.Action, "reason_code": in.ReasonCode, "case_ref": in.CaseRef}}}, err
	})
}

// PayoutView is a payout request.
type PayoutView struct {
	ID            ids.ID    `json:"id"`
	BeneficiaryID ids.ID    `json:"beneficiary_id"`
	ObligationID  ids.ID    `json:"obligation_id"`
	LineID        ids.ID    `json:"line_id"`
	AmountMinor   int64     `json:"amount_minor"`
	Currency      string    `json:"currency"`
	ApprovalID    *ids.ID   `json:"approval_id"`
	PayoutRef     *ids.ID   `json:"payout_ref"`
	State         string    `json:"state"`
	ReasonCode    *string   `json:"reason_code"`
	Version       int64     `json:"version"`
	CreatedAt     time.Time `json:"created_at"`
}

const pcols = `id,beneficiary_id,obligation_id,line_id,amount_minor,currency,approval_id,payout_ref,state,reason_code,version,created_at`

func scanPayout(row pgx.Row) (PayoutView, error) {
	var p PayoutView
	err := row.Scan(&p.ID, &p.BeneficiaryID, &p.ObligationID, &p.LineID, &p.AmountMinor, &p.Currency, &p.ApprovalID, &p.PayoutRef, &p.State, &p.ReasonCode, &p.Version, &p.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, apperrors.NotFound("PAYOUT_NOT_FOUND", "Payout not found.")
	}
	return p, err
}

type payoutInput struct {
	ObligationID        ids.ID  `json:"obligation_id" schema:"required"`
	FirmID              *ids.ID `json:"firm_id,omitempty"`
	ExpectedAmount      *int64  `json:"expected_amount_minor,omitempty" schema:"min=1"`
	ExpectedCurrency    *string `json:"expected_currency,omitempty" schema:"pattern=^[A-Z]{3}$"`
	ExpectedDestination *ids.ID `json:"expected_payout_account_id,omitempty"`
	ExpectedLine        *ids.ID `json:"expected_line_id,omitempty"`
}

// Payment counts paid funds inside the total reserved. Older snapshots
// without the reserved amount must be refreshed before a request.
type allocationSnapshot struct {
	LineID   ids.ID `json:"line_id"`
	State    string `json:"line_state"`
	Released *int64 `json:"released_minor"`
	Reserved *int64 `json:"reserved_minor"`
	Paid     *int64 `json:"paid_minor"`
	Net      int64  `json:"net_minor"`
}

func (a allocationSnapshot) available() (int64, bool) {
	if a.Released == nil || a.Reserved == nil || a.Paid == nil || *a.Paid < 0 || *a.Reserved < *a.Paid || *a.Released < *a.Reserved || a.Net < *a.Released || a.Net <= 0 {
		return 0, false
	}
	switch a.State {
	case "PAID_OUT":
		return 0, true
	case "AVAILABLE", "RELEASED", "WITHDRAWAL_RESERVED":
		return *a.Released - *a.Reserved, true
	default:
		return 0, false
	}
}

// requestPayout asks for the payout of a settled fee's released earnings:
// it waits for an admin approval at payment-service, then payment-service
// pays the verified payout account.
func (m *Module) requestPayout(w http.ResponseWriter, r *http.Request) {
	var in payoutInput
	m.rt.Command(w, r, "fees.payout_request", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		h, err := m.holderFor(ctx, in.FirmID, firms.CapFirmManage)
		if err != nil {
			return domainkit.Change{}, err
		}
		o, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM fee_obligations WHERE id=$1 AND manager_owner_type=$2 AND manager_owner_id=$3 FOR UPDATE`, in.ObligationID, h.Type, h.ID))
		if err != nil {
			return domainkit.Change{}, err
		}
		b, err := scanBeneficiary(tx.QueryRow(ctx, `SELECT `+bcols+` FROM fee_beneficiaries WHERE owner_type=$1 AND owner_id=$2 AND currency=$3`, h.Type, h.ID, o.Currency))
		if apperrors.CodeOf(err) == "BENEFICIARY_NOT_FOUND" {
			return domainkit.Change{}, apperrors.Unprocessable("PAYOUT_ACCOUNT_REQUIRED", "Register a verified payout account first.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		var c allocationSnapshot
		if err = json.Unmarshal(o.Collection, &c); err != nil {
			return domainkit.Change{}, apperrors.Conflict("PAYMENT_READBACK_REQUIRED", "Refresh the fee from Payment before requesting a payout.")
		}
		amount, confirmed := c.available()
		switch {
		case o.State != "SETTLED" || c.LineID.IsZero():
			return domainkit.Change{}, apperrors.Conflict("FEE_NOT_SETTLED", "Only a settled fee's released earnings can be paid out.")
		case b.State != "PAYOUT_READY" || b.PayoutAccountID == nil:
			return domainkit.Change{}, apperrors.Unprocessable("PAYOUT_ACCOUNT_REQUIRED", "Register a verified payout account first.")
		case !confirmed:
			return domainkit.Change{}, apperrors.Conflict("PAYMENT_READBACK_REQUIRED", "Refresh the fee from Payment before requesting a payout.")
		case amount <= 0:
			return domainkit.Change{}, apperrors.Conflict("NOTHING_TO_PAY_OUT", "There are no unreserved released earnings for this fee.")
		}
		if (in.ExpectedAmount != nil && amount != *in.ExpectedAmount) || (in.ExpectedCurrency != nil && o.Currency != *in.ExpectedCurrency) || (in.ExpectedDestination != nil && *b.PayoutAccountID != *in.ExpectedDestination) || (in.ExpectedLine != nil && c.LineID != *in.ExpectedLine) {
			return domainkit.Change{}, apperrors.Conflict("PAYOUT_CHANGED", "Review the new destination and available amount before confirming.")
		}
		p, err := scanPayout(tx.QueryRow(ctx, `INSERT INTO fee_payouts(id,beneficiary_id,obligation_id,line_id,amount_minor,currency,requested_by,state) VALUES($1,$2,$3,$4,$5,$6,$7,'PENDING_APPROVAL')
			ON CONFLICT (line_id) DO NOTHING RETURNING `+pcols, ids.New(), b.ID, o.ID, c.LineID, amount, o.Currency, domainkit.ActorID(ctx)))
		if apperrors.CodeOf(err) == "PAYOUT_NOT_FOUND" {
			return domainkit.Change{}, apperrors.Conflict("PAYOUT_EXISTS", "A payout of these earnings was already requested.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = admincases.Enqueue(ctx, tx, admincases.Request{Kind: "PAYOUT_APPROVAL", Reference: "fee_payout:" + p.ID.String(), Title: "Manager payout approval",
			Summary: "Payout of settled fee " + o.ID.String(), AmountMinor: &amount, Currency: &o.Currency,
			Attributes: map[string]any{"line_id": c.LineID, "wallet_id": b.WalletID, "payout_account_id": b.PayoutAccountID, "holder_type": h.Type, "holder_id": h.ID}}); err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.rt.Event(ctx, "property_manager.payout.updated.v1", "fee_payout", p.ID, map[string]any{"payout_id": p.ID, "holder_type": h.Type, "holder_id": h.ID,
			"obligation_id": o.ID, "line_id": c.LineID, "wallet_id": b.WalletID, "payout_account_id": b.PayoutAccountID, "amount_minor": amount, "currency": o.Currency, "state": "PENDING_APPROVAL"})
		return domainkit.Change{Status: http.StatusCreated, Body: p, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "fee.payout_requested", TargetType: "fee_payout", TargetID: p.ID}}, err
	})
}

func (m *Module) listPayouts(w http.ResponseWriter, r *http.Request) {
	firm, err := firmParam(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	h, err := m.holderFor(r.Context(), firm, firms.CapFinanceView)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	q := r.URL.Query()
	limit, offset, err := api.PageBounds(q, 200)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var obligation *ids.ID
	if q.Has("obligation_id") {
		id, err := ids.ParseV7(q.Get("obligation_id"))
		if err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Invalid fee reference."))
			return
		}
		obligation = &id
	}
	m.payoutList(w, r, limit, `SELECT p.`+strings.ReplaceAll(pcols, ",", ",p.")+` FROM fee_payouts p JOIN fee_beneficiaries b ON b.id=p.beneficiary_id WHERE b.owner_type=$1 AND b.owner_id=$2 AND ($3::uuid IS NULL OR p.obligation_id=$3) ORDER BY p.created_at DESC,p.id DESC LIMIT $4 OFFSET $5`, h.Type, h.ID, obligation, limit+1, offset)
}

func (m *Module) adminPayouts(w http.ResponseWriter, r *http.Request) {
	if _, err := domainkit.RequireCaller(r.Context(), platform.AdminService); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	state := r.URL.Query().Get("state")
	if state == "" {
		state = "PENDING_APPROVAL"
	}
	m.payoutList(w, r, 0, `SELECT `+pcols+` FROM fee_payouts WHERE state=$1 ORDER BY created_at LIMIT 200`, state)
}

func (m *Module) payoutList(w http.ResponseWriter, r *http.Request, limit int, sql string, args ...any) {
	rows, err := m.rt.Pool.Query(r.Context(), sql, args...)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []PayoutView{}
	for rows.Next() {
		p, err := scanPayout(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if limit > 0 {
		domainkit.Data(w, http.StatusOK, map[string]any{"items": out[:min(len(out), limit)], "has_more": len(out) > limit})
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

type payoutDecisionInput struct {
	Decision   string  `json:"decision" schema:"required,enum=APPROVE|REJECT"`
	ApprovalID *ids.ID `json:"approval_id,omitempty" doc:"APPROVE: the payment-service withdrawal approval admin-service recorded"`
	ReasonCode string  `json:"reason_code" schema:"required,pattern=^[A-Z][A-Z0-9_]{1,63}$"`
}

// adminPayoutDecision: admin-service approved the withdrawal at
// payment-service (approval_id) or rejected the request. The sweep then
// asks payment-service to execute an approved payout.
func (m *Module) adminPayoutDecision(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseV7(chi.URLParam(r, "payout_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A canonical payout_id is required."))
		return
	}
	var in payoutDecisionInput
	m.rt.Command(w, r, "fees.payout_decision", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if _, err := domainkit.RequireCaller(ctx, platform.AdminService); err != nil {
			return domainkit.Change{}, err
		}
		p, err := scanPayout(tx.QueryRow(ctx, `SELECT `+pcols+` FROM fee_payouts WHERE id=$1 FOR UPDATE`, id))
		if err != nil {
			return domainkit.Change{}, err
		}
		if p.State != "PENDING_APPROVAL" {
			return domainkit.Change{}, apperrors.Conflict("PAYOUT_DECIDED", "The payout is "+p.State+".")
		}
		to := "REJECTED"
		if in.Decision == "APPROVE" {
			if in.ApprovalID == nil || in.ApprovalID.IsZero() {
				return domainkit.Change{}, apperrors.InvalidRequest("APPROVE needs the payment-service approval_id.")
			}
			to = "APPROVED"
		}
		if p, err = scanPayout(tx.QueryRow(ctx, `UPDATE fee_payouts SET state=$2,approval_id=$3,reason_code=$4,version=version+1,updated_at=now() WHERE id=$1 RETURNING `+pcols, id, to, in.ApprovalID, in.ReasonCode)); err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.payoutEvent(ctx, p)
		return domainkit.Change{Body: p, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "fee.payout_" + strings.ToLower(in.Decision), TargetType: "fee_payout", TargetID: id,
			Metadata: map[string]any{"reason_code": in.ReasonCode}}}, err
	})
}

func (m *Module) payoutEvent(ctx context.Context, p PayoutView) (events.Envelope, error) {
	return m.rt.Event(ctx, "property_manager.payout.updated.v1", "fee_payout", p.ID, map[string]any{"payout_id": p.ID, "obligation_id": p.ObligationID, "line_id": p.LineID,
		"amount_minor": p.AmountMinor, "currency": p.Currency, "state": p.State})
}

// ---- sweeps ----

// remind moves fees past their due date to OVERDUE and re-announces
// overdue fees (the payer's source service notifies the payer from the
// property_manager.fee.updated.v1 event).
func (m *Module) remind(ctx context.Context) error {
	rows, err := m.rt.Pool.Query(ctx, `SELECT `+cols+` FROM fee_obligations WHERE (state='DUE' AND due_on<current_date) OR (state='OVERDUE' AND (last_reminded_at IS NULL OR last_reminded_at<now()-make_interval(secs=>$1))) LIMIT 200`,
		overdueReminderEvery.Seconds())
	if err != nil {
		return err
	}
	var due []Obligation
	for rows.Next() {
		o, err := scan(rows)
		if err != nil {
			rows.Close()
			return err
		}
		due = append(due, o)
	}
	rows.Close()
	for _, o := range due {
		if err := database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			cur, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM fee_obligations WHERE id=$1 FOR UPDATE`, o.ID))
			if err != nil || (cur.State != "DUE" && cur.State != "OVERDUE") {
				return err
			}
			var evs []events.Envelope
			if cur.State == "DUE" {
				if evs, err = m.move(ctx, tx, cur, "OVERDUE", "PAST_DUE", "", "BILLING", time.Hour); err != nil {
					return err
				}
			} else {
				ev, err := m.feeEvent(ctx, cur, "OVERDUE")
				if err != nil {
					return err
				}
				evs = []events.Envelope{ev}
			}
			if _, err = tx.Exec(ctx, `UPDATE fee_obligations SET reminders=reminders+1,last_reminded_at=now() WHERE id=$1`, o.ID); err != nil {
				return err
			}
			return m.rt.Commit(ctx, tx, domainkit.Change{Events: evs})
		}); err != nil {
			return err
		}
	}
	return nil
}

// rereadVerified re-reads collected fees until payment-service releases (or
// reverses) the manager's line.
func (m *Module) rereadVerified(ctx context.Context) error {
	if m.payment == nil {
		return nil
	}
	rows, err := m.rt.Pool.Query(ctx, `SELECT `+cols+` FROM fee_obligations WHERE state IN ('VERIFIED','PENDING_READBACK','SETTLED','DISPUTED') AND collection ? 'allocation_id'
		AND coalesce(collection->>'line_state','') NOT IN ('PAID_OUT','REVERSED','CORRECTED') AND next_attempt_at<=now() ORDER BY next_attempt_at LIMIT 100`)
	if err != nil {
		return err
	}
	var list []Obligation
	for rows.Next() {
		o, err := scan(rows)
		if err != nil {
			rows.Close()
			return err
		}
		list = append(list, o)
	}
	rows.Close()
	for _, o := range list {
		alloc, err := ids.ParseV7(o.collectionString("allocation_id"))
		if err != nil {
			continue
		}
		if _, err := m.readback(ctx, o, alloc, "PAYMENT"); err != nil {
			m.rt.Log.WarnContext(ctx, "fee readback deferred", "obligation_id", o.ID, "error", err)
			_, _ = m.rt.Pool.Exec(ctx, `UPDATE fee_obligations SET next_attempt_at=now()+interval '15 minutes' WHERE id=$1`, o.ID)
		}
	}
	return nil
}

// payouts executes approved payouts at payment-service and reads them back.
func (m *Module) payouts(ctx context.Context) error {
	if m.payment == nil {
		return nil
	}
	rows, err := m.rt.Pool.Query(ctx, `SELECT p.`+strings.ReplaceAll(pcols, ",", ",p.")+`,b.owner_type,b.owner_id,(a.attributes->>'wallet_id')::uuid,(a.attributes->>'payout_account_id')::uuid
        FROM fee_payouts p JOIN fee_beneficiaries b ON b.id=p.beneficiary_id
        JOIN admin_case_requests a ON a.kind='PAYOUT_APPROVAL' AND a.reference='fee_payout:'||p.id::text
          AND a.amount_minor=p.amount_minor AND a.currency=p.currency
          AND a.attributes->>'line_id'=p.line_id::text AND a.attributes->>'holder_id'=b.owner_id::text
          AND a.attributes->>'holder_type'=b.owner_type
        WHERE (p.state IN ('APPROVED','INITIATED','PENDING_READBACK') AND p.updated_at<=now()
           OR p.state='PAID' AND p.payout_ref IS NOT NULL AND p.updated_at<now()-interval '6 hours')
        ORDER BY p.state='PAID',p.updated_at,p.id LIMIT 50`)
	if err != nil {
		return err
	}
	type item struct {
		p       PayoutView
		h       Holder
		wallet  ids.ID
		account *ids.ID
	}
	var list []item
	for rows.Next() {
		var x item
		if err = rows.Scan(&x.p.ID, &x.p.BeneficiaryID, &x.p.ObligationID, &x.p.LineID, &x.p.AmountMinor, &x.p.Currency, &x.p.ApprovalID, &x.p.PayoutRef, &x.p.State, &x.p.ReasonCode,
			&x.p.Version, &x.p.CreatedAt, &x.h.Type, &x.h.ID, &x.wallet, &x.account); err != nil {
			rows.Close()
			return err
		}
		list = append(list, x)
	}
	rows.Close()
	for _, x := range list {
		// Original case terms are immutable. Never redirect an existing request
		// to the current beneficiary destination after an account change.
		if x.account == nil || x.p.ApprovalID == nil {
			continue
		}
		var out Payout
		var callErr error
		if x.p.PayoutRef != nil {
			out, callErr = m.payment.Payout(ctx, x.h, *x.p.PayoutRef)
		} else {
			// A lost response or a still-running request can have committed.
			// Payment deduplicates this exact withdrawal by its original key.
			out, callErr = m.payment.Withdraw(ctx, x.h, Withdrawal{ApprovalID: *x.p.ApprovalID, LineID: x.p.LineID, WalletID: x.wallet, PayoutAccountID: *x.account, AmountMinor: x.p.AmountMinor}, "pm-payout:"+x.p.ID.String())
		}
		to, reason := "PENDING_READBACK", ""
		var ref *ids.ID
		switch {
		case callErr != nil:
			reason = "PAYMENT_READBACK_REQUIRED"
		case !out.matches(x.p, x.wallet, *x.account):
			reason = "PAYMENT_CONTEXT_MISMATCH"
		default:
			to = payoutState(out.State)
			ref = &out.ID
		}
		if x.p.State == "PAID" && to != "REVERSED" {
			// A late/failed poll never downgrades a confirmed transfer.
			_, err = m.rt.Pool.Exec(ctx, `UPDATE fee_payouts SET updated_at=now() WHERE id=$1 AND version=$2 AND state='PAID'`, x.p.ID, x.p.Version)
			if err != nil {
				return err
			}
			continue
		}
		if to == x.p.State && (ref == nil || x.p.PayoutRef != nil) && ((reason == "" && x.p.ReasonCode == nil) || (x.p.ReasonCode != nil && *x.p.ReasonCode == reason)) {
			_, err = m.rt.Pool.Exec(ctx, `UPDATE fee_payouts SET updated_at=now()+interval '1 minute' WHERE id=$1 AND version=$2 AND state=$3`, x.p.ID, x.p.Version, x.p.State)
			if err != nil {
				return err
			}
			continue
		}
		if err := database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			var rc *string
			if reason != "" {
				rc = &reason
			}
			p, err := scanPayout(tx.QueryRow(ctx, `UPDATE fee_payouts SET state=$2,payout_ref=coalesce($3,payout_ref),reason_code=$4,version=version+1,updated_at=now() WHERE id=$1 AND version=$5 AND state=$6 RETURNING `+pcols, x.p.ID, to, ref, rc, x.p.Version, x.p.State))
			if apperrors.CodeOf(err) == "PAYOUT_NOT_FOUND" {
				return nil
			} // a newer observation won
			if err != nil {
				return err
			}
			ev, err := m.payoutEvent(ctx, p)
			if err != nil {
				return err
			}
			return m.rt.Commit(ctx, tx, domainkit.Change{Events: []events.Envelope{ev}})
		}); err != nil {
			return err
		}
	}
	return nil
}

func (v Payout) matches(p PayoutView, wallet, account ids.ID) bool {
	return !v.ID.IsZero() && (p.PayoutRef == nil || v.ID == *p.PayoutRef) && v.LineID == p.LineID && v.WalletID == wallet && v.PayoutAccountID == account && v.Currency == p.Currency && v.AmountMinor == p.AmountMinor
}

func payoutState(s string) string {
	switch s {
	case "CONFIRMED_PAID", "PAID", "CONFIRMED", "SUCCEEDED", "PAID_OUT":
		return "PAID"
	case "CONFIRMED_FAILED", "FAILED", "REJECTED":
		return "FAILED"
	case "REVERSED":
		return "REVERSED"
	case "RESERVED", "SUBMITTING", "PROCESSING", "OTP_REQUIRED", "REVIEW_REQUIRED", "INITIATED":
		return "INITIATED"
	}
	return "PENDING_READBACK"
}

// ---- percentage fees from verified outcomes ----

// Revenue reads the payer's verified revenue for a percentage basis from its
// source service. Only payment-verified amounts count (never pending, failed
// or reversed revenue).
type Revenue func(ctx context.Context, source string, holder, agreement ids.ID, basis string, from, to time.Time) (int64, string, error)

// SetRevenue wires the source revenue port.
func (m *Module) SetRevenue(r Revenue) { m.revenue = r }

// OwnerRevenue reads verified revenue from the agreement's source: the
// owner service for an owner agreement, Business for a Business agreement
// (each computes it from payment-verified collections only).
func OwnerRevenue(rt *domainkit.Runtime) Revenue {
	return func(ctx context.Context, source string, holder, agreement ids.ID, basis string, from, to time.Time) (int64, string, error) {
		if source == "BUSINESS" {
			return businessRevenue(ctx, rt, agreement, basis, from, to)
		}
		if source != "OWNER" {
			return 0, "", apperrors.Unavailable("No verified revenue source for " + source + ".")
		}
		var out struct {
			VerifiedMinor int64  `json:"verified_minor"`
			Currency      string `json:"currency"`
		}
		q := url.Values{"basis": {basis}, "from": {from.Format(time.DateOnly)}, "to": {to.Format(time.DateOnly)}}
		err := rt.CallOwner(ctx, holder, http.MethodGet, "/manager-agreements/"+agreement.String()+"/verified-revenue?"+q.Encode(), "", nil, &out)
		return out.VerifiedMinor, out.Currency, err
	}
}

// businessRevenue reads the verified revenue of a Business agreement's
// properties from Business for the agreement's organisation.
func businessRevenue(ctx context.Context, rt *domainkit.Runtime, agreement ids.ID, basis string, from, to time.Time) (int64, string, error) {
	var org ids.ID
	if err := rt.Pool.QueryRow(ctx, `SELECT source_party_id FROM management_agreements WHERE id=$1 AND source='BUSINESS'`, agreement).Scan(&org); err != nil {
		return 0, "", err
	}
	var out struct {
		VerifiedMinor int64  `json:"verified_minor"`
		Currency      string `json:"currency"`
	}
	q := url.Values{"basis": {basis}, "from": {from.Format(time.DateOnly)}, "to": {to.Format(time.DateOnly)}}
	err := rt.CallBusiness(ctx, org, http.MethodGet, "/manager-agreements/"+agreement.String()+"/verified-revenue?"+q.Encode(), "", nil, &out)
	return out.VerifiedMinor, out.Currency, err
}

// billPercentage bills each completed period of a percentage agreement from
// the verified revenue of that period (once; read again until available).
func (m *Module) billPercentage(ctx context.Context) error {
	if m.revenue == nil {
		return nil
	}
	rows, err := m.rt.Pool.Query(ctx, `SELECT a.id,a.source,a.source_party_id,a.manager_owner_type,a.manager_owner_id,a.starts_on,a.ends_on,v.id,q.interval,q.currency,pv.rule
		FROM management_agreements a JOIN agreement_versions v ON v.agreement_id=a.id AND v.number=1 JOIN fee_quotes q ON q.id=v.quote_id JOIN price_book_versions pv ON pv.id=q.price_book_version_id
		WHERE a.state IN ('ACTIVE','TERMINATED','EXPIRED') AND q.estimated LIMIT 200`)
	if err != nil {
		return err
	}
	type agr struct {
		id, party, owner, version ids.ID
		source, ownerType         string
		starts, ends              time.Time
		interval, currency        string
		rule                      pricing.Rule
	}
	var list []agr
	for rows.Next() {
		var a agr
		var raw []byte
		if err = rows.Scan(&a.id, &a.source, &a.party, &a.ownerType, &a.owner, &a.starts, &a.ends, &a.version, &a.interval, &a.currency, &raw); err != nil {
			rows.Close()
			return err
		}
		if json.Unmarshal(raw, &a.rule) == nil && a.rule.Percent != nil {
			list = append(list, a)
		}
	}
	rows.Close()
	today := m.rt.Now().UTC().Truncate(24 * time.Hour)
	for _, a := range list {
		months := periodMonths[a.interval]
		if months == 0 {
			months = 1
		}
		for at := a.starts; at.Before(a.ends); at = at.AddDate(0, months, 0) {
			end := at.AddDate(0, months, 0)
			if end.After(a.ends) {
				end = a.ends
			}
			if end.After(today) {
				break
			}
			var exists bool
			if err := m.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM fee_obligations WHERE agreement_id=$1 AND period_start=$2 AND charge_type='PERCENTAGE_FEE')`, a.id, at).Scan(&exists); err != nil {
				return err
			}
			if exists {
				continue
			}
			base, currency, err := m.revenue(ctx, a.source, a.owner, a.id, a.rule.Percent.Basis, at, end)
			if err != nil {
				m.rt.Log.WarnContext(ctx, "percentage basis unavailable", "agreement_id", a.id, "error", err)
				break
			}
			if currency != "" && currency != a.currency {
				m.rt.Log.WarnContext(ctx, "percentage basis currency mismatch", "agreement_id", a.id)
				break
			}
			fee, err := pricing.PercentFee(*a.rule.Percent, base)
			if err != nil || fee <= 0 {
				continue
			}
			basis, _ := json.Marshal(map[string]any{"basis": a.rule.Percent.Basis, "basis_points": a.rule.Percent.BasisPoints, "verified_base_minor": base,
				"min_minor": a.rule.Percent.MinMinor, "cap_minor": a.rule.Percent.CapMinor, "period": map[string]string{"from": at.Format(time.DateOnly), "to": end.Format(time.DateOnly)}})
			if err := database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
				id := ids.New()
				tag, err := tx.Exec(ctx, `INSERT INTO fee_obligations(id,agreement_id,agreement_version_id,source,source_party_id,manager_owner_type,manager_owner_id,charge_type,charge_instance,period_start,period_end,
						currency,amount_minor,basis,idempotency_key,due_on) VALUES($1,$2,$3,$4,$5,$6,$7,'PERCENTAGE_FEE','pct',$8,$9,$10,$11,$12,$13,$14)
					ON CONFLICT (agreement_id,period_start,charge_type,charge_instance) DO NOTHING`,
					id, a.id, a.version, a.source, a.party, a.ownerType, a.owner, at, end, a.currency, fee, basis, "pm-fee:"+a.id.String()+":"+at.Format(time.DateOnly)+":PERCENTAGE_FEE:pct", end.AddDate(0, 0, PaymentTermsDays))
				if err != nil || tag.RowsAffected() == 0 {
					return err
				}
				if _, err = tx.Exec(ctx, `INSERT INTO fee_obligation_history(id,obligation_id,to_state,actor) VALUES($1,$2,'DUE','BILLING')`, ids.New(), id); err != nil {
					return err
				}
				o, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM fee_obligations WHERE id=$1`, id))
				if err != nil {
					return err
				}
				ev, err := m.feeEvent(ctx, o, "DUE")
				if err != nil {
					return err
				}
				return m.rt.Commit(ctx, tx, domainkit.Change{Events: []events.Envelope{ev}})
			}); err != nil {
				return err
			}
		}
	}
	return nil
}
