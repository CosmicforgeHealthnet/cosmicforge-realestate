package businesshttp

import (
	"context"
	"crypto/sha256"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	businessEvents "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/payment"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// A customer pays a company what the company's finance staff approved: rent,
// a deposit or one payment of a purchase. The approved receivable says the
// amount. Payment says whether money arrived. When it is settled, the same
// readback rule that staff use closes the receivable and the bill.

// CustomerBill is what a customer owes on one record.
type CustomerBill struct {
	BusinessRef  string             `json:"business_ref"`
	AmountMinor  int64              `json:"amount_minor"`
	DepositMinor int64              `json:"deposit_minor"`
	Currency     string             `json:"currency"`
	Country      string             `json:"country"`
	RecordState  string             `json:"record_state"`
	Payable      bool               `json:"payable"`
	Reason       string             `json:"reason"`
	IntentID     *ids.ID            `json:"intent_id"`
	State        string             `json:"state"`
	Settlement   string             `json:"settlement_state"`
	CheckoutURL  string             `json:"checkout_url"`
	Lines        []CustomerBillLine `json:"lines"`
	// What went back to the customer, and what is on its way.
	RefundedMinor      int64 `json:"refunded_minor"`
	RefundPendingMinor int64 `json:"refund_pending_minor"`
}

// CustomerBillLine is one part of a bill.
type CustomerBillLine struct {
	Kind        string `json:"kind"`
	Label       string `json:"label"`
	AmountMinor int64  `json:"amount_minor"`
	Refundable  bool   `json:"refundable"`
}

// CustomerCheckout comes from marketplace-service, which made the wallet and,
// for a deposit, the authority that keeps it the customer's.
type CustomerCheckout struct {
	Wallet           ids.ID  `json:"wallet_id"`
	Party            string  `json:"party_ref"`
	Email            string  `json:"email"`
	DepositAuthority *ids.ID `json:"deposit_authority_id"`
	AmountMinor      int64   `json:"amount_minor"`
}

const (
	companyLegalEntity = "cosmicforge-ng"
	customerParty      = "marketplace-service:account:"
)

var customerBillKinds = []string{"rent_obligation", "deposit_obligation", "closing_milestone"}

// companyBill is one record that a customer pays, with its receivable.
type companyBill struct {
	Org, Record, Property, Subject          ids.ID
	Domain, Kind, State, Title              string
	Table, SubjectKind, SubjectVersion      string
	Country                                 string
	Obligation                              *FinancialObligation
	First                                   bool
	Attempt                                 int
	Intent, Quote                           *ids.ID
	Ended, Held                             bool
	choice                                  payment.PolicyChoice
	payer, component, recurrence, role, why string
}

func (b companyBill) ref(attempt int) string {
	return "financial_obligation:" + b.Obligation.ID.String() + ":" + strconv.Itoa(attempt)
}

// next is the number of the payment that would be started now.
func (b companyBill) next() int {
	if b.Attempt == 0 || b.Ended {
		return b.Attempt + 1
	}
	return b.Attempt
}

// customerBillOf finds a record of which the customer is the counterparty.
func (h *Handler) customerBillOf(ctx context.Context, q database.Querier, customer ids.ID, kind string, id ids.ID) (companyBill, error) {
	b := companyBill{Domain: kind, Record: id}
	missing := apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
	if !slices.Contains(customerBillKinds, kind) {
		return b, missing
	}
	err := q.QueryRow(ctx, `SELECT x.organisation_id,x.property_id,x.subject_id,x.kind,x.state,x.title,coalesce(nullif(n.attributes->>'jurisdiction',''),(SELECT o.attributes->>'country_code' FROM market_offers o WHERE o.organisation_id=x.organisation_id AND o.scope_id IN (x.property_id,x.scope_id) AND o.state NOT IN ('DRAFT','IN_REVIEW') ORDER BY o.id DESC LIMIT 1),'') FROM market_customer_records($1) x JOIN inventory_nodes n ON n.id=x.property_id WHERE x.domain=$2 AND x.id=$3`, customerParty+customer.String(), kind, id).
		Scan(&b.Org, &b.Property, &b.Subject, &b.Kind, &b.State, &b.Title, &b.Country)
	if errors.Is(err, pgx.ErrNoRows) {
		return b, missing
	}
	if err != nil {
		return b, err
	}
	err = q.QueryRow(ctx, `SELECT 'tenancies',kind,version::text FROM tenancies WHERE organisation_id=$1 AND id=$2 UNION ALL SELECT 'commercial_deals',kind,version::text FROM commercial_deals WHERE organisation_id=$1 AND id=$2
 UNION ALL SELECT 'sale_transactions',kind,version::text FROM sale_transactions WHERE organisation_id=$1 AND id=$2 UNION ALL SELECT 'land_transactions',kind,version::text FROM land_transactions WHERE organisation_id=$1 AND id=$2`, b.Org, b.Subject).Scan(&b.Table, &b.SubjectKind, &b.SubjectVersion)
	if err != nil {
		return b, opsNotFound(err)
	}
	if kind == "rent_obligation" {
		if err = q.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM rent_obligations o JOIN rent_obligations x ON x.id=$2 WHERE o.organisation_id=$1 AND o.subject_id=x.subject_id AND o.kind='RENT' AND o.state<>'CANCELLED' AND o.starts_at<x.starts_at)`, b.Org, id).Scan(&b.First); err != nil {
			return b, err
		}
	}
	b.terms()
	if b.Domain != "rent_obligation" || b.First {
		if b.Held, err = passport.OnHold(ctx, q, businessPassport(b.Property)); err != nil {
			return b, err
		}
	}
	var obligation ids.ID
	err = q.QueryRow(ctx, `SELECT id FROM financial_obligations WHERE organisation_id=$1 AND source_type='CONTRACT' AND source_reference=$2 AND direction='RECEIVABLE' AND state<>'CANCELLED'`, b.Org, kind+":"+id.String()).Scan(&obligation)
	if errors.Is(err, pgx.ErrNoRows) {
		return b, nil
	}
	if err != nil {
		return b, err
	}
	o, err := opsGet[FinancialObligation](ctx, q, "financial_obligations", b.Org, obligation)
	if err != nil {
		return b, err
	}
	b.Obligation, b.choice.Currency = &o, o.Currency
	err = q.QueryRow(ctx, `SELECT attempt,intent_id,quote_id,state='ENDED' FROM customer_collections WHERE obligation_id=$1 ORDER BY attempt DESC LIMIT 1`, o.ID).Scan(&b.Attempt, &b.Intent, &b.Quote, &b.Ended)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return b, err
}

// terms names the payment policy and the part that a record pays.
func (b *companyBill) terms() {
	b.role, b.recurrence = "CORPORATE_OWNER", "ONE_TIME"
	b.choice = payment.PolicyChoice{Jurisdiction: b.Country}
	set := func(key, contract, product, payer, component string) {
		b.choice.Key, b.choice.Contract, b.choice.Product, b.payer, b.component = key, contract, product, payer, component
	}
	deposit := b.Domain == "deposit_obligation"
	if deposit {
		b.recurrence = "REFUNDABLE_DEPOSIT"
	}
	switch {
	case b.Table == "tenancies" && deposit:
		set("RESIDENTIAL_DEPOSIT", "RESIDENTIAL_LEASE", "SECURITY_DEPOSIT", "TENANT", "DEPOSIT")
	case b.Table == "tenancies":
		key := "RESIDENTIAL_SUBSEQUENT"
		if b.First && b.Kind == "RENT" {
			key = "RESIDENTIAL_INITIAL"
		}
		set(key, "RESIDENTIAL_LEASE", "RENT", "TENANT", map[string]string{"RENT": "RENT", "UTILITY_RECHARGE": "UTILITY"}[b.Kind])
	case b.Table == "commercial_deals" && b.SubjectKind != "SALE" && deposit:
		set("COMMERCIAL_LEASE", "COMMERCIAL_LEASE", "RENT", "LESSEE", "DEPOSIT")
	case b.Table == "commercial_deals" && b.SubjectKind != "SALE":
		set("COMMERCIAL_LEASE", "COMMERCIAL_LEASE", "RENT", "LESSEE", map[string]string{"RENT": "RENT", "FIT_OUT_CONTRIBUTION": "FIT_OUT"}[b.Kind])
	case b.Domain != "closing_milestone":
		b.why = "NOT_PAID_BY_CUSTOMER"
		return
	case b.Table == "land_transactions" && (b.SubjectKind == "LEASE" || b.SubjectKind == "RENT"):
		set("LAND_LEASE", "LAND_LEASE", "RENT", "LESSEE", "OCCUPATION")
	case b.Table == "land_transactions":
		set("LAND_PURCHASE", "SALE_AGREEMENT", "LAND", "BUYER", "SALE")
	case b.SubjectKind == "OFF_PLAN_SALE":
		b.role = "DEVELOPER"
		set("OFF_PLAN", "SALE_AGREEMENT", "OFF_PLAN", "BUYER", "CONSTRUCTION")
	default:
		set("PROPERTY_PURCHASE", "SALE_AGREEMENT", "PROPERTY", "BUYER", "SALE")
	}
	if b.component == "" {
		b.component = "SERVICE"
	}
	if b.Domain == "rent_obligation" && b.component != "FIT_OUT" {
		b.recurrence = "RECURRING"
	}
}

// open says why a bill cannot be paid now, or nothing.
func (b companyBill) open() string {
	switch o := b.Obligation; {
	case b.why != "":
		return b.why
	case slices.Contains([]string{"SETTLED", "HELD", "EVIDENCED", "CONFIRMED", "WAIVED", "CANCELLED"}, b.State):
		return "NOTHING_TO_PAY"
	case o == nil || o.State == "DRAFT":
		return "NOT_BILLED_YET"
	case b.Country == "":
		return "COUNTRY_NOT_RECORDED"
	case o.State == "SETTLED" || o.SettledMinor > 0 || o.AmountMinor <= 0:
		return "NOTHING_TO_PAY"
	case b.Held:
		return "PROPERTY_ON_HOLD"
	case o.State == "APPROVED", o.State == "PAYMENT_REQUESTED" && b.Attempt > 0:
		return ""
	}
	return "PAYMENT_UNDER_REVIEW"
}

func (h *Handler) customerPayments() (payment.CustomerBills, error) {
	p, ok := h.Payment.(payment.CustomerBills)
	if h.Payment == nil || !ok {
		return nil, apperrors.Unavailable("Payment by a customer needs payment-service, which is not configured.")
	}
	return p, nil
}

// companyCall names the company, and nobody of its staff, to other services.
func companyCall(ctx context.Context, org ids.ID) context.Context {
	return requestcontext.WithOrganization(requestcontext.WithActor(ctx, requestcontext.Actor{}), org)
}

// CustomerBill shows what is owed and how its payment stands.
func (h *Handler) CustomerBill(ctx context.Context, customer ids.ID, kind string, id ids.ID) (CustomerBill, error) {
	b, err := h.customerBillOf(ctx, h.Auth.Service.Pool, customer, kind, id)
	if err != nil {
		return CustomerBill{}, err
	}
	out := CustomerBill{BusinessRef: kind + ":" + id.String(), Country: b.Country, RecordState: b.State, State: "NOT_STARTED", Lines: []CustomerBillLine{}, Reason: b.open()}
	if o := b.Obligation; o != nil && o.State != "DRAFT" {
		out.BusinessRef, out.AmountMinor, out.Currency = b.ref(b.next()), o.AmountMinor, o.Currency
		if b.component == "DEPOSIT" {
			out.DepositMinor = o.AmountMinor
		}
		out.Lines = append(out.Lines, CustomerBillLine{Kind: b.component, Label: b.Title, AmountMinor: o.AmountMinor, Refundable: b.component == "DEPOSIT"})
	}
	if b.Intent == nil || b.Ended {
		out.Payable = out.Reason == ""
		return out, nil
	}
	pay, err := h.customerPayments()
	if err != nil {
		return out, err
	}
	in, err := pay.Intent(companyCall(ctx, b.Org), *b.Intent)
	if err != nil {
		return out, httpx.ToAppError(err)
	}
	out.IntentID, out.State, out.Settlement = &in.ID, in.State, in.SettlementState
	if in.CheckoutURL != nil && !slices.Contains(paymentDecided, in.State) {
		out.CheckoutURL = *in.CheckoutURL
	}
	if out.Reason == "PROPERTY_ON_HOLD" {
		out.CheckoutURL = ""
	}
	out.Payable = out.CheckoutURL != "" && out.Reason == ""
	if in.State == "VERIFIED_SUCCESS" || in.State == "REVERSED" {
		r, err := pay.Receipt(companyCall(ctx, b.Org), *b.Quote)
		if err != nil {
			return out, httpx.ToAppError(err)
		}
		out.RefundedMinor, out.RefundPendingMinor = r.RefundedMinor, r.RefundPendingMinor
	}
	return out, nil
}

// paymentDecided are the states in which the provider's page is no use.
var paymentDecided = []string{"VERIFIED_SUCCESS", "VERIFIED_FAILURE", "CANCELLED", "REVERSED"}

// heldFor gives something the same ID however often it is asked for.
func heldFor(base ids.ID, parts ...string) ids.ID {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	id := base
	copy(id[6:], sum[:10])
	id[6], id[8] = id[6]&0x0f|0x70, id[8]&0x3f|0x80
	return id
}

func companyNotReady() error {
	return apperrors.Conflict("COMPANY_NOT_READY", "The company cannot receive money on the platform yet. Nothing was charged. Do not pay outside the platform because of this.")
}

// StartCustomerPayment opens the one payment of a bill, or finds it again.
func (h *Handler) StartCustomerPayment(ctx context.Context, customer ids.ID, kind string, id ids.ID, in CustomerCheckout) (CustomerBill, error) {
	b, err := h.customerBillOf(ctx, h.Auth.Service.Pool, customer, kind, id)
	if err != nil {
		return CustomerBill{}, err
	}
	if b.Intent != nil && !b.Ended && !b.Held {
		return h.CustomerBill(ctx, customer, kind, id)
	}
	if why := b.open(); why != "" {
		return CustomerBill{}, apperrors.Conflict(why, "This cannot be paid now. Nothing was charged.")
	}
	o := *b.Obligation
	if in.AmountMinor != o.AmountMinor {
		return CustomerBill{}, apperrors.Conflict("AMOUNT_CHANGED", "The amount changed. Read the bill again.")
	}
	authority := in.DepositAuthority
	if b.component == "DEPOSIT" && authority == nil {
		return CustomerBill{}, apperrors.Conflict("DEPOSIT_PROTECTION_REQUIRED", "A deposit stays yours until it is returned or a claim is decided. That needs your verified identity.")
	}
	pay, err := h.customerPayments()
	if err != nil {
		return CustomerBill{}, err
	}
	call := companyCall(ctx, b.Org)
	b.choice.At = h.Auth.Service.Now().UTC()
	policy, err := pay.ResolvePolicy(call, b.choice)
	if err == nil && (policy.Key != b.choice.Key || policy.Currency != o.Currency || len(policy.Schedules) == 0) {
		err = apperrors.Unavailable("payment-service returned another policy.")
	}
	if err != nil {
		var re *httpx.RemoteError
		if errors.As(err, &re) && re.Status == 403 {
			return CustomerBill{}, apperrors.Conflict("PAYMENT_NOT_OFFERED", "Payment of this kind is not open on the platform yet. Nothing was charged.")
		}
		return CustomerBill{}, httpx.ToAppError(err)
	}
	attempt := b.next()
	// Nobody pays before it is certain that the company can be paid.
	if b.component != "DEPOSIT" {
		named, err := h.companyReceives(call, pay, b, attempt)
		if err != nil {
			return CustomerBill{}, err
		}
		authority = &named
	}
	schedule := policy.Schedules[0]
	if slices.Contains(policy.Schedules, "ONE_TIME") {
		schedule = "ONE_TIME"
	}
	agreement := b.Table + ":" + b.Subject.String()
	quote := heldFor(o.ID, "quote", strconv.Itoa(attempt), in.Wallet.String(), policy.ID.String(), strconv.FormatInt(o.Version, 10))
	locked, err := pay.Lock(call, payment.Quote{ID: quote, Domain: string(platform.DomainBusinessOperations), BusinessRef: b.ref(attempt), PayerWalletID: in.Wallet, PayerType: b.payer,
		PayerConsentRef: "accepted-agreement:" + agreement + ":" + b.SubjectVersion, LegalPartyRef: in.Party, QuoteVersion: policy.Version, AgreementRef: agreement, AgreementVersion: b.SubjectVersion, PolicyID: policy.ID,
		Currency: o.Currency, Jurisdiction: policy.Jurisdiction, Schedule: schedule, AmountMinor: o.AmountMinor,
		Components: []payment.Component{{Ref: "bill", Kind: b.component, AmountMinor: o.AmountMinor, PayerRef: in.Party, Recurrence: b.recurrence}}}, "customer-bill:"+quote.String())
	if err != nil {
		return CustomerBill{}, httpx.ToAppError(err)
	}
	intent, err := pay.Collect(call, payment.IntentInput{LockedQuoteID: &locked.ID, WalletID: in.Wallet, AmountMinor: o.AmountMinor, Currency: o.Currency, Country: policy.Jurisdiction,
		Category: policy.Key, EvidenceRef: policy.Version, PolicyVersion: policy.Version, Email: in.Email, RequiresCustody: policy.RequiresCustody}, "customer-bill:"+quote.String()+":intent")
	if err != nil {
		return CustomerBill{}, httpx.ToAppError(err)
	}
	if locked.ID != quote || intent.AmountMinor != o.AmountMinor || intent.Currency != o.Currency {
		return CustomerBill{}, apperrors.Unavailable("payment-service returned another payment.")
	}
	err = withServiceTx(ctx, h, func(ctx context.Context, tx pgx.Tx) error {
		cur, err := opsLock[FinancialObligation](ctx, tx, "financial_obligations", b.Org, o.ID)
		if err != nil {
			return err
		}
		if cur.PaymentReference != nil && *cur.PaymentReference == intent.ID {
			return nil
		}
		if cur.Version != o.Version {
			return apperrors.Conflict("BILL_CHANGED", "The bill changed while the payment was opened. Read it again.")
		}
		now := h.Auth.Service.Now().UTC()
		if _, err = tx.Exec(ctx, `INSERT INTO customer_collections(obligation_id,organisation_id,attempt,record_kind,record_id,customer_id,business_ref,quote_id,intent_id,component,role,amount_minor,currency,authority_id,next_attempt_at,created_at,updated_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$15,$15)`, o.ID, b.Org, attempt, kind, id, customer, b.ref(attempt), quote, intent.ID, b.component, b.role, o.AmountMinor, o.Currency, *authority, now); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE financial_obligations SET state='PAYMENT_REQUESTED',payment_reference=$2,settlement_state='REQUESTED',version=version+1,updated_at=now() WHERE id=$1`, o.ID, intent.ID); err != nil {
			return err
		}
		if err = h.customerPaid(ctx, tx, b.Org, cur, "CUSTOMER_PAYMENT_STARTED", "PAYMENT_REQUESTED"); err != nil {
			return err
		}
		return h.moveBilled(ctx, tx, b.Org, kind, id, map[string]string{"rent_obligation": "LINKED", "deposit_obligation": "COLLECTION_PENDING"}[kind], "LINK_FINANCIAL_OBLIGATION", map[string]any{"financial_obligation_id": o.ID.String()})
	})
	if err != nil {
		return CustomerBill{}, err
	}
	return h.CustomerBill(ctx, customer, kind, id)
}

// customerPaid records one step of a receivable that no staff member took.
func (h *Handler) customerPaid(ctx context.Context, tx pgx.Tx, org ids.ID, before FinancialObligation, action, to string) error {
	now, err := opsGet[FinancialObligation](ctx, tx, "financial_obligations", org, before.ID)
	if err != nil {
		return err
	}
	return h.opsCommit(ctx, tx, workerTenant(org), ids.Nil, before.ID, "financial_obligation", action, before.State, to, businessEvents.FinanceObligationUpdated, now.Version,
		map[string]any{"reason": "Payment by the customer", "amount_minor": now.AmountMinor, "settled_minor": now.SettledMinor, "currency": now.Currency})
}

// moveBilled takes the billed record along its ordinary path. A record that
// staff moved in the meantime stays where they put it.
func (h *Handler) moveBilled(ctx context.Context, tx pgx.Tx, org ids.ID, kind string, id ids.ID, to, action string, facts map[string]any) error {
	d := opsDomains[kind]
	if to == "" {
		return nil
	}
	rec, err := opsLock[OpsRecord](ctx, tx, d.Table, org, id)
	if err != nil || !slices.Contains(d.Edges, rec.State+">"+to) {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE `+d.Table+` SET state=$3,last_action=$4,attributes=attributes||$5::jsonb,version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`, org, id, to, action, marshalCommercial(facts)); err != nil {
		return err
	}
	out, err := opsGet[OpsRecord](ctx, tx, d.Table, org, id)
	if err != nil {
		return err
	}
	return h.opsDomainCommit(ctx, tx, workerTenant(org), d, out, action, rec.State, "system:"+action)
}

// companyReceives names the verified company as beneficiary of a bill.
func (h *Handler) companyReceives(ctx context.Context, pay payment.CustomerBills, b companyBill, attempt int) (ids.ID, error) {
	var check ids.ID
	err := h.Auth.Service.Pool.QueryRow(ctx, `SELECT l.case_id FROM verification_links l JOIN organisations o ON o.id=l.organisation_id WHERE l.organisation_id=$1 AND l.purpose='KYB' AND l.provider_status='VERIFIED' AND l.expires_at>$2 AND o.state='ACTIVE'`, b.Org, h.Auth.Service.Now()).Scan(&check)
	if errors.Is(err, pgx.ErrNoRows) {
		return ids.Nil, companyNotReady()
	}
	if err != nil {
		return ids.Nil, err
	}
	o := b.Obligation
	wallet, err := pay.CompanyWallet(ctx, b.Org, b.role, o.Currency, companyLegalEntity)
	if err != nil {
		return ids.Nil, httpx.ToAppError(err)
	}
	id := heldFor(o.ID, "company", strconv.Itoa(attempt), strconv.FormatInt(o.Version, 10), check.String(), wallet.WalletID.String())
	var re *httpx.RemoteError
	have, err := pay.BeneficiaryAuthority(ctx, id)
	if err == nil {
		if !have.Active {
			return ids.Nil, companyNotReady()
		}
		return id, nil
	}
	if !errors.As(err, &re) || re.Status != 404 {
		return ids.Nil, httpx.ToAppError(err)
	}
	attester, ok := h.Verification.(interface {
		Attest(ctx context.Context, verification, identity ids.ID, key string) error
	})
	if !ok || h.Verification == nil {
		return ids.Nil, apperrors.Unavailable("Verification Service unavailable.")
	}
	if err = attester.Attest(ctx, check, wallet.IdentityID, "company-wallet:"+check.String()+":"+wallet.IdentityID.String()); err != nil {
		return ids.Nil, httpx.ToAppError(err)
	}
	a := payment.CompanyAuthority{ID: id, Domain: string(platform.DomainBusinessOperations), BusinessRef: b.ref(attempt), WalletID: wallet.WalletID, LegalPartyRef: string(platform.DomainBusinessOperations) + ":" + b.Org.String(),
		Role: b.role, Currency: o.Currency, LegalEntity: companyLegalEntity, Components: []string{b.component}, EvidenceRef: "financial-obligation-approval:" + o.ApprovalID.String(), MaxMinor: o.AmountMinor,
		ExpiresAt: h.Auth.Service.Now().UTC().AddDate(1, 0, 0).Truncate(time.Second)}
	if b.role == "CORPORATE_OWNER" {
		a.OwnershipBPS = 10000
	}
	if err = pay.PutCompanyAuthority(ctx, a, "customer-bill-company:"+id.String()); errors.As(err, &re) && re.Status == 403 {
		return ids.Nil, companyNotReady()
	}
	if err != nil {
		// Two requests of the customer may have named the company together.
		if have, again := pay.BeneficiaryAuthority(ctx, id); again == nil && have.Active {
			return id, nil
		}
		return ids.Nil, httpx.ToAppError(err)
	}
	return id, nil
}

type collection struct {
	Org        ids.ID `db:"organisation_id"`
	Obligation ids.ID `db:"obligation_id"`
	Attempt    int    `db:"attempt"`
	Kind       string `db:"record_kind"`
	Record     ids.ID `db:"record_id"`
	Intent     ids.ID `db:"intent_id"`
	Component  string `db:"component"`
	Amount     int64  `db:"amount_minor"`
	Currency   string `db:"currency"`
	Authority  ids.ID `db:"authority_id"`
	State      string `db:"state"`
}

// ProcessCustomerCollections follows the payments that customers started.
func (h *Handler) ProcessCustomerCollections(ctx context.Context, limit int) error {
	pay, err := h.customerPayments()
	if err != nil {
		return nil
	}
	pool, now := h.Auth.Service.Pool, h.Auth.Service.Now().UTC()
	rows, err := pool.Query(ctx, `SELECT organisation_id,obligation_id,attempt,record_kind,record_id,intent_id,component,amount_minor,currency,authority_id,state FROM customer_collections WHERE state IN ('OPEN','DIVIDED') AND next_attempt_at<=$1 ORDER BY next_attempt_at LIMIT $2`, now, limit)
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByName[collection])
	if err != nil {
		return err
	}
	var failures []error
	for _, c := range list {
		moved, err := h.followCollection(ctx, pay, c)
		wait := "make_interval(secs=>least(900,15*power(2,least(attempts,6))))"
		if err != nil {
			failures = append(failures, err)
		} else if moved {
			continue
		}
		if _, err = pool.Exec(ctx, `UPDATE customer_collections SET attempts=attempts+1,next_attempt_at=$3::timestamptz+`+wait+`,updated_at=$3 WHERE obligation_id=$1 AND attempt=$2 AND state IN ('OPEN','DIVIDED')`, c.Obligation, c.Attempt, now); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (h *Handler) followCollection(ctx context.Context, pay payment.CustomerBills, c collection) (bool, error) {
	call := companyCall(ctx, c.Org)
	in, err := pay.Intent(call, c.Intent)
	if err != nil {
		return false, err
	}
	if in.ID != c.Intent || in.AmountMinor != c.Amount || in.Currency != c.Currency {
		return true, h.closeCollection(ctx, c, "DISPUTED", "READBACK_MISMATCH")
	}
	switch {
	case in.State == "REVERSED" || in.SettlementState == "REVERSED":
		return true, h.closeCollection(ctx, c, "DISPUTED", "REVERSED")
	case in.State == "VERIFIED_FAILURE" || in.State == "CANCELLED":
		// Payment is certain that nothing was kept. The customer may try again.
		return true, h.closeCollection(ctx, c, "PAYMENT_REQUESTED", in.State)
	case in.State != "VERIFIED_SUCCESS":
		return false, nil
	}
	if c.State == "OPEN" {
		kind := "BENEFICIARY"
		if c.Component == "DEPOSIT" {
			kind = "DEPOSIT"
		}
		if _, err = pay.AllocateFee(call, c.Intent, []payment.FeeLine{{AuthorityID: c.Authority, ComponentRef: "bill", Kind: kind, AmountMinor: c.Amount, Currency: c.Currency}}, "customer-bill-allocation:"+c.Intent.String()); err != nil {
			return false, err
		}
		if _, err = h.Auth.Service.Pool.Exec(ctx, `UPDATE customer_collections SET state='DIVIDED',attempts=0,updated_at=now() WHERE obligation_id=$1 AND attempt=$2 AND state='OPEN'`, c.Obligation, c.Attempt); err != nil {
			return false, err
		}
	}
	if in.SettlementState != "SETTLED" {
		return false, nil
	}
	return true, h.closeCollection(ctx, c, "SETTLED", "SETTLED")
}

// closeCollection ends one payment and says so on the receivable.
func (h *Handler) closeCollection(ctx context.Context, c collection, to, reason string) error {
	return withServiceTx(ctx, h, func(ctx context.Context, tx pgx.Tx) error {
		state := "ENDED"
		if to == "SETTLED" {
			state = to
		}
		tag, err := tx.Exec(ctx, `UPDATE customer_collections SET state=$3,reason=$4,updated_at=now() WHERE obligation_id=$1 AND attempt=$2 AND state IN ('OPEN','DIVIDED')`, c.Obligation, c.Attempt, state, reason)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		o, err := opsLock[FinancialObligation](ctx, tx, "financial_obligations", c.Org, c.Obligation)
		if err != nil {
			return err
		}
		if o.PaymentReference != nil && *o.PaymentReference == c.Intent && (o.State == "PAYMENT_REQUESTED" || o.State == "UNKNOWN_PENDING_READBACK") {
			settled := o.SettledMinor
			if to == "SETTLED" {
				settled = o.AmountMinor
			}
			if _, err = tx.Exec(ctx, `UPDATE financial_obligations SET state=$2,settled_minor=$3,settlement_state=$4,last_readback_at=now(),version=version+1,updated_at=now() WHERE id=$1`, o.ID, to, settled, reason); err != nil {
				return err
			}
			if err = h.customerPaid(ctx, tx, c.Org, o, "CUSTOMER_PAYMENT_"+reason, to); err != nil {
				return err
			}
			if to == "DISPUTED" {
				if _, err = tx.Exec(ctx, `INSERT INTO financial_exception_cases(id,organisation_id,property_id,kind,source_type,source_id,amount_delta_minor,currency,created_by) SELECT $1,organisation_id,property_id,$3,'FINANCIAL_OBLIGATION',id,amount_minor,currency,created_by FROM financial_obligations WHERE id=$2 ON CONFLICT DO NOTHING`,
					ids.New(), o.ID, map[bool]string{true: "PAYMENT_REVERSAL", false: "PAYMENT_UNKNOWN"}[reason == "REVERSED"]); err != nil {
					return err
				}
			}
		} else if to == "SETTLED" && o.State != "SETTLED" {
			return nil // Staff took it over. They read the payment back themselves.
		}
		if to != "SETTLED" {
			return nil
		}
		if c.Kind == "deposit_obligation" {
			return h.moveBilled(ctx, tx, c.Org, c.Kind, c.Record, "HELD", "RECORD_HELD", map[string]any{"held_minor": c.Amount})
		}
		if c.Kind == "rent_obligation" {
			return h.moveBilled(ctx, tx, c.Org, c.Kind, c.Record, "SETTLED", "RECORD_SETTLEMENT", map[string]any{"verified_settled_minor": c.Amount, "settlement_source": "payment-service-readback"})
		}
		return nil // A purchase step is confirmed by two people of the company.
	})
}
