package lifecycle

import (
	"context"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

type payableApproval struct{}
type DeliveryCollection = domainkit.DeliveryCollection
type DeliveryBacking = domainkit.DeliveryBacking

type CrewBacking = domainkit.CrewBacking
type CrewCollection = domainkit.CrewCollection

type payableProfile struct {
	family, product, contract, component, evidence, payer, recipient, business, mandate, missing string
}

var freightProfile = payableProfile{"COMMERCE_DELIVERY", "FREIGHT", "PROOF_OF_DELIVERY", "DELIVERY", "DELIVERY", "VENDOR", "SERVICE_COMPANY", "delivery:", "freight:", "DELIVERY_PAYMENT_NOT_FOUND"}
var crewProfile = payableProfile{"ARTISAN_MANPOWER", "SERVICE", "APPROVED_TIMESHEET", "MANPOWER", "ATTENDANCE", "SERVICE_COMPANY", "ARTISAN", "timesheet:", "crew:", "CREW_PAYMENT_NOT_FOUND"}

func (p payableProfile) operationKey(id ids.ID) string {
	if p == freightProfile {
		return "freight-" + id.String()
	}
	return "crew-" + id.String()
}

type payableTerms struct {
	Payment, Source, Record, Recipient, Proof, Policy ids.ID
	Agreement, Version, Digest                        string
	Amount, Tax, Fee                                  int64
	Expires                                           time.Time
}

func (s *Service) DeliveryBacking(ctx context.Context, id ids.ID) (DeliveryBacking, error) {
	out, _, e := s.readPayable(ctx, id, freightProfile)
	return out, e
}
func crewReceipt(b DeliveryBacking) CrewBacking {
	return CrewBacking{Payment: b.Payment, Sheet: b.Job, Payer: b.Payer, Terms: b.Terms, Amount: b.Amount, Tax: b.Tax, Fee: b.Fee, State: b.State, Intent: b.Intent, Allocation: b.Allocation, Released: b.Released, Refunded: b.Refunded, Reversed: b.Reversed, Checkout: b.Checkout}
}
func (s *Service) CrewBacking(ctx context.Context, id ids.ID) (CrewBacking, error) {
	b, _, e := s.readPayable(ctx, id, crewProfile)
	return crewReceipt(b), e
}
func (s *Service) CollectDelivery(ctx context.Context, in DeliveryCollection) (DeliveryBacking, error) {
	t := in.Terms
	if t.Invoice != t.Payment {
		return DeliveryBacking{}, fail("DELIVERY_TERMS_REQUIRED")
	}
	return s.collectPayable(ctx, freightProfile, payableTerms{t.Payment, t.Order, t.Job, t.Carrier, t.Proof, t.Policy, t.Agreement, t.Version, t.Digest(), t.Amount, t.Tax, t.Fee, t.Expires}, in.Consent, in.Action, in.Email)
}
func (s *Service) CollectCrew(ctx context.Context, in CrewCollection) (CrewBacking, error) {
	t := in.Terms
	b, e := s.collectPayable(ctx, crewProfile, payableTerms{t.Payment, t.EmployerAuthority, t.Sheet, t.Employee, t.Assignment, t.Policy, t.Agreement, t.Version, t.Digest(), t.Amount, t.Tax, t.Fee, t.Expires}, in.Consent, in.Action, in.Email)
	return crewReceipt(b), e
}
func (s *Service) readPayable(ctx context.Context, id ids.ID, profile payableProfile) (DeliveryBacking, BookingBacking, error) {
	var out DeliveryBacking
	var b BookingBacking
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return out, b, e
	}
	defer tx.Rollback(ctx)
	q, e := s.directBacking(ctx, tx, id, profile.family, profile.product, profile.contract, profile.missing, &b)
	if e != nil {
		return out, b, e
	}
	job, e := ids.ParseV7(q.AgreementRef)
	if e != nil || q.ID != id || q.PayerType != profile.payer || q.BusinessRef != profile.business+q.AgreementRef || q.LegalPartyRef != "artisan:"+b.Buyer.String() || q.Currency != "NGN" || q.ExpiresAt == nil || len(q.Components) == 0 {
		return out, b, fail("PAYABLE_QUOTE_MISMATCH")
	}
	delivery := q.Components[0]
	if delivery.Kind != profile.component || delivery.Beneficiary == nil || *delivery.Beneficiary != id || delivery.AmountMinor <= delivery.FeeMinor {
		return out, b, fail("PAYABLE_QUOTE_MISMATCH")
	}
	b.Amount, b.Tax, b.Fee = q.AmountMinor, q.AmountMinor-delivery.AmountMinor, delivery.FeeMinor
	if e = directLines(ctx, tx, id, &b); e != nil {
		return out, b, e
	}
	out = DeliveryBacking{Payment: id, Job: job, Payer: b.Buyer, Terms: q.QuoteVersion, Amount: b.Amount, Tax: b.Tax, Fee: b.Fee, State: "PENDING", Intent: b.Intent, Allocation: b.Allocation, Reversed: b.Reversed, Refunded: b.Refunded}
	for _, line := range b.Lines {
		out.Released += line.Released
	}
	switch {
	case b.State == "READY" && b.Intent == nil:
		// The quote was pinned before an interrupted initialization. Preserve
		// explicit seller retry until expiry without inventing an outstanding intent.
		out.State = "AUTHORIZED"
	case b.Reversed || b.Refunded > 0 && b.Refunded != b.Amount:
		out.State = "REVIEW"
	case b.Refunded == b.Amount:
		out.State = "REFUNDED"
	case b.State == "EXPIRED" || b.State == "CANCELLED" || b.State == "VERIFIED_FAILURE":
		out.State = "FAILED"
	case b.State == "RECONCILIATION_EXCEPTION" || b.Funded && b.Allocation != nil && !b.Protected:
		out.State = "REVIEW"
	case b.State == "VERIFIED_SUCCESS" && b.Funded && b.Protected && b.Allocation != nil:
		out.State = "FUNDED"
		if out.Released == b.Amount-b.Tax-b.Fee {
			out.State = "RELEASED"
		}
	}
	return out, b, tx.Commit(ctx)
}

func (s *Service) payableQuote(ctx context.Context, profile payableProfile, t payableTerms, w core.Wallet, payer ids.ID) (Quote, Policy, error) {
	var q Quote
	p, e := s.Policy(ctx, t.Policy)
	if e != nil {
		return q, p, e
	}
	if p.Key != profile.family || p.Product != profile.product || p.ContractType != profile.contract || p.Version != t.Version || p.Currency != "NGN" || p.Jurisdiction != "NG" || p.HumanReview || !has(p.EvidenceServices, string(platform.ArtisanService)) || len(p.Conditions) != 2 || !has(p.Conditions, profile.evidence) || !has(p.Conditions, "ACCEPTANCE") {
		return q, p, fail("PAYABLE_POLICY_REQUIRED")
	}
	var ok bool
	e = s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT FROM beneficiary_authorities a JOIN wallets w USING(wallet_id)
 JOIN identity_bindings b ON b.identity_id=w.identity_id AND b.domain=w.domain
 WHERE a.authority_id=$1 AND a.source_service=$2 AND a.snapshot->>'role'=$8
 AND a.wallet_id<>$3 AND b.account_id=$4 AND w.domain='artisan'
 AND a.snapshot->>'mandate_ref'=$5 AND a.business_ref=$6 AND NOT a.revoked AND a.expires_at>now())
 AND EXISTS(SELECT FROM allocation_lines l JOIN allocation_snapshots n USING(allocation_id)
 WHERE l.wallet_id=$3 AND l.authority_id=$7 AND l.snapshot->>'kind'='BENEFICIARY'
 AND NOT EXISTS(SELECT FROM allocation_snapshots newer WHERE newer.intent_id=n.intent_id AND newer.version>n.version))`, t.Payment, string(platform.ArtisanService), w.WalletID, t.Recipient, profile.mandate+t.Digest, profile.business+t.Record.String(), t.Source, profile.recipient).Scan(&ok)
	if e != nil {
		return q, p, e
	}
	if !ok {
		return q, p, core.Fail(403, "PAYABLE_PARTIES_REQUIRED")
	}
	party := "artisan:" + payer.String()
	q = Quote{ID: t.Payment, Domain: "artisan", BusinessRef: profile.business + t.Record.String(), PayerWalletID: w.WalletID, PayerType: profile.payer, PayerConsentRef: profile.mandate + t.Digest, LegalPartyRef: party, QuoteVersion: t.Digest, AgreementRef: t.Record.String(), AgreementVersion: t.Agreement, PolicyID: p.ID, Currency: "NGN", Jurisdiction: "NG", Schedule: "ONE_TIME", AmountMinor: t.Amount, ExpiresAt: &t.Expires}
	q.Components = []Component{{Beneficiary: &t.Payment, FeeMinor: t.Fee, Kind: profile.component, Ref: profile.component, AmountMinor: t.Amount - t.Tax, PayerRef: party, Recurrence: "ONE_TIME", ServiceEvidenceRef: t.Proof.String()}}
	if t.Tax > 0 {
		q.Components = append(q.Components, Component{Ref: profile.component + "-TAX", Kind: "TAX", TaxBaseRef: profile.component, AmountMinor: t.Tax, PayerRef: party, Recurrence: "TAX"})
	}
	return q, p, nil
}

// Only the approved company or seller may initiate this separate payment.
// Never charge the original customer or derive access from a job ID alone.
func (s *Service) collectPayable(ctx context.Context, profile payableProfile, t payableTerms, consent, action, email string) (DeliveryBacking, error) {
	var out DeliveryBacking

	for _, id := range []ids.ID{t.Payment, t.Record, t.Source, t.Recipient, t.Proof, t.Policy} {
		if id.ValidateV7() != nil {
			return out, fail("PAYABLE_TERMS_REQUIRED")
		}
	}
	if len(t.Agreement) != 64 || consent != t.Digest || t.Amount <= 0 || t.Amount > 9000000000000000 || t.Tax < 0 || t.Tax >= t.Amount || t.Fee < 0 || t.Fee >= t.Amount-t.Tax {
		return out, fail("PAYABLE_TERMS_REQUIRED")
	}
	ctx, w, payer, e := s.ProviderScope(ctx, t.Source)
	if e != nil {
		return out, e
	}
	if w.State != "ACTIVE" || profile == freightProfile && (w.Role != "VENDOR" && w.Role != "VENDOR_COMPANY") || profile == crewProfile && w.Role != "SERVICE_COMPANY" || payer == t.Recipient {
		return out, core.Fail(403, "PAYABLE_AUTHORITY_REQUIRED")
	}
	q, p, e := s.payableQuote(ctx, profile, t, w, payer)
	if e != nil {
		return out, e
	}
	if action == "COLLECT" {
		ctx = context.WithValue(ctx, payableApproval{}, t.Payment)
		key := profile.operationKey(t.Payment)
		if _, e = s.LockQuote(ctx, q, key); e != nil {
			return out, e
		}
		if _, e = s.CreateIntent(ctx, finance.IntentInput{LockedQuoteID: &t.Payment, WalletID: w.WalletID, AmountMinor: t.Amount, Currency: "NGN", Country: "NG", Category: p.Key, PolicyVersion: p.Version, EvidenceRef: consent, Email: email, RequiresCustody: p.RequiresCustody}, key); e != nil {
			return out, e
		}
	} else if action != "CHECK" && action != "RELEASE" {
		return out, fail("INVALID_PAYABLE_ACTION")
	}
	out, b, e := s.readPayable(ctx, t.Payment, profile)
	if e != nil {
		return out, e
	}
	if out.Payer != payer || out.Terms != consent || out.Job != t.Record || out.Amount != t.Amount || out.Tax != t.Tax || out.Fee != t.Fee {
		return DeliveryBacking{}, fail("PAYABLE_QUOTE_MISMATCH")
	}
	if b.State == "VERIFIED_SUCCESS" && out.Intent != nil && out.Allocation == nil && !b.Reversed && b.Refunded == 0 {
		_, e = s.Allocate(ctx, AllocationInput{IntentID: *out.Intent, Version: 1, Lines: []LineInput{{AuthorityID: t.Payment, ComponentRef: profile.component, Kind: "BENEFICIARY", Currency: "NGN", AmountMinor: t.Amount - t.Tax - t.Fee}}})
		if e != nil {
			return out, e
		}
		out, b, e = s.readPayable(ctx, t.Payment, profile)
		if e != nil {
			return out, e
		}
	}
	if action == "RELEASE" && out.State != "RELEASED" {
		if out.State != "FUNDED" || len(b.Lines) != 1 || out.Released != 0 {
			return out, core.Fail(409, "PAYABLE_RELEASE_NOT_READY")
		}
		line := b.Lines[0]
		release := Release{LineID: line.ID, AmountMinor: line.Amount, PolicyVersion: t.Version}
		for _, condition := range b.Conditions {
			ref := t.Proof.String()
			if condition == "ACCEPTANCE" {
				ref = t.Payment.String()
			}
			proof := Evidence{ID: ids.New(), Condition: condition, Reference: ref, LineID: line.ID, Version: t.Agreement, PolicyVersion: t.Version, ExpiresAt: time.Now().UTC().Add(10 * time.Minute)}
			if e = s.SubmitEvidence(ctx, proof); e != nil {
				return out, e
			}
			release.EvidenceIDs = append(release.EvidenceIDs, proof.ID)
		}
		if _, e = s.Release(ctx, release, profile.operationKey(line.ID)); e != nil {
			return out, e
		}
		out, _, e = s.readPayable(ctx, t.Payment, profile)
		return out, e
	}
	if out.State == "PENDING" && out.Intent != nil {
		intent, e := s.GetIntent(ctx, *out.Intent)
		if e != nil {
			return out, e
		}
		if intent.WalletID != w.WalletID || intent.AmountMinor != t.Amount || intent.Currency != "NGN" {
			return DeliveryBacking{}, fail("PAYABLE_QUOTE_MISMATCH")
		}
		out.Checkout = intent.CheckoutURL
	}
	return out, nil
}
