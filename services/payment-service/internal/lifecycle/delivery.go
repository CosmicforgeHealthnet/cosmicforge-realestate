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

type carrierApproval struct{}
type DeliveryCollection = domainkit.DeliveryCollection
type DeliveryBacking = domainkit.DeliveryBacking

func (s *Service) deliveryRead(ctx context.Context, id ids.ID) (DeliveryBacking, BookingBacking, error) {
	var out DeliveryBacking
	var b BookingBacking
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return out, b, e
	}
	defer tx.Rollback(ctx)
	q, e := s.directBacking(ctx, tx, id, "COMMERCE_DELIVERY", "FREIGHT", "PROOF_OF_DELIVERY", "DELIVERY_PAYMENT_NOT_FOUND", &b)
	if e != nil {
		return out, b, e
	}
	job, e := ids.ParseV7(q.AgreementRef)
	if e != nil || q.ID != id || q.PayerType != "VENDOR" || q.BusinessRef != "delivery:"+q.AgreementRef || q.LegalPartyRef != "artisan:"+b.Buyer.String() || q.Currency != "NGN" || q.ExpiresAt == nil || len(q.Components) == 0 {
		return out, b, fail("DELIVERY_QUOTE_MISMATCH")
	}
	delivery := q.Components[0]
	if delivery.Kind != "DELIVERY" || delivery.Beneficiary == nil || *delivery.Beneficiary != id || delivery.AmountMinor <= delivery.FeeMinor {
		return out, b, fail("DELIVERY_QUOTE_MISMATCH")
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

func (s *Service) DeliveryBacking(ctx context.Context, id ids.ID) (DeliveryBacking, error) {
	out, _, e := s.deliveryRead(ctx, id)
	return out, e
}

func (s *Service) deliveryQuote(ctx context.Context, t domainkit.DeliveryTerms, w core.Wallet, payer ids.ID) (Quote, Policy, error) {
	var q Quote
	p, e := s.Policy(ctx, t.Policy)
	if e != nil {
		return q, p, e
	}
	if p.Key != "COMMERCE_DELIVERY" || p.Product != "FREIGHT" || p.ContractType != "PROOF_OF_DELIVERY" || p.Version != t.Version || p.Currency != "NGN" || p.Jurisdiction != "NG" || p.HumanReview || !has(p.EvidenceServices, string(platform.ArtisanService)) || !has(p.Conditions, "DELIVERY") || !has(p.Conditions, "ACCEPTANCE") {
		return q, p, fail("DELIVERY_POLICY_REQUIRED")
	}
	var ok bool
	e = s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT FROM beneficiary_authorities a JOIN wallets w USING(wallet_id)
 JOIN identity_bindings b ON b.identity_id=w.identity_id AND b.domain=w.domain
 WHERE a.authority_id=$1 AND a.source_service=$2 AND a.snapshot->>'role'='SERVICE_COMPANY'
 AND a.wallet_id<>$3 AND b.account_id=$4 AND w.domain='artisan'
 AND a.snapshot->>'mandate_ref'=$5 AND a.business_ref=$6 AND NOT a.revoked AND a.expires_at>now())
 AND EXISTS(SELECT FROM allocation_lines l JOIN allocation_snapshots n USING(allocation_id)
 WHERE l.wallet_id=$3 AND l.authority_id=$7 AND l.snapshot->>'kind'='BENEFICIARY'
 AND NOT EXISTS(SELECT FROM allocation_snapshots newer WHERE newer.intent_id=n.intent_id AND newer.version>n.version))`, t.Payment, string(platform.ArtisanService), w.WalletID, t.Carrier, "freight:"+t.Digest(), "delivery:"+t.Job.String(), t.Order).Scan(&ok)
	if e != nil {
		return q, p, e
	}
	if !ok {
		return q, p, core.Fail(403, "DELIVERY_PARTIES_REQUIRED")
	}
	party := "artisan:" + payer.String()
	q = Quote{ID: t.Payment, Domain: "artisan", BusinessRef: "delivery:" + t.Job.String(), PayerWalletID: w.WalletID, PayerType: "VENDOR", PayerConsentRef: "freight:" + t.Digest(), LegalPartyRef: party, QuoteVersion: t.Digest(), AgreementRef: t.Job.String(), AgreementVersion: t.Agreement, PolicyID: p.ID, Currency: "NGN", Jurisdiction: "NG", Schedule: "ONE_TIME", AmountMinor: t.Amount, ExpiresAt: &t.Expires}
	q.Components = []Component{{Beneficiary: &t.Payment, FeeMinor: t.Fee, Kind: "DELIVERY", Ref: "DELIVERY", AmountMinor: t.Amount - t.Tax, PayerRef: party, Recurrence: "ONE_TIME", ServiceEvidenceRef: t.Proof.String()}}
	if t.Tax > 0 {
		q.Components = append(q.Components, Component{Ref: "DELIVERY-TAX", Kind: "TAX", TaxBaseRef: "DELIVERY", AmountMinor: t.Tax, PayerRef: party, Recurrence: "TAX"})
	}
	return q, p, nil
}

// CollectDelivery is a second, separately approved payment by the seller.
// No buyer intent, original goods authority or carrier callback can debit it.
func (s *Service) CollectDelivery(ctx context.Context, in DeliveryCollection) (DeliveryBacking, error) {
	var out DeliveryBacking
	t := in.Terms
	for _, id := range []ids.ID{t.Payment, t.Job, t.Order, t.Carrier, t.Proof, t.Policy, t.Invoice} {
		if id.ValidateV7() != nil {
			return out, fail("DELIVERY_TERMS_REQUIRED")
		}
	}
	if t.Invoice != t.Payment || len(t.Agreement) != 64 || in.Consent != t.Digest() || t.Amount <= 0 || t.Amount > 9000000000000000 || t.Tax < 0 || t.Tax >= t.Amount || t.Fee < 0 || t.Fee >= t.Amount-t.Tax {
		return out, fail("DELIVERY_TERMS_REQUIRED")
	}
	ctx, w, payer, e := s.ProviderScope(ctx, t.Order)
	if e != nil {
		return out, e
	}
	if w.State != "ACTIVE" || (w.Role != "VENDOR" && w.Role != "VENDOR_COMPANY") || payer == t.Carrier {
		return out, core.Fail(403, "SELLER_FREIGHT_AUTHORITY_REQUIRED")
	}
	q, p, e := s.deliveryQuote(ctx, t, w, payer)
	if e != nil {
		return out, e
	}
	if in.Action == "COLLECT" {
		ctx = context.WithValue(ctx, carrierApproval{}, t.Payment)
		key := "freight-" + t.Payment.String()
		if _, e = s.LockQuote(ctx, q, key); e != nil {
			return out, e
		}
		if _, e = s.CreateIntent(ctx, finance.IntentInput{LockedQuoteID: &t.Payment, WalletID: w.WalletID, AmountMinor: t.Amount, Currency: "NGN", Country: "NG", Category: p.Key, PolicyVersion: p.Version, EvidenceRef: in.Consent, Email: in.Email, RequiresCustody: p.RequiresCustody}, key); e != nil {
			return out, e
		}
	} else if in.Action != "CHECK" && in.Action != "RELEASE" {
		return out, fail("INVALID_DELIVERY_ACTION")
	}
	out, b, e := s.deliveryRead(ctx, t.Payment)
	if e != nil {
		return out, e
	}
	if out.Payer != payer || out.Terms != in.Consent || out.Job != t.Job || out.Amount != t.Amount || out.Tax != t.Tax || out.Fee != t.Fee {
		return DeliveryBacking{}, fail("DELIVERY_QUOTE_MISMATCH")
	}
	if b.State == "VERIFIED_SUCCESS" && out.Intent != nil && out.Allocation == nil && !b.Reversed && b.Refunded == 0 {
		_, e = s.Allocate(ctx, AllocationInput{IntentID: *out.Intent, Version: 1, Lines: []LineInput{{AuthorityID: t.Payment, ComponentRef: "DELIVERY", Kind: "BENEFICIARY", Currency: "NGN", AmountMinor: t.Amount - t.Tax - t.Fee}}})
		if e != nil {
			return out, e
		}
		out, b, e = s.deliveryRead(ctx, t.Payment)
		if e != nil {
			return out, e
		}
	}
	if in.Action == "RELEASE" && out.State != "RELEASED" {
		if out.State != "FUNDED" || len(b.Lines) != 1 || out.Released != 0 {
			return out, core.Fail(409, "DELIVERY_RELEASE_NOT_READY")
		}
		line := b.Lines[0]
		release := Release{LineID: line.ID, AmountMinor: line.Amount, PolicyVersion: t.Version}
		for _, condition := range b.Conditions {
			ref := t.Proof.String()
			if condition == "ACCEPTANCE" {
				ref = t.Invoice.String()
			}
			proof := Evidence{ID: ids.New(), Condition: condition, Reference: ref, LineID: line.ID, Version: t.Agreement, PolicyVersion: t.Version, ExpiresAt: time.Now().UTC().Add(10 * time.Minute)}
			if e = s.SubmitEvidence(ctx, proof); e != nil {
				return out, e
			}
			release.EvidenceIDs = append(release.EvidenceIDs, proof.ID)
		}
		if _, e = s.Release(ctx, release, "freight-"+line.ID.String()); e != nil {
			return out, e
		}
		return s.DeliveryBacking(ctx, t.Payment)
	}
	if out.State == "PENDING" && out.Intent != nil {
		intent, e := s.GetIntent(ctx, *out.Intent)
		if e != nil {
			return out, e
		}
		if intent.WalletID != w.WalletID || intent.AmountMinor != t.Amount || intent.Currency != "NGN" {
			return DeliveryBacking{}, fail("DELIVERY_QUOTE_MISMATCH")
		}
		out.Checkout = intent.CheckoutURL
	}
	return out, nil
}
