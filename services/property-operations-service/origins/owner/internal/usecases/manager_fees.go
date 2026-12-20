package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/payment"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/schema"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// Manager fees (approved design): the owner who appointed the manager pays
// the agreed fee inside CosmicForge. property-manager-service owns the fee
// obligation (amount from the accepted agreement version); the owner app
// shows the invoice, the owner pays through payment-service (provider
// checkout on a quote locked for the owner's wallet under the Admin-authored
// MANAGER_FEE policy); a worker allocates the manager's share to an
// authority the owner service issues for the mandate (payment-service posts
// the policy's platform commission), releases it on mandate, agreement and
// service-period evidence, and tells property-manager-service, which reads
// the allocation back from payment-service before it settles the fee.

// AggManagerFee is the audit aggregate of a manager fee payment.
const AggManagerFee = "manager_fee_payment"

// ManagerFeePayments is the payment-service subset the fee flow uses.
type ManagerFeePayments interface {
	Snapshot(ctx context.Context, account ids.ID) (payment.WalletSnapshot, error)
	ResolveFeePolicy(ctx context.Context, account ids.ID, jurisdiction, currency string, at time.Time) (payment.FeePolicy, error)
	LockFeeQuote(ctx context.Context, account ids.ID, q payment.FeeQuote, key string) (payment.AcceptedQuote, error)
	CreateAcceptedCollection(ctx context.Context, account ids.ID, quote payment.AcceptedQuote, email string) (payment.CollectionIntent, error)
	Collection(ctx context.Context, id ids.ID) (payment.CollectionIntent, error)
	PutFeeAuthority(ctx context.Context, account ids.ID, a payment.FeeAuthority, key string) error
	Allocate(ctx context.Context, intent ids.ID, lines []payment.CoreLineInput, key string) (payment.CoreAllocation, error)
	SubmitEvidence(ctx context.Context, in payment.CoreEvidence) error
	Release(ctx context.Context, in payment.CoreRelease, key string) (ids.ID, error)
	LegalEntityName() string
}

func (s *Service) feePayments() (ManagerFeePayments, error) {
	p, ok := s.walletRegistration.(ManagerFeePayments)
	if !ok || p == nil {
		return nil, unavailable("Manager fee payment", "payment-service")
	}
	return p, nil
}

// feeInvoice is property-manager-service's payer invoice.
type feeInvoice struct {
	Obligation struct {
		ID                 ids.ID  `json:"id"`
		AgreementID        ids.ID  `json:"agreement_id"`
		AgreementVersionID ids.ID  `json:"agreement_version_id"`
		ChargeType         string  `json:"charge_type"`
		PeriodStart        string  `json:"period_start"`
		PeriodEnd          string  `json:"period_end"`
		DueOn              string  `json:"due_on"`
		Currency           string  `json:"currency"`
		AmountMinor        int64   `json:"amount_minor"`
		State              string  `json:"state"`
		Description        *string `json:"description"`
	} `json:"obligation"`
	ComponentRef string `json:"component_ref"`
	Beneficiary  *struct {
		Role      string `json:"role"`
		Domain    string `json:"domain"`
		AccountID ids.ID `json:"account_id"`
		WalletID  ids.ID `json:"wallet_id"`
		State     string `json:"state"`
	} `json:"beneficiary"`
	Payable bool   `json:"payable"`
	Reason  string `json:"reason"`
}

func ownerActor(ctx context.Context, owner ids.ID) context.Context {
	return requestcontext.WithActor(ctx, requestcontext.Actor{Domain: "individual-owner", ID: owner})
}

func (s *Service) invoiceOf(ctx context.Context, owner, obligation ids.ID) (feeInvoice, json.RawMessage, error) {
	var inv feeInvoice
	m, err := s.managers()
	if err != nil {
		return inv, nil, err
	}
	raw, err := m.Fees(ownerActor(ctx, owner), http.MethodGet, "/"+obligation.String(), nil, nil, "")
	if err != nil {
		return inv, nil, pmError(err)
	}
	return inv, raw, json.Unmarshal(raw, &inv)
}

// agreementAssignment is the owner's assignment for a PM agreement on a
// property the subject may manage manager appointments on.
func (s *Service) agreementAssignment(ctx context.Context, subj authz.Subject, agreement ids.ID, action authz.Action) (ids.ID, ids.ID, error) {
	rows, err := s.Pool.Query(ctx, `SELECT l.property_id,l.assignment_id FROM manager_agreement_links l JOIN manager_assignments a ON a.id=l.assignment_id
		WHERE l.pm_agreement_id=$1 ORDER BY (a.status IN ('ACTIVE','EXPIRING')) DESC, l.created_at`, agreement)
	if err != nil {
		return ids.Nil, ids.Nil, err
	}
	type link struct{ property, assignment ids.ID }
	var links []link
	for rows.Next() {
		var l link
		if err = rows.Scan(&l.property, &l.assignment); err != nil {
			rows.Close()
			return ids.Nil, ids.Nil, err
		}
		links = append(links, l)
	}
	rows.Close()
	for _, l := range links {
		if _, err := s.authorize(ctx, subj, action, l.property); err == nil {
			return l.property, l.assignment, nil
		}
	}
	return ids.Nil, ids.Nil, notFound("manager_agreement")
}

// ListManagerFees lists the fees of one manager agreement.
func (s *Service) ListManagerFees(ctx context.Context, subj authz.Subject, agreement ids.ID) (PMView, error) {
	if _, _, err := s.agreementAssignment(ctx, subj, agreement, authz.Read(authz.CapManagerAssign)); err != nil {
		return nil, err
	}
	m, err := s.managers()
	if err != nil {
		return nil, err
	}
	raw, err := m.Fees(ownerActor(ctx, accountOf(subj)), http.MethodGet, "", url.Values{"agreement_id": {agreement.String()}}, nil, "")
	if err != nil {
		return nil, pmError(err)
	}
	return view(raw), nil
}

// GetManagerFee returns the owner's invoice for one fee.
func (s *Service) GetManagerFee(ctx context.Context, subj authz.Subject, obligation ids.ID) (PMView, error) {
	inv, raw, err := s.invoiceOf(ctx, accountOf(subj), obligation)
	if err != nil {
		return nil, err
	}
	if _, _, err := s.agreementAssignment(ctx, subj, inv.Obligation.AgreementID, authz.Read(authz.CapManagerAssign)); err != nil {
		return nil, err
	}
	out := view(raw)
	var pays []ManagerFeePaymentView
	rows, err := s.Pool.Query(ctx, `SELECT `+feePayCols+` FROM manager_fee_payments WHERE obligation_id=$1 AND owner_id=$2 ORDER BY created_at DESC`, obligation, accountOf(subj))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		v, err := scanFeePayment(rows)
		if err != nil {
			return nil, err
		}
		pays = append(pays, v)
	}
	out["payments"] = pays
	return out, rows.Err()
}

// ManagerFeeDecisionInput approves or rejects an additional service fee.
type ManagerFeeDecisionInput struct {
	Decision   string  `json:"decision" v:"required,enum=APPROVE|REJECT"`
	ReasonCode *string `json:"reason_code,omitempty" v:"pattern=[A-Z][A-Z0-9_]{1,63}"`
}

// DecideManagerServiceFee relays the owner's decision on an additional service fee.
func (s *Service) DecideManagerServiceFee(ctx context.Context, subj authz.Subject, obligation ids.ID, in ManagerFeeDecisionInput, key string) (PMView, error) {
	if err := schema.Validate(in); err != nil {
		return nil, err
	}
	return s.relayFee(ctx, subj, obligation, "/service-decision", in, key)
}

// ManagerFeeDisputeInput disputes one fee.
type ManagerFeeDisputeInput struct {
	Reason string `json:"reason" v:"required,min=3,max=500"`
}

// DisputeManagerFee holds one fee at property-manager-service.
func (s *Service) DisputeManagerFee(ctx context.Context, subj authz.Subject, obligation ids.ID, in ManagerFeeDisputeInput, key string) (PMView, error) {
	if err := schema.Validate(in); err != nil {
		return nil, err
	}
	return s.relayFee(ctx, subj, obligation, "/dispute", in, key)
}

func (s *Service) relayFee(ctx context.Context, subj authz.Subject, obligation ids.ID, sub string, body any, key string) (PMView, error) {
	inv, _, err := s.invoiceOf(ctx, accountOf(subj), obligation)
	if err != nil {
		return nil, err
	}
	if _, _, err := s.agreementAssignment(ctx, subj, inv.Obligation.AgreementID, authz.Do(authz.CapManagerAssign)); err != nil {
		return nil, err
	}
	m, _ := s.managers()
	raw, err := m.Fees(ownerActor(ctx, accountOf(subj)), http.MethodPost, "/"+obligation.String()+sub, nil, body, key)
	if err != nil {
		return nil, pmError(err)
	}
	if err := s.record(ctx, "manager_fee"+map[string]string{"/dispute": ".dispute", "/service-decision": ".service_decision"}[sub], AggManagerFee, obligation, nil, nil); err != nil {
		s.Logger.WarnContext(ctx, "fee audit not recorded", "error", err)
	}
	return view(raw), nil
}

// ManagerFeeCheckoutInput starts the owner's payment of a fee.
type ManagerFeeCheckoutInput struct {
	PayerEmail string `json:"payer_email" v:"required,format=email,max=254"`
}

// ManagerFeePaymentView is the owner's payment of a fee.
type ManagerFeePaymentView struct {
	ID           ids.ID    `json:"id"`
	ObligationID ids.ID    `json:"obligation_id"`
	AgreementID  ids.ID    `json:"agreement_id"`
	AssignmentID ids.ID    `json:"assignment_id"`
	QuoteID      ids.ID    `json:"quote_id"`
	IntentID     ids.ID    `json:"intent_id"`
	CheckoutURL  *string   `json:"checkout_url"`
	AmountMinor  int64     `json:"amount_minor"`
	NetMinor     *int64    `json:"net_minor"`
	Currency     string    `json:"currency"`
	State        string    `json:"state"`
	AllocationID *ids.ID   `json:"allocation_id"`
	ReasonCode   *string   `json:"reason_code"`
	CreatedAt    time.Time `json:"created_at"`
}

const feePayCols = `id,obligation_id,agreement_id,assignment_id,quote_id,intent_id,checkout_url,amount_minor,net_minor,currency,state,allocation_id,reason_code,created_at`

func scanFeePayment(row pgx.Row) (ManagerFeePaymentView, error) {
	var v ManagerFeePaymentView
	err := row.Scan(&v.ID, &v.ObligationID, &v.AgreementID, &v.AssignmentID, &v.QuoteID, &v.IntentID, &v.CheckoutURL, &v.AmountMinor, &v.NetMinor, &v.Currency, &v.State, &v.AllocationID, &v.ReasonCode, &v.CreatedAt)
	return v, err
}

var feeComponentKind = map[string]string{"MANAGEMENT_FEE": "MANAGER_FEE", "PRORATION_CHARGE": "MANAGER_FEE", "PERCENTAGE_FEE": "MANAGER_FEE", "ADDITIONAL_SERVICE": "SERVICE"}

// CheckoutManagerFee starts (or returns the open) payment of a fee: a quote
// locked for the owner's wallet under the MANAGER_FEE policy and a
// payment-service collection with a provider checkout.
func (s *Service) CheckoutManagerFee(ctx context.Context, subj authz.Subject, obligation ids.ID, in ManagerFeeCheckoutInput) (ManagerFeePaymentView, error) {
	if err := schema.Validate(in); err != nil {
		return ManagerFeePaymentView{}, err
	}
	pay, err := s.feePayments()
	if err != nil {
		return ManagerFeePaymentView{}, err
	}
	owner := accountOf(subj)
	open, err := scanFeePayment(s.Pool.QueryRow(ctx, `SELECT `+feePayCols+` FROM manager_fee_payments WHERE obligation_id=$1 AND owner_id=$2 AND state IN ('CHECKOUT_PENDING','COLLECTED','ALLOCATED')`, obligation, owner))
	if err == nil {
		return open, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return ManagerFeePaymentView{}, err
	}
	inv, _, err := s.invoiceOf(ctx, owner, obligation)
	if err != nil {
		return ManagerFeePaymentView{}, err
	}
	_, assignment, err := s.agreementAssignment(ctx, subj, inv.Obligation.AgreementID, authz.Do(authz.CapManagerAssign))
	if err != nil {
		return ManagerFeePaymentView{}, err
	}
	kind := feeComponentKind[inv.Obligation.ChargeType]
	if !inv.Payable || inv.Beneficiary == nil || kind == "" || inv.Obligation.AmountMinor <= 0 {
		return ManagerFeePaymentView{}, conflict("MANAGER_FEE_NOT_PAYABLE", "This fee cannot be paid now ("+inv.Reason+").")
	}
	snap, err := pay.Snapshot(ctx, owner)
	if err != nil {
		return ManagerFeePaymentView{}, downstream("payment-service", err)
	}
	if snap.Wallet.Currency != inv.Obligation.Currency {
		return ManagerFeePaymentView{}, precondition("CURRENCY_NOT_SUPPORTED", "The fee currency differs from the owner's wallet currency.")
	}
	now := s.now()
	policy, err := pay.ResolveFeePolicy(ctx, owner, "NG", inv.Obligation.Currency, now)
	if err != nil {
		return ManagerFeePaymentView{}, downstream("payment-service", err)
	}
	schedule := "ONE_TIME"
	if !slices.Contains(policy.Schedules, schedule) && len(policy.Schedules) > 0 {
		schedule = policy.Schedules[0]
	}
	recurrence := "RECURRING"
	if inv.Obligation.ChargeType == "ADDITIONAL_SERVICE" {
		recurrence = "ONE_TIME"
	}
	var attempts int
	if err = s.Pool.QueryRow(ctx, `SELECT count(*) FROM manager_fee_payments WHERE obligation_id=$1`, obligation).Scan(&attempts); err != nil {
		return ManagerFeePaymentView{}, err
	}
	id := ids.New()
	businessRef := "manager_fee_obligation:" + obligation.String() + ":" + itoa(attempts+1)
	q := payment.FeeQuote{ID: ids.New(), Domain: "individual-owner", BusinessRef: businessRef, WalletID: snap.Wallet.WalletID, PayerType: "OWNER", PayerConsentRef: "owner-fee-checkout:" + id.String(),
		LegalPartyRef: snap.CanonicalPartyRef, QuoteVersion: inv.Obligation.AgreementVersionID.String() + ":" + obligation.String(), AgreementRef: inv.Obligation.AgreementID.String(),
		AgreementVersion: inv.Obligation.AgreementVersionID.String(), PolicyID: policy.ID, Currency: inv.Obligation.Currency, Jurisdiction: policy.Jurisdiction, Schedule: schedule,
		AmountMinor: inv.Obligation.AmountMinor, Components: []payment.CoreComponent{{Ref: inv.ComponentRef, Kind: kind, AmountMinor: inv.Obligation.AmountMinor, PayerRef: snap.CanonicalPartyRef, Recurrence: recurrence}}}
	quote, err := pay.LockFeeQuote(ctx, owner, q, "owner-manager-fee:"+businessRef)
	if err != nil {
		return ManagerFeePaymentView{}, downstream("payment-service", err)
	}
	intent, err := pay.CreateAcceptedCollection(ctx, owner, quote, in.PayerEmail)
	if err != nil {
		return ManagerFeePaymentView{}, downstream("payment-service", err)
	}
	m, _ := s.managers()
	if _, err = m.Fees(ownerActor(ctx, owner), http.MethodPost, "/"+obligation.String()+"/collection", nil, map[string]any{"intent_id": intent.ID, "quote_id": quote.ID}, "owner-fee-collection:"+id.String()); err != nil {
		return ManagerFeePaymentView{}, pmError(err)
	}
	var out ManagerFeePaymentView
	err = s.InTx(ctx, func(ctx context.Context) error {
		v, err := scanFeePayment(mustTx(ctx).QueryRow(ctx, `INSERT INTO manager_fee_payments(id,obligation_id,owner_id,agreement_id,agreement_version_id,assignment_id,component_ref,component_kind,quote_id,intent_id,checkout_url,
				amount_minor,currency,policy_id,policy_version,commission_bps,beneficiary_role,beneficiary_account_id,beneficiary_wallet_id,period_start,period_end,business_ref,state,created_at,updated_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,'CHECKOUT_PENDING',$23,$23) RETURNING `+feePayCols,
			id, obligation, owner, inv.Obligation.AgreementID, inv.Obligation.AgreementVersionID, assignment, inv.ComponentRef, kind, quote.ID, intent.ID, intent.CheckoutURL,
			inv.Obligation.AmountMinor, inv.Obligation.Currency, policy.ID, policy.Version, policy.CommissionBPS, inv.Beneficiary.Role, inv.Beneficiary.AccountID, inv.Beneficiary.WalletID,
			inv.Obligation.PeriodStart, inv.Obligation.PeriodEnd, businessRef, now))
		if err != nil {
			return err
		}
		out = v
		return s.record(ctx, "manager_fee.checkout", AggManagerFee, id, map[string]any{"obligation_id": obligation, "intent_id": intent.ID, "amount_minor": inv.Obligation.AmountMinor}, nil)
	})
	return out, err
}

// RunManagerFeeCollections advances open fee payments from payment-service
// (worker): a verified collection is allocated to the manager's authority and
// released on evidence; failures make the fee payable again at PM.
func (s *Service) RunManagerFeeCollections(ctx context.Context) error {
	pay, err := s.feePayments()
	if err != nil || s.Managers == nil {
		return nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT id FROM manager_fee_payments WHERE state IN ('CHECKOUT_PENDING','COLLECTED','ALLOCATED') AND next_attempt_at<=now() ORDER BY next_attempt_at LIMIT 50`)
	if err != nil {
		return err
	}
	var list []ids.ID
	for rows.Next() {
		var id ids.ID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		list = append(list, id)
	}
	rows.Close()
	for _, id := range list {
		if err := s.advanceFeePayment(ctx, pay, id); err != nil {
			s.Logger.WarnContext(ctx, "manager fee payment deferred", "payment_id", id, "error", err)
			_, _ = s.Pool.Exec(ctx, `UPDATE manager_fee_payments SET attempts=attempts+1,next_attempt_at=now()+make_interval(secs=>least(3600,30*power(2,least(attempts,7)))),updated_at=now() WHERE id=$1`, id)
		}
	}
	return nil
}

type feePaymentRow struct {
	id, obligation, owner, agreement, version, assignment, quote, intent, policy, account, wallet ids.ID
	componentRef, kind, currency, policyVersion, role, state, periodStart, periodEnd, businessRef string
	amount                                                                                        int64
	commissionBPS                                                                                 int
	authority, allocation, line                                                                   *ids.ID
	net                                                                                           *int64
}

func (s *Service) loadFeePayment(ctx context.Context, id ids.ID) (feePaymentRow, error) {
	var r feePaymentRow
	err := s.Pool.QueryRow(ctx, `SELECT id,obligation_id,owner_id,agreement_id,agreement_version_id,assignment_id,quote_id,intent_id,policy_id,beneficiary_account_id,beneficiary_wallet_id,
		component_ref,component_kind,currency,policy_version,beneficiary_role,state,period_start::text,period_end::text,business_ref,amount_minor,commission_bps,authority_id,allocation_id,line_id,net_minor
		FROM manager_fee_payments WHERE id=$1`, id).Scan(&r.id, &r.obligation, &r.owner, &r.agreement, &r.version, &r.assignment, &r.quote, &r.intent, &r.policy, &r.account, &r.wallet,
		&r.componentRef, &r.kind, &r.currency, &r.policyVersion, &r.role, &r.state, &r.periodStart, &r.periodEnd, &r.businessRef, &r.amount, &r.commissionBPS, &r.authority, &r.allocation, &r.line, &r.net)
	return r, err
}

func (s *Service) setFeePayment(ctx context.Context, id ids.ID, state string, set map[string]any) error {
	sql, args := `UPDATE manager_fee_payments SET state=$2,attempts=0,next_attempt_at=now(),updated_at=now()`, []any{id, state}
	for _, k := range []string{"authority_id", "allocation_id", "line_id", "net_minor", "reason_code"} {
		if v, ok := set[k]; ok {
			args = append(args, v)
			sql += "," + k + "=$" + itoa(len(args))
		}
	}
	_, err := s.Pool.Exec(ctx, sql+` WHERE id=$1`, args...)
	return err
}

func (s *Service) advanceFeePayment(ctx context.Context, pay ManagerFeePayments, id ids.ID) error {
	r, err := s.loadFeePayment(ctx, id)
	if err != nil {
		return err
	}
	octx := ownerActor(ctx, r.owner)
	m, _ := s.managers()
	switch r.state {
	case "CHECKOUT_PENDING":
		in, err := pay.Collection(octx, r.intent)
		if err != nil {
			return err
		}
		switch in.State {
		case "VERIFIED_SUCCESS":
			return s.setFeePayment(ctx, id, "COLLECTED", nil)
		case "FAILED", "CANCELLED", "EXPIRED", "ABANDONED", "REVERSED":
			if _, err := m.Fees(octx, http.MethodPost, "/"+r.obligation.String()+"/collection-failed", nil, map[string]any{"reason_code": "PAYMENT_" + in.State}, "owner-fee-failed:"+id.String()); err != nil {
				return err
			}
			return s.setFeePayment(ctx, id, "FAILED", map[string]any{"reason_code": "PAYMENT_" + in.State})
		}
		_, err = s.Pool.Exec(ctx, `UPDATE manager_fee_payments SET next_attempt_at=now()+interval '1 minute' WHERE id=$1`, id)
		return err
	case "COLLECTED":
		authority := ids.New()
		if r.authority != nil {
			authority = *r.authority
		}
		wallet := r.wallet
		if err := pay.PutFeeAuthority(octx, r.owner, payment.FeeAuthority{ID: authority, Domain: "individual-owner", BusinessRef: r.businessRef, WalletID: &wallet, LegalPartyRef: "property-manager:" + r.account.String(),
			Role: r.role, Currency: r.currency, LegalEntity: pay.LegalEntityName(), Components: []string{r.kind}, EvidenceRef: "pm-agreement:" + r.agreement.String() + ":" + r.version.String(),
			MandateRef: r.assignment.String(), MaxMinor: r.amount, ExpiresAt: s.now().AddDate(1, 0, 0)}, "owner-fee-authority:"+id.String()); err != nil {
			return err
		}
		x := new(big.Int).Mul(big.NewInt(r.amount), big.NewInt(int64(r.commissionBPS)))
		net := r.amount - x.Quo(x, big.NewInt(10000)).Int64()
		a, err := pay.Allocate(octx, r.intent, []payment.CoreLineInput{{AuthorityID: authority, ComponentRef: r.componentRef, Kind: "BENEFICIARY", AmountMinor: net, Currency: r.currency}}, "owner-fee-allocation:"+id.String())
		if err != nil {
			_ = s.setFeePayment(ctx, id, "COLLECTED", map[string]any{"authority_id": authority})
			return err
		}
		var line *ids.ID
		for _, l := range a.Lines {
			if l.Kind == "BENEFICIARY" && l.ComponentRef == r.componentRef {
				lid := l.ID
				line = &lid
			}
		}
		if line == nil {
			return errors.New("allocation has no manager line")
		}
		if err := s.setFeePayment(ctx, id, "ALLOCATED", map[string]any{"authority_id": authority, "allocation_id": a.ID, "line_id": *line, "net_minor": net}); err != nil {
			return err
		}
		_, err = m.Fees(octx, http.MethodPost, "/"+r.obligation.String()+"/readback", nil, map[string]any{"allocation_id": a.ID}, "")
		return err
	case "ALLOCATED":
		if r.line == nil || r.allocation == nil || r.net == nil {
			return errors.New("allocated payment without a line")
		}
		active, err := s.feeMandateCurrent(ctx, r)
		if err != nil {
			return err
		}
		if !active {
			// The mandate ended before release: the line stays protected at
			// payment-service for an admin decision; nothing is released.
			return s.setFeePayment(ctx, id, "REVIEW_REQUIRED", map[string]any{"reason_code": "MANDATE_NOT_CURRENT"})
		}
		refs := map[string]string{"MANDATE": "manager-assignment:" + r.assignment.String(), "FEE_AGREEMENT": "pm-agreement:" + r.agreement.String() + ":" + r.version.String(),
			"SERVICE_PERIOD": "service-period:" + r.periodStart + ".." + r.periodEnd}
		var evidence []ids.ID
		for _, c := range []string{"MANDATE", "FEE_AGREEMENT", "SERVICE_PERIOD"} {
			eid := ids.New()
			if err := pay.SubmitEvidence(octx, payment.CoreEvidence{ID: eid, LineID: *r.line, Condition: c, Reference: refs[c], Version: "1", PolicyVersion: r.policyVersion, ExpiresAt: s.now().AddDate(0, 0, 30)}); err != nil {
				return err
			}
			evidence = append(evidence, eid)
		}
		if _, err := pay.Release(octx, payment.CoreRelease{LineID: *r.line, AmountMinor: *r.net, PolicyVersion: r.policyVersion, EvidenceIDs: evidence}, "owner-fee-release:"+id.String()); err != nil {
			return err
		}
		if err := s.setFeePayment(ctx, id, "RELEASED", nil); err != nil {
			return err
		}
		_, err = m.Fees(octx, http.MethodPost, "/"+r.obligation.String()+"/readback", nil, map[string]any{"allocation_id": *r.allocation}, "")
		return err
	}
	return nil
}

// feeMandateCurrent: the assignment the fee is paid under is still the
// manager's live mandate (no release to a revoked or other manager).
func (s *Service) feeMandateCurrent(ctx context.Context, r feePaymentRow) (bool, error) {
	var ok bool
	err := s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM manager_assignments WHERE id=$1 AND status IN ('ACTIVE','EXPIRING','EXPIRED'))`, r.assignment).Scan(&ok)
	return ok, err
}

// VerifiedRevenue is the payment-verified revenue of a manager agreement's
// properties in a period, for a percentage fee basis: collected rent
// (VERIFIED_COLLECTED_RENT) or settled short-let bookings
// (SETTLED_BOOKING_REVENUE), net of refunds. Pending, failed, off-platform
// and reversed amounts never count. Caller: property-manager-service.
func (s *Service) VerifiedRevenue(ctx context.Context, subj authz.Subject, agreement ids.ID, basis string, from, to time.Time) (map[string]any, error) {
	if _, err := s.Authz.Require(ctx, subj, authz.ActInternalManagerRevenue, authz.Resource{}); err != nil {
		return nil, err
	}
	if !to.After(from) {
		return nil, apperrors.InvalidRequest("to must be after from.")
	}
	var props []ids.ID
	rows, err := s.Pool.Query(ctx, `SELECT property_id FROM manager_agreement_links WHERE pm_agreement_id=$1`, agreement)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id ids.ID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		props = append(props, id)
	}
	rows.Close()
	if len(props) == 0 {
		return nil, notFound("manager_agreement")
	}
	var sum int64
	var currency *string
	switch basis {
	case "VERIFIED_COLLECTED_RENT":
		err = s.Pool.QueryRow(ctx, `SELECT coalesce(sum(paid_minor-refunded_minor),0),min(currency) FROM rent_obligations WHERE property_id=ANY($1) AND kind='RENT'
			AND payment_intent_ref IS NOT NULL AND status IN ('PAID','PARTIAL','REFUND_PENDING','REFUNDED') AND period_start>=$2 AND period_start<$3`, props, from, to).Scan(&sum, &currency)
	case "SETTLED_BOOKING_REVENUE":
		err = s.Pool.QueryRow(ctx, `SELECT coalesce(sum(b.paid_minor),0),min(b.currency) FROM shortlet_bookings b JOIN listings l ON l.id=b.listing_id WHERE l.property_id=ANY($1)
			AND b.payment_intent_ref IS NOT NULL AND b.status IN ('CHECKED_OUT','COMPLETED') AND b.check_in>=$2 AND b.check_in<$3`, props, from, to).Scan(&sum, &currency)
	default:
		return nil, apperrors.InvalidRequest("Unknown basis.")
	}
	if err != nil {
		return nil, err
	}
	if sum < 0 {
		sum = 0
	}
	out := map[string]any{"agreement_id": agreement, "basis": basis, "from": from.Format(time.DateOnly), "to": to.Format(time.DateOnly), "verified_minor": sum}
	if currency != nil {
		out["currency"] = *currency
	}
	return out, nil
}

// ManagerHospitalityKPIs gives a manager the short-let figures of the
// property it is (or was) assigned, for a window inside the assignment
// (PM spec §13, S13-03): the owner portfolio report's definitions (nights,
// occupancy over published short-let nights, payment-projected revenue net of
// refundable liabilities, ADR per currency), booking outcomes, turnover and
// maintenance spend. Nothing is estimated; currencies are never mixed.
func (s *Service) ManagerHospitalityKPIs(ctx context.Context, subj authz.Subject, assignment ids.ID, from, to time.Time) (map[string]any, error) {
	if _, err := s.Authz.Require(ctx, subj, authz.ActInternalManagerKPIs, authz.Resource{}); err != nil {
		return nil, err
	}
	if !to.After(from) || to.Sub(from) > 400*24*time.Hour {
		return nil, apperrors.InvalidRequest("to must be after from, within 400 days.")
	}
	var property, owner ids.ID
	var role, status string
	var starts, ends time.Time
	err := s.Pool.QueryRow(ctx, `SELECT property_id,created_by_account,role_type,status,starts_at,ends_at FROM manager_assignments WHERE id=$1 AND manager_domain='property-manager' AND manager_ref_id=$2`,
		assignment, subj.ActorID).Scan(&property, &owner, &role, &status, &starts, &ends)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, notFound("manager_assignment")
	}
	if err != nil {
		return nil, err
	}
	switch {
	case status == "PROPOSED" || status == "ACCEPTED":
		return nil, apperrors.PermissionDenied("The assignment has not started.")
	case role != "FULL_MANAGEMENT" && role != "SHORTLET_OPERATIONS":
		return nil, apperrors.PermissionDenied("The assignment does not cover short-let operations.")
	case from.Before(starts.Truncate(24*time.Hour)) || to.After(ends.Add(24*time.Hour)):
		return nil, apperrors.PermissionDenied("The window must lie within the assignment.")
	}
	f, err := s.portfolioFigures(ctx, owner, &property, from, to.AddDate(0, 0, -1))
	if err != nil {
		return nil, err
	}
	var bookings, cancelled, noShow, turnovers, turnoversDone int64
	var turnaround *float64
	if err = s.Pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE status='CANCELLED'),count(*) FILTER (WHERE status='NO_SHOW') FROM shortlet_bookings
		WHERE property_id=$1 AND check_in>=$2 AND check_in<$3 AND status NOT IN ('INQUIRY','HOLD')`, property, from, to).Scan(&bookings, &cancelled, &noShow); err != nil {
		return nil, err
	}
	if err = s.Pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE status='COMPLETED'),avg(extract(epoch FROM completed_at-scheduled_for)) FILTER (WHERE status='COMPLETED' AND completed_at>=scheduled_for)::float8
		FROM turnover_jobs WHERE property_id=$1 AND scheduled_for>=$2 AND scheduled_for<$3`, property, from, to).Scan(&turnovers, &turnoversDone, &turnaround); err != nil {
		return nil, err
	}
	out := map[string]any{"assignment_id": assignment, "property_id": property, "from": from.Format(time.DateOnly), "to": to.Format(time.DateOnly),
		"definitions": "owner-portfolio-report-v1", "read_at": s.now().UTC(),
		"nights_booked": f.Shortlet.NightsBooked, "available_nights": f.Shortlet.AvailableNights, "occupancy_bps": f.Shortlet.OccupancyBps,
		"revenue": f.Shortlet.Revenue, "adr": f.Shortlet.ADR, "maintenance_spend": f.MaintenanceSpend,
		"bookings": bookings, "cancellations": cancelled, "no_shows": noShow, "turnovers": turnovers, "turnovers_completed": turnoversDone, "turnaround_seconds": turnaround,
		"revenue_basis": f.Sources}
	if f.Shortlet.AvailableNights == 0 {
		out["occupancy_bps"] = nil
	}
	return out, nil
}
