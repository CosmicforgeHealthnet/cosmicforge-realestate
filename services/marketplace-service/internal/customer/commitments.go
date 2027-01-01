package customer

import (
	"context"
	"errors"
	"net/url"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

const commitmentPath = "/internal/v1/vendor-artisan/commerce/commitments/"

const CommerceConsumer = "marketplace-commerce-holds"

var commerceEvents = []string{"artisan.commerce_hold.updated.v1"}

// CommerceHandler only schedules signed readback. A delayed or replayed
// notification cannot reopen a closed checkout or approve a reservation.
func CommerceHandler() domainkit.Handler {
	return domainkit.UpstreamHandler(platform.ArtisanService, commerceEvents, func(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
		var p struct {
			Checkout ids.ID    `json:"checkout_ref"`
			Quote    ids.ID    `json:"quote_id"`
			State    string    `json:"state"`
			Expires  time.Time `json:"expires_at"`
		}
		if e.AggregateType != "commerce_hold" || e.AggregateID.ValidateV7() != nil || e.DecodePayload(&p) != nil || p.Checkout.ValidateV7() != nil || p.Quote.ValidateV7() != nil || p.Expires.IsZero() || (p.State != "HELD" && p.State != "CANCELLED" && p.State != "EXPIRED" && p.State != "PAYMENT_PENDING" && p.State != "PAID") {
			return events.Permanent(errors.New("invalid commerce hold notification"))
		}
		_, err := tx.Exec(ctx, `UPDATE commerce_checkouts SET reconcile_at=least(reconcile_at,now()+interval '5 seconds')
   WHERE id=$1 AND quote->>'id'=$2 AND (hold_ref IS NULL OR hold_ref=$3)
   AND (pending_action IS NOT NULL OR (state='HELD' AND $4::text<>'HELD'))`, p.Checkout, p.Quote.String(), e.AggregateID, p.State)
		return err
	})
}

func checkoutChanged() error {
	return apperrors.Conflict("CHECKOUT_CHANGED", "Reload the checkout before continuing.")
}

// Persist intent before crossing the service boundary. Cancellation can
// supersede a pending hold, but a delayed hold cannot supersede cancellation.
func (s *svc) beginCommitment(ctx context.Context, c *commerceCheckout, action string) error {
	if s.deps.Artisans == nil {
		return apperrors.Unavailable("Vendor service unavailable.")
	}
	tag, err := s.rt.Pool.Exec(ctx, `UPDATE commerce_checkouts SET pending_action=$4,reconcile_at=now()+interval '30 seconds'
 WHERE id=$1 AND account_id=$2 AND version=$3 AND (pending_action IS NULL OR pending_action=$4 OR $4='cancel')`, c.ID, domainkit.ActorID(ctx), c.Version, action)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return checkoutChanged()
	}
	retry := c.Pending == action
	c.Pending = action
	if retry {
		found, err := s.lookupCommitment(ctx, c)
		if err != nil || found {
			return err
		}
	}
	return s.sendCommitment(ctx, c)
}

// settle sends a step that must happen once whatever key the customer's request
// has, so it has a name of its own. Its success is answered again for ever. An
// earlier refusal is not: a wrong discount code can be corrected and an installer
// can lose the approval later, so the step is then judged anew. A refused hold
// does not come here; it stays refused and the customer asks for a fresh quote.
func (s *svc) settle(ctx context.Context, step httpx.Request, out any) error {
	err := s.deps.Artisans.Do(ctx, step, out)
	var refused *httpx.RemoteError
	if !errors.As(err, &refused) || refused.Status >= 500 || !refused.Replayed && refused.Code != apperrors.CodeIdempotencyConflict {
		return err
	}
	again := requestcontext.From(ctx).IdempotencyKey
	if again == "" {
		again = ids.New().String()
	}
	step.IdempotencyKey = security.SHA256Hex([]byte(step.IdempotencyKey + ":" + again))
	return s.deps.Artisans.Do(ctx, step, out)
}

func (s *svc) sendCommitment(ctx context.Context, c *commerceCheckout) error {
	body := domainkit.CommerceHoldRequest{Buyer: domainkit.ActorID(ctx), Checkout: c.ID, Quote: c.Quote.ID, Digest: c.Quote.Digest}
	var out struct{ Data domainkit.CommerceHold }
	err := s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: commitmentPath + c.Pending, Body: body, IdempotencyKey: "commerce-" + c.Pending + ":" + c.ID.String()}, &out)
	if err == nil {
		return c.acceptCommitment(out.Data, s.rt.Now())
	}
	var remote *httpx.RemoteError
	if errors.As(err, &remote) && c.Pending == "hold" && (remote.Status == 400 || remote.Status == 403 || remote.Status == 404 || remote.Status == 422 || remote.Status == 409 && remote.Code != "IDEMPOTENCY_IN_PROGRESS") {
		// A definite rejection did not reserve any stock. Preserve the quote
		// for inspection and never clear a concurrent cancellation.
		_, e := s.rt.Pool.Exec(ctx, `UPDATE commerce_checkouts SET pending_action=NULL,reconcile_at=$3 WHERE id=$1 AND version=$2 AND pending_action='hold'`, c.ID, c.Version, c.Quote.Expires)
		if e != nil {
			return e
		}
	} else if found, e := s.lookupCommitment(ctx, c); e == nil && found {
		return nil
	}
	return httpx.ToAppError(err)
}

func (s *svc) lookupCommitment(ctx context.Context, c *commerceCheckout) (bool, error) {
	if s.deps.Artisans == nil {
		return false, apperrors.Unavailable("Vendor service unavailable.")
	}
	var out struct{ Data domainkit.CommerceHold }
	query := url.Values{"buyer_ref": {domainkit.ActorID(ctx).String()}, "checkout_ref": {c.ID.String()}, "quote_digest": {c.Quote.Digest}}
	err := s.deps.Artisans.Do(ctx, httpx.Request{Method: "GET", Path: commitmentPath + c.Quote.ID.String(), Query: query}, &out)
	if err != nil {
		var remote *httpx.RemoteError
		if errors.As(err, &remote) && remote.Status == 404 && remote.Code == "COMMITMENT_NOT_FOUND" && c.Hold == nil {
			return false, nil
		}
		return false, httpx.ToAppError(err)
	}
	if c.Pending == "cancel" && out.Data.State == "HELD" {
		return false, nil
	}
	return true, c.acceptCommitment(out.Data, s.rt.Now())
}

func (c *commerceCheckout) acceptCommitment(h domainkit.CommerceHold, now time.Time) error {
	if h.ID.ValidateV7() != nil || h.Quote != c.Quote.ID || !h.Expires.Equal(c.Quote.Expires.Truncate(time.Microsecond)) || c.Hold != nil && *c.Hold != h.ID {
		return apperrors.Unavailable("Vendor returned a mismatched stock reservation.")
	}
	switch h.State {
	case "HELD":
		if c.Pending == "cancel" {
			return apperrors.Unavailable("Cancellation is still pending.")
		}
		if !h.Expires.After(now) {
			h.State = "EXPIRED"
		}
	case "CANCELLED", "EXPIRED":
	default:
		return apperrors.Unavailable("Vendor could not confirm the reservation status.")
	}
	c.Hold = &h.ID
	c.State = h.State
	return nil
}

func saveCommerce(ctx context.Context, tx pgx.Tx, c commerceCheckout, action string) (domainkit.Change, error) {
	var next *time.Time
	if c.State == "QUOTED" || c.State == "HELD" {
		next = &c.Quote.Expires
	}
	tag, err := tx.Exec(ctx, `UPDATE commerce_checkouts SET state=$3,version=version+1,quote=$4,hold_ref=$6,pending_action=NULL,reconcile_at=$7
 WHERE id=$1 AND account_id=$2 AND version=$5 AND coalesce(pending_action,'')=$8`, c.ID, domainkit.ActorID(ctx), c.State, c.Quote, c.Version, c.Hold, next, c.Pending)
	if err != nil {
		return domainkit.Change{}, err
	}
	if tag.RowsAffected() != 1 {
		return domainkit.Change{}, checkoutChanged()
	}
	c.Version++
	c.Pending = ""
	return domainkit.Change{Body: c, Audit: &audit.Event{Action: "commerce." + action, TargetType: "commerce_checkout", TargetID: c.ID}}, nil
}

func (s *svc) recoverCommerce(ctx context.Context, c commerceCheckout, retry bool) error {
	before := c.State
	if c.Quote == nil {
		return checkoutChanged()
	}
	if !c.Quote.Expires.After(s.rt.Now()) && c.Pending == "" {
		c.State = "EXPIRED"
	} else {
		found, err := s.lookupCommitment(ctx, &c)
		if err != nil {
			return err
		}
		if !found {
			if !c.Quote.Expires.After(s.rt.Now()) {
				c.State = "EXPIRED"
			} else if retry && c.Pending != "" {
				if err = s.sendCommitment(ctx, &c); err != nil {
					return err
				}
			} else {
				return nil
			}
		}
	}
	if before == c.State {
		if retry && c.Pending == "" {
			_, err := s.rt.Pool.Exec(ctx, `UPDATE commerce_checkouts SET reconcile_at=$3
                WHERE id=$1 AND version=$2 AND pending_action IS NULL`, c.ID, c.Version, c.Quote.Expires)
			return err
		}
		return nil
	}
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		change, err := saveCommerce(ctx, tx, c, "reconcile")
		if err != nil {
			return err
		}
		return s.rt.Commit(ctx, tx, change)
	})
}

// A short lease distributes pending actions across workers without keeping
// database locks open during signed network calls.
func (s *svc) sweepCommerce(ctx context.Context) error {
	rows, err := s.rt.Pool.Query(ctx, `WITH due AS (SELECT id FROM commerce_checkouts WHERE reconcile_at<=now() ORDER BY reconcile_at,id LIMIT 50 FOR UPDATE SKIP LOCKED)
 UPDATE commerce_checkouts c SET reconcile_at=now()+interval '1 minute' FROM due WHERE c.id=due.id
 RETURNING c.id,c.account_id`)
	if err != nil {
		return err
	}
	type ref struct{ ID, Buyer ids.ID }
	due, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ref])
	if err != nil {
		return err
	}
	var errs []error
	for _, item := range due {
		call := requestcontext.WithRequestID(ctx, ids.New().String())
		call = requestcontext.WithActor(call, requestcontext.Actor{Domain: string(platform.DomainMarketplace), ID: item.Buyer})
		c, e := s.buyerCheckout(call, item.ID)
		if e == nil && c.State == "PAYMENT_PENDING" {
			_, e = s.advanceGoodsPayment(call, c)
		}
		if e == nil && (c.State == "HELD" || c.State == "QUOTED") {
			e = s.recoverCommerce(call, c, true)
		}
		if e != nil {
			errs = append(errs, e)
		}
	}
	return errors.Join(errs...)
}
