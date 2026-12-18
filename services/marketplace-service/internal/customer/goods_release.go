package customer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

// Only definitive evidence failures permit a new proof identity. Payment
// can reject a caller or its policy before reading the release journal.
func renewGoodsProof(err error, expired bool) bool {
	var remote *httpx.RemoteError
	if !expired || !errors.As(err, &remote) {
		return false
	}
	return remote.Status == 403 && remote.Code == "STALE_RELEASE_EVIDENCE" ||
		remote.Status == 404 && remote.Code == "FINANCIAL_RECORD_NOT_FOUND"
}

// Bind the inspection and physical goods to acceptance. Warranty status,
// notifications and carrier progress can change after the accepted handover.
func goodsProof(buyer, accepted ids.ID, terms string, order ids.ID, shipment domainkit.Shipment, line ids.ID, amount int64) (string, error) {
	shipment.Delivery = nil
	shipment.Warranty = nil
	shipment.ProofUntil = nil
	shipment.Released = false
	evidence, e := json.Marshal([]any{buyer, accepted, terms, order, shipment, line, amount})
	if e != nil {
		return "", e
	}
	return security.SHA256Hex(evidence), nil
}

func (s *svc) releaseGoods(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Shipment ids.ID `json:"shipment_id"`
		Amount   int64  `json:"amount_minor"`
		Consent  bool   `json:"authorize_release"`
	}
	var journal ids.ID
	pre := func(ctx context.Context) error {
		c, e := s.buyerCheckout(ctx, id)
		if e != nil {
			return e
		}
		if !input.Consent || input.Amount <= 0 || input.Shipment.ValidateV7() != nil || c.State != "PAID" || c.Quote == nil {
			return checkoutChanged()
		}
		if s.deps.Payment == nil || s.deps.Artisans == nil {
			return apperrors.Unavailable("Payment or seller unavailable.")
		}
		buyer := domainkit.ActorID(ctx)
		var t checkoutTerms
		var accepted, allocation, intent ids.ID
		e = s.rt.Pool.QueryRow(ctx, `SELECT a.id,a.snapshot,p.allocation_ref,p.intent_ref FROM commerce_acceptances a
 JOIN commerce_collections p ON p.quote_ref=a.id AND p.checkout_id=a.checkout_id WHERE a.checkout_id=$1 AND a.buyer_id=$2`, id, buyer).Scan(&accepted, &t, &allocation, &intent)
		if e != nil {
			return e
		}
		t.Acceptance = &accepted
		var group struct{ Data domainkit.OrderGroup }
		query := url.Values{"buyer_ref": {buyer.String()}, "checkout_ref": {id.String()}, "quote_digest": {c.Quote.Digest}}
		if e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "GET", Path: commitmentPath + c.Quote.ID.String() + "/orders", Query: query}, &group); e != nil {
			return httpx.ToAppError(e)
		}
		if !validOrderGroup(c, t, group.Data) {
			return checkoutChanged()
		}
		var order ids.ID
		var sale domainkit.SellerOrderLine
		var manifest domainkit.Shipment
		for _, o := range group.Data.Orders {
			for _, ship := range o.Shipments {
				if ship.ID != input.Shipment {
					continue
				}
				if !order.IsZero() || ship.State != "ACCEPTED" || ship.Inspected == nil || len(ship.Returns) > 0 || ship.SellerAmount != input.Amount ||
					(o.State != "COLLECTED" && o.State != "PARTIAL") {
					return checkoutChanged()
				}
				if ship.Warranty != nil {
					for _, claim := range ship.Warranty.Claims {
						if claim.State != "ACCEPTED" {
							return checkoutChanged()
						}
					}
				}
				order = o.ID
				manifest = ship
				for _, l := range o.Lines {
					if l.ID == ship.Line {
						sale = l
					}
				}
			}
		}
		for _, d := range sale.Disputes {
			if d.Line != sale.ID || d.Order != order || d.ID.ValidateV7() != nil || (d.State != "REJECTED" && d.State != "RESOLVED") ||
				d.State == "REJECTED" && (d.Decision != "REJECTED" || d.Decided == nil || d.Appealed != nil && d.AppealDecision != "UPHELD") ||
				d.State == "RESOLVED" && (d.Resolved == nil || (d.Decision != "UPHELD" && d.Decision != "PARTIALLY_UPHELD" && d.AppealDecision != "OVERTURNED")) {
				return checkoutChanged()
			}
		}
		if sale.Recall != "" || sale.ID.IsZero() || input.Amount > sale.Product.Amount-sale.Fee {
			return checkoutChanged()
		}
		var receipt struct {
			Quote       commercePaymentQuote `json:"quote"`
			Intent      ids.ID               `json:"intent_id"`
			State       string               `json:"collection_state"`
			Settlement  string               `json:"settlement_state"`
			Funded      bool                 `json:"funding_confirmed"`
			Reversed    int64                `json:"reversed_minor"`
			Allocations []struct {
				ID    ids.ID `json:"allocation_id"`
				Lines []struct {
					ID        ids.ID `json:"line_id"`
					Authority ids.ID `json:"authority_id"`
					Ref       string `json:"component_ref"`
					Kind      string `json:"kind"`
					Amount    int64  `json:"amount_minor"`
				} `json:"lines"`
			} `json:"allocations"`
		}
		if e = s.payment(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/locked-quotes/" + accepted.String() + "/receipt"}, &receipt); e != nil {
			return httpx.ToAppError(e)
		}
		if receipt.Quote.ID != accepted || receipt.Quote.Digest != t.Digest || receipt.Quote.Policy != t.Policy.ID || receipt.Intent != intent || receipt.State != "VERIFIED_SUCCESS" || receipt.Reversed != 0 || len(receipt.Allocations) != 1 || receipt.Allocations[0].ID != allocation {
			return checkoutChanged()
		}
		if !receipt.Funded || receipt.Settlement != "SETTLED" {
			return apperrors.Conflict("AWAITING_SETTLEMENT", "Wait for Payment to confirm settlement before releasing earnings.")
		}
		var line ids.ID
		for _, l := range receipt.Allocations[0].Lines {
			if l.Authority == order && l.Ref == sale.Product.Variant.String() && l.Kind == "BENEFICIARY" && l.Amount == sale.Product.Amount-sale.Fee {
				if !line.IsZero() {
					return checkoutChanged()
				}
				line = l.ID
			}
		}
		if line.IsZero() {
			return checkoutChanged()
		}
		digest, e := goodsProof(buyer, accepted, t.Digest, order, manifest, line, input.Amount)
		if e != nil {
			return e
		}
		// Preserve the original fingerprint of older in-flight proofs that
		// included the full shipment. Never relabel an already registered ID.
		legacy, e := json.Marshal([]any{buyer, accepted, t.Digest, order, manifest, line, input.Amount})
		if e != nil {
			return e
		}
		// Persist one proof identity across timeout retries. Payment locks the
		// operation by shipment even if two distinct browser commands arrive.
		var proof ids.ID
		var expires time.Time
		var previous *ids.ID
		e = s.rt.Pool.QueryRow(ctx, `INSERT INTO commerce_goods_releases AS r(shipment_id,checkout_id,line_ref,amount_minor,evidence_id,evidence_digest,expires_at)
 VALUES($1,$2,$3,$4,$5,$6,now()+interval '10 minutes')
 ON CONFLICT(shipment_id) DO UPDATE SET evidence_digest=r.evidence_digest
 WHERE r.checkout_id=excluded.checkout_id AND r.line_ref=excluded.line_ref AND r.amount_minor=excluded.amount_minor
 AND (r.evidence_digest IN (excluded.evidence_digest,$7) OR r.journal_ref IS NOT NULL)
 RETURNING evidence_id,expires_at,journal_ref,evidence_digest`, input.Shipment, id, line, input.Amount, ids.New(), digest, security.SHA256Hex(legacy)).Scan(&proof, &expires, &previous, &digest)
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
		if expires.After(s.rt.Now()) {
			body := map[string]any{"evidence_id": proof, "line_id": line, "condition": "ACCEPTANCE", "evidence_ref": digest, "evidence_version": input.Shipment.String(), "policy_version": t.Policy.Version, "expires_at": expires.UTC()}
			if e = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/release-evidence", IdempotencyKey: "accept-" + proof.String(), Body: body}, nil); e != nil {
				return httpx.ToAppError(e)
			}
		}
		var result struct {
			Journal ids.ID `json:"journal_id"`
		}
		e = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/allocation-releases", IdempotencyKey: "collect-" + input.Shipment.String(), Body: map[string]any{
			"line_id": line, "amount_minor": input.Amount, "policy_version": t.Policy.Version, "evidence_ids": []ids.ID{proof},
		}}, &result)
		if e != nil {
			if renewGoodsProof(e, !expires.After(s.rt.Now())) {
				// A completed release would have replayed its original journal first.
				_, renew := s.rt.Pool.Exec(ctx, `UPDATE commerce_goods_releases SET evidence_id=$3,expires_at=now()+interval '10 minutes' WHERE shipment_id=$1 AND evidence_id=$2 AND journal_ref IS NULL`, input.Shipment, proof, ids.New())
				if renew != nil {
					return renew
				}
			}
			return httpx.ToAppError(e)
		}
		if result.Journal.ValidateV7() != nil {
			return checkoutChanged()
		}
		journal = result.Journal
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.release", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		tag, e := tx.Exec(ctx, `UPDATE commerce_goods_releases SET journal_ref=$3 WHERE shipment_id=$1 AND checkout_id=$2 AND (journal_ref IS NULL OR journal_ref=$3)`, input.Shipment, id, journal)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, checkoutChanged()
		}
		return domainkit.Change{Body: map[string]any{"shipment_id": input.Shipment, "released_minor": input.Amount}, Audit: &audit.Event{Action: "commerce.earnings_released", TargetType: "commerce_checkout", TargetID: id}}, nil
	})
}
