package usecases

import (
	"context"
	"crypto/sha256"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/domain"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/payment"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// A customer pays what they agreed with an owner: rent, a deposit, one step
// of a purchase, a stay or its extension. The amount, the parts and the
// parties come from the agreement that both sides accepted, never from the
// request. One business has one payment, however often it is asked for.

// CustomerBill is what the customer owes on one record.
type CustomerBill struct {
	BusinessRef  string  `json:"business_ref"`
	AmountMinor  int64   `json:"amount_minor"`
	DepositMinor int64   `json:"deposit_minor"`
	Currency     string  `json:"currency"`
	Country      string  `json:"country"`
	RecordState  string  `json:"record_state"`
	Payable      bool    `json:"payable"`
	Reason       string  `json:"reason"`
	IntentID     *ids.ID `json:"intent_id"`
	State        string  `json:"state"`
	Settlement   string  `json:"settlement_state"`
	CheckoutURL  string  `json:"checkout_url"`
	Lines        []Line  `json:"lines"`
	// What went back to the customer, and what is on its way.
	RefundedMinor      int64 `json:"refunded_minor"`
	RefundPendingMinor int64 `json:"refund_pending_minor"`
}

// Line is one part of a bill.
type Line struct {
	Kind        string `json:"kind"`
	Label       string `json:"label"`
	AmountMinor int64  `json:"amount_minor"`
	Refundable  bool   `json:"refundable"`
}

// CustomerCheckoutInput comes from marketplace-service, which made the
// wallet and, for a deposit, the authority that keeps it the customer's.
type CustomerCheckoutInput struct {
	Wallet ids.ID `json:"wallet_id"`
	// Party is how payment-service names the customer. The receipt of the
	// quote proves that the wallet is the customer's before any charge.
	Party            string  `json:"party_ref"`
	Email            string  `json:"email"`
	DepositAuthority *ids.ID `json:"deposit_authority_id"`
	// AmountMinor is what the customer was shown.
	AmountMinor int64 `json:"amount_minor"`
}

type customerPayments interface {
	FinancialCoreClient
	ResolvePolicy(context.Context, ids.ID, payment.PolicyChoice) (payment.FeePolicy, error)
	LockFeeQuote(context.Context, ids.ID, payment.FeeQuote, string) (payment.AcceptedQuote, error)
	PutOwnerAuthority(context.Context, ids.ID, payment.CoreAuthority, string) error
	LegalEntityName() string
}

func (s *Service) customerPayments() (customerPayments, error) {
	c, ok := s.walletRegistration.(customerPayments)
	if !ok {
		return nil, unavailable("Payment by the customer", "payment-service")
	}
	return c, nil
}

// feeKind is how payment-service classifies an accepted fee.
func feeKind(line domain.LineItem) string {
	switch {
	case line.PayableTo == "PLATFORM" && line.Timing == "UPFRONT":
		return "PLATFORM"
	case slices.Contains([]string{"UTILITY", "TAX", "PROCESSING"}, line.Category):
		return line.Category
	case line.Category == "LEGAL" || line.Category == "AGREEMENT":
		return "LEGAL"
	}
	return "SERVICE"
}

// customerTerms is everything that a quote for a bill says.
type customerTerms struct {
	policy     payment.PolicyChoice
	schedule   string
	consent    string
	components []payment.CoreComponent
	labels     map[string]string
	total      int64
}

func (t *customerTerms) add(ref, label, kind, recurrence string, amount int64, party, evidence string) {
	t.components = append(t.components, payment.CoreComponent{Ref: ref, Kind: kind, AmountMinor: amount, PayerRef: party, Recurrence: recurrence, ServiceEvidenceRef: evidence})
	t.labels[ref] = label
	t.total += amount
}

func (t customerTerms) deposit() (n int64) {
	for _, c := range t.components {
		if c.Kind == "DEPOSIT" {
			n += c.AmountMinor
		}
	}
	return n
}

// termsFor reads the parts of a bill from the accepted agreement. party is
// how payment-service names the customer.
func (s *Service) termsFor(ctx context.Context, b CoreBusinessContext, party string) (customerTerms, error) {
	t := customerTerms{labels: map[string]string{}, schedule: "ONE_TIME", consent: "signed-lease:" + b.AgreementRef + ":" + b.AgreementVersion,
		policy: payment.PolicyChoice{Jurisdiction: b.Country, Currency: b.Currency, Key: b.Families[0], At: s.now()}}
	switch b.Type {
	case AggRentObligation:
		return t, s.rentTerms(ctx, b, party, &t)
	case "deposit_obligation":
		t.policy.Contract, t.policy.Product = "RESIDENTIAL_LEASE", "SECURITY_DEPOSIT"
		t.add("deposit", "Refundable deposit", "DEPOSIT", "REFUNDABLE_DEPOSIT", b.AmountMinor, party, "")
	case "closing_milestone":
		t.policy.Contract, t.policy.Product, t.consent = "SALE_AGREEMENT", "PROPERTY", "accepted-sale:"+b.AgreementRef+":"+b.AgreementVersion
		if b.Families[0] == "LAND_PURCHASE" {
			t.policy.Product = "LAND"
		}
		var title string
		if err := s.dbq(ctx).QueryRow(ctx, `SELECT title FROM closing_milestones WHERE id=$1`, b.ID).Scan(&title); err != nil {
			return t, err
		}
		t.add("purchase", title, "SALE", "ONE_TIME", b.AmountMinor, party, "")
	case AggBooking, aggExtension:
		t.policy.Contract, t.policy.Product, t.consent = "SHORTLET_BOOKING", "ACCOMMODATION", "accepted-booking:"+b.ID.String()+":"+b.AgreementVersion
		if b.AcceptedCost == nil {
			t.add("stay", "Stay", "ACCOMMODATION", "ONE_TIME", b.AmountMinor, party, "")
			break
		}
		for _, l := range b.AcceptedCost.Lines {
			switch {
			case l.AmountMinor <= 0:
			case l.Category == "ACCOMMODATION":
				t.add(l.Code, l.Label, "ACCOMMODATION", "ONE_TIME", l.AmountMinor, party, "")
			case l.Refundable:
				t.add(l.Code, l.Label, "DEPOSIT", "REFUNDABLE_DEPOSIT", l.AmountMinor, party, "")
			case l.Mandatory && l.Category == "CLEANING":
				t.add(l.Code, l.Label, "CLEANING", "ONE_TIME", l.AmountMinor, party, "")
			case l.Mandatory:
				t.add(l.Code, l.Label, "ADD_ON", "ONE_TIME", l.AmountMinor, party, "")
			}
		}
	default:
		return t, precondition("NOT_PAID_BY_CUSTOMER", "The customer does not pay this.")
	}
	if t.total != b.AmountMinor {
		return t, precondition("BILL_NOT_CLEAR", "The parts of this bill do not add up to its amount. Ask the owner to correct it before you pay.")
	}
	return t, nil
}

func (s *Service) rentTerms(ctx context.Context, b CoreBusinessContext, party string, t *customerTerms) error {
	var fees int64
	var agreement, source string
	var first bool
	if err := s.dbq(ctx).QueryRow(ctx, `SELECT t.recurring_fees_minor,t.frequency,a.agreement_kind,a.source,o.period_start=t.start_date FROM rent_obligations o JOIN tenancies t ON t.id=o.tenancy_id JOIN agreements a ON a.id=t.agreement_id WHERE o.id=$1`, b.ID).
		Scan(&fees, &t.schedule, &agreement, &source, &first); err != nil {
		return err
	}
	first = first && source != "RENEWAL"
	t.policy.Contract, t.policy.Product = agreement, "RENT"
	kind, label := "RENT", "Rent"
	switch agreement {
	case "COMMERCIAL_LEASE":
	case "LAND_LEASE":
		kind, label = "OCCUPATION", "Ground rent"
	default:
		t.policy.Contract, t.policy.Key = "RESIDENTIAL_LEASE", "RESIDENTIAL_SUBSEQUENT"
		if first {
			t.policy.Key = "RESIDENTIAL_INITIAL"
		} else if source == "RENEWAL" {
			t.policy.Key = "TENANCY_RENEWAL"
		}
	}
	t.add("rent", label, kind, "RECURRING", b.AmountMinor-fees, party, "")
	if b.AcceptedCost == nil {
		return nil
	}
	for _, l := range b.AcceptedCost.Lines {
		if !l.Mandatory || l.Refundable || l.Category == "RENT" || l.AmountMinor <= 0 {
			continue
		}
		what := feeKind(l)
		switch {
		case l.Timing == "RECURRING":
			recurrence := "RECURRING"
			if what == "TAX" {
				recurrence = "TAX"
			} else if what == "PROCESSING" {
				recurrence = "PROVIDER_PROCESSING"
			}
			t.add(l.Code, l.Label, what, recurrence, l.AmountMinor, party, "")
		case l.Timing == "UPFRONT" && first:
			evidence, recurrence := "", "ONE_TIME"
			if what == "LEGAL" {
				// A legal charge is paid for legal work that a professional did.
				var work ids.ID
				err := s.dbq(ctx).QueryRow(ctx, `SELECT id FROM professional_appointments WHERE property_id=$1 AND status='ACCEPTED' AND purpose IN ('CONVEYANCING','LEGAL_DUE_DILIGENCE','OTHER') ORDER BY created_at DESC LIMIT 1`, b.PropertyID).Scan(&work)
				if isNoRows(err) {
					return precondition("LEGAL_WORK_NOT_SHOWN", "The bill has a legal charge, and no accepted work of a legal professional is on record for the property. The owner must add it or drop the charge.")
				}
				if err != nil {
					return err
				}
				evidence, recurrence = "professional-appointment:"+work.String(), "ACTUAL_SERVICE_ONLY"
			}
			t.add(l.Code, l.Label, what, recurrence, l.AmountMinor, party, evidence)
		}
	}
	return nil
}

// customerBusiness finds a business of which the customer is the payer.
func (s *Service) customerBusiness(ctx context.Context, customer ids.ID, kind string, id ids.ID) (CoreBusinessContext, error) {
	if !slices.Contains([]string{AggRentObligation, "deposit_obligation", "closing_milestone", AggBooking, aggExtension}, kind) {
		return CoreBusinessContext{}, notFound("bill")
	}
	b, _, err := s.coreBusiness(ctx, kind, id)
	if err != nil {
		return b, err
	}
	if b.PayerRef != string(platform.DomainMarketplace)+":"+customer.String() {
		return b, notFound("bill")
	}
	return b, nil
}

// owes says whether something is due on a business now.
func (s *Service) owes(ctx context.Context, b CoreBusinessContext) error {
	if b.Type != AggRentObligation {
		if err := coreBusinessCanCollect(b); err != nil {
			return err
		}
		return s.notOnHold(ctx, b)
	}
	var paid int64
	var collection string
	var first bool
	if err := s.dbq(ctx).QueryRow(ctx, `SELECT o.paid_minor+o.refunded_minor,t.rent_collection,o.period_start=t.start_date FROM rent_obligations o JOIN tenancies t ON t.id=o.tenancy_id WHERE o.id=$1`, b.ID).Scan(&paid, &collection, &first); err != nil {
		return err
	}
	if collection != "PLATFORM" {
		return precondition("PAID_OUTSIDE", "Your agreement says that this rent is paid to the owner directly.")
	}
	if paid != 0 || !slices.Contains([]string{"SCHEDULED", "DUE", "OVERDUE"}, b.Status) {
		return precondition("NOTHING_TO_PAY", "Nothing is due here now.")
	}
	if first {
		return s.notOnHold(ctx, b)
	}
	return nil // who already lives there still pays the rent
}

// notOnHold keeps a customer from paying into a deal while the platform
// examines a report about the property.
func (s *Service) notOnHold(ctx context.Context, b CoreBusinessContext) error {
	held, err := passport.OnHold(ctx, s.dbq(ctx), ownerPassport(b.PropertyID))
	if err == nil && held {
		err = precondition("PROPERTY_ON_HOLD", "The platform is looking into a report about this property. Nothing can be paid until that is decided.")
	}
	return err
}

// CustomerBill shows what is owed and how its payment stands. The state of
// the payment is read at payment-service every time.
func (s *Service) CustomerBill(ctx context.Context, customer ids.ID, kind string, id ids.ID) (CustomerBill, error) {
	b, err := s.customerBusiness(ctx, customer, kind, id)
	if err != nil {
		return CustomerBill{}, err
	}
	out := CustomerBill{BusinessRef: b.Type + ":" + b.ID.String(), AmountMinor: b.AmountMinor, Currency: b.Currency, Country: b.Country, RecordState: b.Status, State: "NOT_STARTED", Lines: []Line{}}
	t, err := s.termsFor(ctx, b, b.PayerRef)
	if err == nil {
		out.AmountMinor, out.DepositMinor = t.total, t.deposit()
		for _, c := range t.components {
			out.Lines = append(out.Lines, Line{Kind: c.Kind, Label: t.labels[c.Ref], AmountMinor: c.AmountMinor, Refundable: c.Kind == "DEPOSIT"})
		}
		err = s.owes(ctx, b)
	}
	if err != nil {
		var known *apperrors.Error
		if !errors.As(err, &known) || known.Status >= 500 {
			return out, err
		}
		out.Reason = known.Code
	}
	bound, bindErr := s.coreBinding(ctx, kind, id)
	if bindErr == nil {
		pay, clientErr := s.customerPayments()
		if clientErr != nil {
			return out, clientErr
		}
		intent, readErr := pay.Collection(coreOwnerContext(ctx, bound.Business.OwnerID), bound.Intent.ID)
		if readErr != nil {
			return out, downstream("payment-service", readErr)
		}
		out.IntentID, out.State, out.Settlement, out.AmountMinor = &intent.ID, intent.State, intent.SettlementState, intent.AmountMinor
		if intent.CheckoutURL != nil && !slices.Contains(paymentDecided, intent.State) {
			out.CheckoutURL = *intent.CheckoutURL
		}
		if out.Reason == "PROPERTY_ON_HOLD" {
			out.CheckoutURL = ""
		}
		out.Payable = (out.CheckoutURL != "" || slices.Contains(paymentEnded, intent.State)) && err == nil
		if intent.State == "VERIFIED_SUCCESS" || intent.State == "REVERSED" {
			r, readErr := s.readCoreReceipt(ctx, bound)
			if readErr != nil {
				return out, readErr
			}
			out.RefundedMinor, out.RefundPendingMinor = r.RefundedMinor, r.RefundPendingMinor
		}
		return out, nil
	}
	if b.IntentRef != nil {
		out.Reason = "PAYMENT_UNDER_REVIEW"
		return out, nil
	}
	out.Payable = err == nil
	return out, nil
}

// paymentDecided are the states in which the provider's page is no use.
var paymentDecided = []string{"VERIFIED_SUCCESS", "VERIFIED_FAILURE", "CANCELLED", "REVERSED"}

// paymentEnded are the states in which nothing was collected and nothing will
// be. Money that a provider reports later is an exception of payment-service.
var paymentEnded = []string{"VERIFIED_FAILURE", "CANCELLED"}

// clearEnded puts a failed payment of a bill aside, so that a new one can
// start, and says how many were put aside so far.
func (s *Service) clearEnded(ctx context.Context, pay customerPayments, kind string, id ids.ID) (int, error) {
	bound, err := s.coreBinding(ctx, kind, id)
	if err == nil {
		intent, err := pay.Collection(coreOwnerContext(ctx, bound.Business.OwnerID), bound.Intent.ID)
		if err != nil {
			return 0, downstream("payment-service", err)
		}
		if slices.Contains(paymentEnded, intent.State) {
			if err = s.InTx(ctx, func(ctx context.Context) error { return s.setAside(ctx, bound, intent) }); err != nil {
				return 0, err
			}
		}
	}
	return s.endedCollections(ctx, kind, id)
}

func (s *Service) endedCollections(ctx context.Context, kind string, id ids.ID) (n int, err error) {
	err = s.dbq(ctx).QueryRow(ctx, `SELECT count(*) FROM ended_collections WHERE business_type=$1 AND business_id=$2`, kind, id).Scan(&n)
	return n, err
}

func (s *Service) setAside(ctx context.Context, b CoreBinding, intent payment.CollectionIntent) error {
	bindings, column, table := "financial_core_business_bindings", "business_id", coreBusinessTable(b.Business.Type)
	if b.Business.Type == AggRentObligation {
		bindings, column, table = "financial_core_collections", "obligation_id", "rent_obligations"
	}
	tx, now := mustTx(ctx), s.now()
	tag, err := tx.Exec(ctx, `UPDATE `+bindings+` SET observed_state=$2,settlement_state=$3,updated_at=$4 WHERE intent_id=$1`, intent.ID, intent.State, intent.SettlementState, now)
	if err != nil || tag.RowsAffected() == 0 {
		return err // somebody else put it aside at the same moment
	}
	if _, err = tx.Exec(ctx, `INSERT INTO ended_collections(intent_id,quote_id,business_type,business_id,property_id,owner_account_id,state,binding,ended_at) SELECT b.intent_id,b.quote_id,$2,b.`+column+`,$3,$4,b.observed_state,to_jsonb(b),$5 FROM `+bindings+` b WHERE b.intent_id=$1`,
		intent.ID, b.Business.Type, b.Business.PropertyID, b.Business.OwnerID, now); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM `+bindings+` WHERE intent_id=$1`, intent.ID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE `+table+` SET payment_intent_ref=NULL,last_payment_status=$3,last_checked_at=$4 WHERE id=$1 AND payment_intent_ref=$2`, b.Business.ID, intent.ID.String(), "FINANCIAL_CORE:"+intent.State, now); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE customer_collections SET state='ENDED',reason_code=$3,updated_at=$4 WHERE business_type=$1 AND business_id=$2`, b.Business.Type, b.Business.ID, "PAYMENT_"+intent.State, now); err != nil {
		return err
	}
	return s.record(ctx, "customer.payment_ended", b.Business.Type, b.Business.ID, map[string]any{"intent_id": intent.ID, "state": intent.State}, nil)
}

// heldFor gives something the same ID however often it is asked for.
func heldFor(base ids.ID, parts ...string) ids.ID {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	id := base
	copy(id[6:], sum[:10])
	id[6], id[8] = id[6]&0x0f|0x70, id[8]&0x3f|0x80
	return id
}

// ownerActs is the recorded owner, whose signed agreement or accepted
// booking says that the platform collects this money. An owner who lost
// access to the account collects nothing.
func (s *Service) ownerActs(ctx context.Context, owner ids.ID) (authz.Subject, error) {
	a, err := s.q.GetAccount(ctx, s.dbq(ctx), owner)
	if err != nil {
		return authz.Subject{}, err
	}
	st := domain.AccountStatus(a.Status)
	if !st.CanAuthenticate() {
		return authz.Subject{}, ownerNotReady()
	}
	return authz.Subject{Kind: authz.KindOwnerSession, ActorDomain: platform.DomainIndividualOwner, ActorID: owner, Account: &authz.AccountContext{AccountID: owner, Status: st, Standing: true}}, nil
}

func ownerNotReady() error {
	return conflict("OWNER_NOT_READY", "The owner cannot receive money on the platform yet. Nothing was charged. Do not pay the owner outside the platform because of this.")
}

// CheckoutEvidence is what payment-service answered.
type CheckoutEvidence struct {
	Subject    authz.Subject
	Collection CoreCollectionEvidence
	Customer   ids.ID
	Deposit    *ids.ID
}

// PrepareCustomerCheckout starts the payment of a bill, or finds the one
// that was started. It runs outside a transaction and may be repeated.
func (s *Service) PrepareCustomerCheckout(ctx context.Context, customer ids.ID, kind string, id ids.ID, in CustomerCheckoutInput) (CheckoutEvidence, error) {
	out := CheckoutEvidence{Customer: customer, Deposit: in.DepositAuthority}
	b, err := s.customerBusiness(ctx, customer, kind, id)
	if err != nil {
		return out, err
	}
	if err = s.owes(ctx, b); err != nil {
		return out, err
	}
	pay, err := s.customerPayments()
	if err != nil {
		return out, err
	}
	if out.Subject, err = s.ownerActs(ctx, b.OwnerID); err != nil {
		return out, err
	}
	ended, err := s.clearEnded(ctx, pay, kind, id)
	if err != nil {
		return out, err
	}
	if ended > 0 { // the earlier payment is no longer named on the record
		if b, err = s.customerBusiness(ctx, customer, kind, id); err != nil {
			return out, err
		}
	}
	var quote ids.ID
	bound, err := s.coreBinding(ctx, kind, id)
	if err == nil {
		quote = bound.QuoteID
	} else if b.IntentRef != nil {
		return out, precondition("PAYMENT_UNDER_REVIEW", "An earlier payment of this bill is being looked at. Do not pay again.")
	} else {
		t, err := s.termsFor(ctx, b, in.Party)
		if err != nil {
			return out, err
		}
		if in.AmountMinor != t.total {
			return out, conflict("AMOUNT_CHANGED", "The amount changed. Read the bill again.")
		}
		if t.deposit() > 0 && in.DepositAuthority == nil {
			return out, precondition("DEPOSIT_PROTECTION_REQUIRED", "A deposit stays yours until it is returned or a claim is decided. That needs your verified identity.")
		}
		policy, err := pay.ResolvePolicy(ctx, b.OwnerID, t.policy)
		if err != nil {
			var re *httpx.RemoteError
			if errors.As(err, &re) && re.Status == 403 {
				return out, conflict("PAYMENT_NOT_OFFERED", "Payment of this kind is not open on the platform yet. Nothing was charged.")
			}
			return out, downstream("payment-service", err)
		}
		if !slices.Contains(policy.Schedules, t.schedule) {
			return out, conflict("PAYMENT_NOT_OFFERED", "Payment on this schedule is not open on the platform yet. Nothing was charged.")
		}
		// Nobody pays before it is certain that the owners can be paid.
		if _, _, err = s.ownerShares(ctx, pay, b, t.components); err != nil {
			return out, err
		}
		parts := []string{b.Type, "quote", in.Wallet.String(), policy.ID.String(), b.AgreementVersion}
		if ended > 0 {
			parts = append(parts, itoa(ended))
		}
		quote = heldFor(b.ID, parts...)
		q := payment.FeeQuote{ID: quote, Domain: "individual-owner", BusinessRef: b.Type + ":" + b.ID.String(), WalletID: in.Wallet, PayerType: b.PayerTypes[0],
			PayerConsentRef: t.consent, LegalPartyRef: in.Party, QuoteVersion: policy.Version, AgreementRef: b.AgreementRef, AgreementVersion: b.AgreementVersion, PolicyID: policy.ID,
			Currency: b.Currency, Jurisdiction: policy.Jurisdiction, Schedule: t.schedule, AmountMinor: t.total, Components: t.components}
		if _, err = pay.LockFeeQuote(ctx, b.OwnerID, q, "customer-bill:"+quote.String()); err != nil {
			return out, downstream("payment-service", err)
		}
	}
	out.Collection, err = s.PrepareCoreCollection(ctx, out.Subject, id, CoreCollectionInput{BusinessType: kind, AcceptedCollectionInput: AcceptedCollectionInput{QuoteID: quote, PayerEmail: in.Email}})
	return out, err
}

// RecordCustomerCheckout binds the payment to the bill.
func (s *Service) RecordCustomerCheckout(ctx context.Context, kind string, id ids.ID, ev CheckoutEvidence) error {
	if _, err := s.RecordCoreCollection(ctx, ev.Subject, id, ev.Collection); err != nil {
		return err
	}
	b, now := ev.Collection.Business, s.now()
	tag, err := mustTx(ctx).Exec(ctx, `INSERT INTO customer_collections(business_type,business_id,property_id,owner_account_id,customer_ref_id,deposit_authority_id,next_attempt_at,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$7,$7)
 ON CONFLICT (business_type,business_id) DO UPDATE SET deposit_authority_id=excluded.deposit_authority_id,state='OPEN',reason_code=NULL,attempts=0,next_attempt_at=excluded.next_attempt_at,created_at=excluded.created_at,updated_at=excluded.updated_at WHERE customer_collections.state='ENDED'`,
		kind, id, b.PropertyID, b.OwnerID, ev.Customer, ev.Deposit, now)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return s.record(ctx, "customer.payment_started", kind, id, map[string]any{"intent_id": ev.Collection.Intent.ID, "amount_minor": ev.Collection.Intent.AmountMinor}, nil)
}

type share struct {
	account ids.ID
	bps     int
}

// ownersOf reads who owns the property now, and in what shares.
func (s *Service) ownersOf(ctx context.Context, b CoreBusinessContext) ([]share, error) {
	rows, err := s.Pool.Query(ctx, `SELECT r.claim_type,p.account_id,p.share_bps FROM ownership_records r LEFT JOIN ownership_parties p ON p.ownership_record_id=r.id AND p.status='ACTIVE' AND p.party_role IN ('OWNER','CO_OWNER','BENEFICIAL_OWNER') AND (p.valid_until IS NULL OR p.valid_until>$2)
		WHERE r.property_id=$1 AND r.is_primary AND r.status='VERIFIED' AND (r.expires_at IS NULL OR r.expires_at>$2) ORDER BY p.id`, b.PropertyID, s.now())
	if err != nil {
		return nil, err
	}
	type party struct {
		Claim   string
		Account *ids.ID
		Share   *int32
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[party])
	if err != nil {
		return nil, err
	}
	var out []share
	total := 0
	for _, p := range list {
		if p.Account != nil && p.Share != nil {
			out = append(out, share{*p.Account, int(*p.Share)})
			total += int(*p.Share)
		} else if p.Account != nil && *p.Account != b.OwnerID || p.Account == nil && p.Claim != "SOLE" {
			return nil, ownerNotReady()
		}
	}
	if len(out) == 0 && len(list) > 0 && list[0].Claim == "SOLE" {
		return []share{{b.OwnerID, 10000}}, nil
	}
	if total != 10000 {
		return nil, ownerNotReady()
	}
	return out, nil
}

type attester interface {
	Attest(ctx context.Context, verification, identity ids.ID, key string) error
}

// ownerShares names every owner as beneficiary of their share of what the
// owners receive. It fails unless each of them is verified and has a wallet.
func (s *Service) ownerShares(ctx context.Context, pay customerPayments, b CoreBusinessContext, parts []payment.CoreComponent) ([]share, []ids.ID, error) {
	owners, err := s.ownersOf(ctx, b)
	if err != nil {
		return nil, nil, err
	}
	var kinds []string
	var most int64
	for _, c := range parts {
		if c.Kind != "DEPOSIT" {
			most += c.AmountMinor
			if !slices.Contains(kinds, c.Kind) {
				kinds = append(kinds, c.Kind)
			}
		}
	}
	if most == 0 {
		return nil, nil, nil
	}
	slices.Sort(kinds)
	var out []ids.ID
	for _, o := range owners {
		snap, err := pay.Snapshot(ctx, o.account)
		if err != nil {
			return nil, nil, downstream("payment-service", err)
		}
		if snap.Wallet.Currency != b.Currency {
			return nil, nil, ownerNotReady()
		}
		var check ids.ID
		err = s.Pool.QueryRow(ctx, `SELECT verification_id FROM verification_links WHERE account_id=$1 AND verification_type='IDENTITY' AND status='VERIFIED' AND expires_at>$2 ORDER BY expires_at DESC LIMIT 1`, o.account, s.now()).Scan(&check)
		if isNoRows(err) {
			return nil, nil, ownerNotReady()
		}
		if err != nil {
			return nil, nil, err
		}
		id := heldFor(b.ID, b.Type, "owner", o.account.String(), itoa(o.bps), check.String(), snap.Wallet.WalletID.String())
		have, err := pay.Authority(coreOwnerContext(ctx, o.account), id)
		if err == nil {
			if !have.Active {
				return nil, nil, ownerNotReady()
			}
			out = append(out, id)
			continue
		}
		var re *httpx.RemoteError
		if !errors.As(err, &re) || re.Status != 404 {
			return nil, nil, downstream("payment-service", err)
		}
		if a, ok := s.Verification.(attester); ok {
			if err = a.Attest(coreOwnerContext(ctx, o.account), check, snap.Wallet.IdentityID, "owner-wallet:"+check.String()); err != nil {
				return nil, nil, downstream("verification-service", err)
			}
		}
		wallet := snap.Wallet.WalletID
		err = pay.PutOwnerAuthority(ctx, o.account, payment.CoreAuthority{ID: id, Domain: "individual-owner", BusinessRef: b.Type + ":" + b.ID.String(), WalletID: &wallet, LegalPartyRef: snap.CanonicalPartyRef,
			Role: snap.Wallet.Role, Currency: b.Currency, LegalEntity: pay.LegalEntityName(), Components: kinds, EvidenceRef: b.PropertyID.String(), OwnershipBPS: o.bps, MaxMinor: most,
			ExpiresAt: s.now().AddDate(1, 0, 0).Truncate(time.Second)}, "customer-bill-owner:"+id.String())
		if errors.As(err, &re) && re.Status == 403 {
			return nil, nil, ownerNotReady()
		}
		if errors.As(err, &re) && re.Status == 409 {
			// Two customers' requests named the owner at the same moment.
			if have, err = pay.Authority(coreOwnerContext(ctx, o.account), id); err == nil && !have.Active {
				err = ownerNotReady()
			}
		}
		if err != nil {
			return nil, nil, downstream("payment-service", err)
		}
		out = append(out, id)
	}
	return owners, out, nil
}

// ownerLines divides what a customer paid among the recorded owners. A
// deposit stays the customer's.
func (s *Service) ownerLines(ctx context.Context, b CoreBinding, parts []payment.CoreComponent) ([]payment.CoreLineInput, error) {
	pay, err := s.customerPayments()
	if err != nil {
		return nil, err
	}
	payable := map[string]string{}
	if b.Business.AcceptedCost != nil {
		for _, l := range b.Business.AcceptedCost.Lines {
			payable[l.Code] = l.PayableTo
		}
	}
	var deposit *ids.ID
	err = s.dbq(ctx).QueryRow(ctx, `SELECT deposit_authority_id FROM customer_collections WHERE business_type=$1 AND business_id=$2`, b.Business.Type, b.Business.ID).Scan(&deposit)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	owners, authorities, err := s.ownerShares(ctx, pay, b.Business, parts)
	if err != nil {
		return nil, err
	}
	split := precondition("DIVIDE_BY_HAND", "This payment has parts that are not simply the owners'. Name every beneficiary.")
	var out []payment.CoreLineInput
	for _, c := range parts {
		if c.Kind == "DEPOSIT" {
			if deposit == nil {
				return nil, split
			}
			out = append(out, payment.CoreLineInput{AuthorityID: *deposit, ComponentRef: c.Ref, Kind: "DEPOSIT", AmountMinor: c.AmountMinor, Currency: b.Intent.Currency})
			continue
		}
		if to := payable[c.Ref]; to != "" && to != "OWNER" {
			return nil, split
		}
		for i, o := range owners {
			part := c.AmountMinor / 10000 * int64(o.bps)
			rest := c.AmountMinor % 10000 * int64(o.bps)
			if rest%10000 != 0 {
				return nil, split
			}
			out = append(out, payment.CoreLineInput{AuthorityID: authorities[i], ComponentRef: c.Ref, Kind: "BENEFICIARY", AmountMinor: part + rest/10000, Currency: b.Intent.Currency})
		}
	}
	return out, nil
}

// managerShares says whether a manager's fee is taken from this payment. The
// owner then divides it, because only the owner knows what was agreed.
func (s *Service) managerShares(ctx context.Context, b CoreBusinessContext) (yes bool, err error) {
	kind := map[string]string{AggRentObligation: "PERCENT_OF_RENT", AggBooking: "PER_TASK", aggExtension: "PER_TASK"}[b.Type]
	err = s.dbq(ctx).QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM manager_assignments m JOIN manager_proposals p ON p.id=m.proposal_id WHERE m.property_id=$1 AND m.status IN ('ACTIVE','EXPIRING') AND m.starts_at<=$2 AND m.ends_at>$2 AND p.status='ACCEPTED' AND p.fee_type=$3)`, b.PropertyID, s.now(), kind).Scan(&yes)
	return yes, err
}

// RunCustomerCollections follows started payments: what arrived is divided
// among the owners at once, so that the customer's bill counts as paid. What
// the owner has to divide is looked at again until they did.
func (s *Service) RunCustomerCollections(ctx context.Context) error {
	if _, err := s.customerPayments(); err != nil {
		return nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT business_type,business_id FROM customer_collections WHERE state IN ('OPEN','LEFT_TO_OWNER') AND next_attempt_at<=now() ORDER BY next_attempt_at LIMIT 50`)
	if err != nil {
		return err
	}
	type item struct {
		Kind string
		ID   ids.ID
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[item])
	if err != nil {
		return err
	}
	for _, x := range list {
		state, reason, err := s.divide(ctx, x.Kind, x.ID)
		if err != nil {
			s.Logger.WarnContext(ctx, "customer payment not divided yet", "business_type", x.Kind, "business_id", x.ID, "error", err)
		}
		if _, err = s.Pool.Exec(ctx, `UPDATE customer_collections SET state=$3,reason_code=nullif($4,''),attempts=CASE WHEN $5 THEN attempts+1 ELSE attempts END,next_attempt_at=now()+make_interval(secs=>CASE WHEN $5 THEN least(3600,30*power(2,least(attempts,7))) WHEN $3='LEFT_TO_OWNER' OR created_at<now()-interval '1 day' THEN 3600 ELSE 15 END),updated_at=now() WHERE business_type=$1 AND business_id=$2`,
			x.Kind, x.ID, state, reason, err != nil); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) divide(ctx context.Context, kind string, id ids.ID) (state, reason string, err error) {
	b, err := s.coreBinding(ctx, kind, id)
	if err != nil {
		return "OPEN", "", err
	}
	r, err := s.readCoreReceipt(ctx, b)
	if err != nil {
		return "OPEN", "", err
	}
	if len(r.Allocations) > 0 {
		return "DIVIDED", "", nil
	}
	switch r.CollectionState {
	case "VERIFIED_SUCCESS":
	case "VERIFIED_FAILURE", "CANCELLED", "REVERSED":
		return "ENDED", "PAYMENT_" + r.CollectionState, nil
	default:
		return "OPEN", "", nil
	}
	if yes, err := s.managerShares(ctx, b.Business); err != nil {
		return "OPEN", "", err
	} else if yes {
		return "LEFT_TO_OWNER", "MANAGER_FEE_INCLUDED", nil
	}
	owner, err := s.ownerActs(ctx, b.Business.OwnerID)
	if err != nil {
		return "OPEN", apperrors.CodeOf(err), err
	}
	_, err = s.AllocateCoreBusiness(ctx, owner, id, CoreAllocationRequest{BusinessType: kind, Lines: []payment.CoreLineInput{}}, "customer-bill-divided:"+kind+":"+id.String())
	if err != nil {
		if apperrors.CodeOf(err) == "DIVIDE_BY_HAND" {
			return "LEFT_TO_OWNER", "DIVIDE_BY_HAND", nil
		}
		return "OPEN", apperrors.CodeOf(err), err
	}
	return "DIVIDED", "", nil
}
