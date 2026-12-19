package customer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

type installationRelease struct {
	Booking ids.ID `json:"booking_id"`
	Report  string `json:"report_digest"`
	Amount  int64  `json:"amount_minor"`
	Consent bool   `json:"authorize_release"`
}

type installationReceipt struct {
	Quote       commercePaymentQuote `json:"quote"`
	Intent      ids.ID               `json:"intent_id"`
	State       string               `json:"collection_state"`
	Settlement  string               `json:"settlement_state"`
	Funded      bool                 `json:"funding_confirmed"`
	Reversed    int64                `json:"reversed_minor"`
	Pending     int64                `json:"refund_pending_minor"`
	Allocations []struct {
		ID     ids.ID `json:"allocation_id"`
		Intent ids.ID `json:"intent_id"`
		Quote  ids.ID `json:"quote_id"`
		Policy ids.ID `json:"policy_id"`
		Lines  []struct {
			ID        ids.ID `json:"line_id"`
			Authority ids.ID `json:"authority_id"`
			Ref       string `json:"component_ref"`
			Kind      string `json:"kind"`
			Amount    int64  `json:"amount_minor"`
			Released  int64  `json:"released_minor"`
			State     string `json:"state"`
		} `json:"lines"`
	} `json:"allocations"`
}

// Only the beneficiary component of the accepted visit is eligible. A
// refund on a separate goods line neither authorizes nor consumes labour.
func (r installationReceipt) beneficiary(c commerceCheckout, t checkoutTerms, buyer, accepted, intent, allocation ids.ID) (ids.ID, error) {
	q := r.Quote
	if q.ID != accepted || q.Digest != t.Digest || q.Agreement != c.Quote.ID.String() || q.AgreementVersion != c.Quote.Digest ||
		q.Party != "marketplace:"+buyer.String() || q.Business != "commerce:"+c.ID.String() || q.Policy != t.Policy.ID || q.Amount != t.Amount || q.Currency != "NGN" || r.Intent != intent || r.State != "VERIFIED_SUCCESS" || r.Reversed != 0 || r.Pending != 0 || len(r.Allocations) != 1 {
		return ids.Nil, checkoutChanged()
	}
	if !r.Funded || r.Settlement != "SETTLED" {
		return ids.Nil, apperrors.Conflict("AWAITING_SETTLEMENT", "Wait for Payment to confirm settlement before releasing earnings.")
	}
	a := r.Allocations[0]
	if a.ID != allocation || a.Intent != intent || a.Quote != accepted || a.Policy != t.Policy.ID {
		return ids.Nil, checkoutChanged()
	}
	work := t.Labour
	ref := "labour-" + work.Booking.String()
	seen := false
	for _, l := range q.Lines {
		if l.Kind != "LABOUR" {
			continue
		}
		if seen || l.Ref != ref || l.Authority == nil || *l.Authority != work.Booking || l.Amount != work.Amount || l.Fee != work.Fee {
			return ids.Nil, checkoutChanged()
		}
		seen = true
	}
	var line ids.ID
	for _, l := range a.Lines {
		if l.Kind != "BENEFICIARY" || l.Ref != ref {
			continue
		}
		if !seen || !line.IsZero() || l.ID.ValidateV7() != nil || l.Authority != work.Booking || l.Amount != work.Amount-work.Fee ||
			!((l.Released == 0 && (l.State == "PROTECTED" || l.State == "RELEASE_ELIGIBLE")) || l.Released == l.Amount) {
			return ids.Nil, checkoutChanged()
		}
		line = l.ID
	}
	if line.IsZero() {
		return ids.Nil, checkoutChanged()
	}
	return line, nil
}

func (s *svc) releaseInstallation(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input installationRelease
	var journal ids.ID
	pre := func(ctx context.Context) error {
		c, e := s.buyerCheckout(ctx, id)
		if e != nil {
			return e
		}
		if !input.Consent || input.Amount <= 0 || input.Booking.ValidateV7() != nil || len(input.Report) != 64 || c.State != "PAID" || c.Quote == nil || c.Quote.Visit == nil || c.Quote.Visit.Booking != input.Booking {
			return checkoutChanged()
		}
		if s.deps.Payment == nil || s.deps.Artisans == nil {
			return apperrors.Unavailable("Payment or installer unavailable.")
		}
		var accepted, intent, allocation ids.ID
		var terms checkoutTerms
		buyer := domainkit.ActorID(ctx)
		e = s.rt.Pool.QueryRow(ctx, `SELECT a.id,a.snapshot,p.intent_ref,p.allocation_ref FROM commerce_acceptances a
 JOIN commerce_collections p ON p.quote_ref=a.id AND p.checkout_id=a.checkout_id
 WHERE a.checkout_id=$1 AND a.buyer_id=$2`, id, buyer).Scan(&accepted, &terms, &intent, &allocation)
		if e != nil {
			return e
		}
		l := terms.Labour
		if terms.Policy.Key != "MIXED_GOODS_SERVICES" || terms.QuoteDigest != c.Quote.Digest || l == nil || l.Booking != input.Booking || l.Amount-l.Fee != input.Amount {
			return checkoutChanged()
		}
		var result struct {
			Data struct {
				ID         ids.ID `json:"id"`
				Booking    ids.ID `json:"booking_id"`
				Allocation ids.ID `json:"allocation_id"`
				Report     string `json:"accepted_report_digest"`
				State      string `json:"booking_state"`
				Visit      string `json:"visit_state"`
				Payment    string `json:"payment_state"`
				Amount     int64  `json:"labour_minor"`
				Fee        int64  `json:"labour_fee_minor"`
				Tax        int64  `json:"labour_tax_minor"`
			}
		}
		if e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "GET", Path: mixedBase + "transactions/" + id.String()}, &result); e != nil {
			return httpx.ToAppError(e)
		}
		d := result.Data
		if d.ID != id || d.Booking != input.Booking || d.Allocation != allocation || d.State != "CONFIRMED" || d.Visit != "COMPLETED" || d.Payment != "VERIFIED_SUCCESS" || d.Report != input.Report || d.Amount != l.Amount || d.Fee != l.Fee || d.Tax != l.Tax {
			return checkoutChanged()
		}
		var receipt installationReceipt
		if e = s.payment(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/locked-quotes/" + accepted.String() + "/receipt"}, &receipt); e != nil {
			return httpx.ToAppError(e)
		}
		line, e := receipt.beneficiary(c, terms, buyer, accepted, intent, allocation)
		if e != nil {
			return e
		}
		raw, e := json.Marshal([]any{buyer, id, accepted, terms.Digest, input.Booking, input.Report, line, input.Amount})
		if e != nil {
			return e
		}
		digest := security.SHA256Hex(raw)
		var proof ids.ID
		var previous *ids.ID
		var expires time.Time
		var registered bool
		e = s.rt.Pool.QueryRow(ctx, `INSERT INTO commerce_installation_releases AS r(booking_id,checkout_id,line_ref,amount_minor,evidence_id,evidence_digest,expires_at)
 VALUES($1,$2,$3,$4,$5,$6,now()+interval '10 minutes')
 ON CONFLICT(booking_id) DO UPDATE SET
 evidence_id=CASE WHEN NOT r.evidence_registered AND r.expires_at<=now() THEN excluded.evidence_id ELSE r.evidence_id END,
 expires_at=CASE WHEN NOT r.evidence_registered AND r.expires_at<=now() THEN excluded.expires_at ELSE r.expires_at END
 WHERE r.checkout_id=excluded.checkout_id AND r.line_ref=excluded.line_ref AND r.evidence_digest=excluded.evidence_digest
 RETURNING evidence_id,expires_at,journal_ref,evidence_registered`, input.Booking, id, line, input.Amount, ids.New(), digest).Scan(&proof, &expires, &previous, &registered)
		if errors.Is(e, pgx.ErrNoRows) {
			return checkoutChanged()
		}
		if e != nil {
			return e
		}
		if previous != nil {
			journal = *previous
			return nil
		}
		if !registered {
			body := map[string]any{"evidence_id": proof, "line_id": line, "condition": "ACCEPTANCE", "evidence_ref": digest, "evidence_version": input.Report, "policy_version": terms.Policy.Version, "expires_at": expires.UTC()}
			if e = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/release-evidence", IdempotencyKey: "install-accept-" + proof.String(), Body: body}, nil); e != nil {
				return httpx.ToAppError(e)
			}
			// Claim this evidence before calling release. If registration timed
			// out, replacement after expiry is safe because no release could
			// have been submitted without first durably marking this ID.
			tag, e := s.rt.Pool.Exec(ctx, "UPDATE commerce_installation_releases SET evidence_registered=true WHERE booking_id=$1 AND evidence_id=$2", input.Booking, proof)
			if e != nil {
				return e
			}
			if tag.RowsAffected() != 1 {
				return checkoutChanged()
			}
		}
		var release struct {
			Journal ids.ID `json:"journal_id"`
		}
		e = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/allocation-releases", IdempotencyKey: "installation-" + input.Booking.String(), Body: map[string]any{"line_id": line, "amount_minor": input.Amount, "policy_version": terms.Policy.Version, "evidence_ids": []ids.ID{proof}}}, &release)
		if e != nil {
			var remote *httpx.RemoteError
			if !expires.After(s.rt.Now()) && errors.As(e, &remote) && remote.Code == "STALE_RELEASE_EVIDENCE" {
				// Only renew after a definitive rejection. An ambiguous timeout must
				// replay the exact same evidence fingerprint at Payment.
				if _, e := s.rt.Pool.Exec(ctx, "UPDATE commerce_installation_releases SET evidence_id=$3,evidence_registered=false,expires_at=now()+interval '10 minutes' WHERE booking_id=$1 AND evidence_id=$2 AND journal_ref IS NULL", input.Booking, proof, ids.New()); e != nil {
					return e
				}
			}
			return httpx.ToAppError(e)
		}
		journal = release.Journal
		if journal.ValidateV7() != nil {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "combined.release", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		tag, e := tx.Exec(ctx, "UPDATE commerce_installation_releases SET journal_ref=$3 WHERE booking_id=$1 AND checkout_id=$2 AND evidence_registered AND (journal_ref IS NULL OR journal_ref=$3)", input.Booking, id, journal)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, checkoutChanged()
		}
		return domainkit.Change{Body: map[string]any{"booking_id": input.Booking, "released_minor": input.Amount}, Audit: &audit.Event{Action: "combined.installation_released", TargetType: "commerce_checkout", TargetID: id}}, nil
	})
}

func (s *svc) installationReview(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input domainkit.InstallationReview
	var reply struct {
		Data domainkit.InstallationDecision
	}
	pre := func(ctx context.Context) error {
		c, e := s.buyerCheckout(ctx, id)
		if e != nil {
			return e
		}
		if !input.Confirm || input.Amount <= 0 || input.Booking.ValidateV7() != nil || c.State != "PAID" || c.Quote == nil || c.Quote.Visit == nil || c.Quote.Visit.Booking != input.Booking {
			return checkoutChanged()
		}
		if s.deps.Artisans == nil {
			return apperrors.Unavailable("Installer unavailable.")
		}
		var terms checkoutTerms
		e = s.rt.Pool.QueryRow(ctx, `SELECT a.snapshot FROM commerce_acceptances a
 JOIN commerce_collections p ON p.quote_ref=a.id AND p.checkout_id=a.checkout_id
 WHERE a.checkout_id=$1 AND a.buyer_id=$2 AND p.allocation_ref IS NOT NULL`, id, domainkit.ActorID(ctx)).Scan(&terms)
		if e != nil {
			return e
		}
		l := terms.Labour
		if terms.Policy.Key != "MIXED_GOODS_SERVICES" || terms.QuoteDigest != c.Quote.Digest || l == nil || l.Booking != input.Booking || l.Amount+l.Tax != input.Amount {
			return checkoutChanged()
		}
		if e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: mixedBase + "transactions/" + id.String() + "/installation-review", Body: input, IdempotencyKey: "installation-review-" + id.String()}, &reply); e != nil {
			return httpx.ToAppError(e)
		}
		d := reply.Data
		if d.State != "PENDING_PAYMENT" || d.Return.ValidateV7() != nil || d.Checkout != id || d.Booking != input.Booking || d.Amount != input.Amount {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "combined.review_installation", &input, pre, func(context.Context, pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Status: 202, Body: reply.Data, Audit: &audit.Event{Action: "combined.review_installation", TargetType: "commerce_checkout", TargetID: id}}, nil
	})
}
