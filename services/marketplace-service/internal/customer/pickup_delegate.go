package customer

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func (s *svc) pickupDelegate(revoke bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var in struct {
			domainkit.PickupAuthority
			Revoke *ids.ID `json:"revoke_id,omitempty"`
		}
		var out struct{ Data domainkit.PickupPermit }
		pre := func(ctx context.Context) error {
			c, err := s.buyerCheckout(ctx, id)
			if err != nil {
				return err
			}
			buyer := domainkit.ActorID(ctx)
			if c.State != "PAID" || c.Quote == nil || in.Shipment.ValidateV7() != nil || revoke != (in.Revoke != nil) {
				return checkoutChanged()
			}
			state := "ACTIVE"
			if revoke {
				if in.Revoke.ValidateV7() != nil || !in.Delegate.IsZero() {
					return checkoutChanged()
				}
				state = "REVOKED"
			} else {
				if in.Delegate.ValidateV7() != nil || buyer == in.Delegate {
					return checkoutChanged()
				}
				var active bool
				if err = s.rt.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM domain_accounts WHERE id=$1 AND status='ACTIVE')", in.Delegate).Scan(&active); err != nil {
					return err
				}
				if !active {
					return checkoutChanged()
				}
			}
			if s.deps.Artisans == nil {
				return apperrors.Unavailable("Collection unavailable.")
			}
			d := domainkit.PickupAuthorization{CommerceHoldRequest: domainkit.CommerceHoldRequest{Buyer: buyer, Checkout: id, Quote: c.Quote.ID, Digest: c.Quote.Digest}, PickupAuthority: in.PickupAuthority, Revoke: in.Revoke}
			req := httpx.Request{Method: "POST", Path: commitmentPath + "delegate", Body: d, IdempotencyKey: security.SHA256Hex([]byte(r.URL.Path + ":" + r.Header.Get("Idempotency-Key")))}
			if err = s.deps.Artisans.Do(ctx, req, &out); err != nil {
				return httpx.ToAppError(err)
			}
			v := out.Data
			if v.Shipment != in.Shipment || v.State != state || v.ID.ValidateV7() != nil || revoke && v.ID != *in.Revoke || !revoke && !v.Expires.After(s.rt.Now()) {
				return checkoutChanged()
			}
			return nil
		}
		s.rt.CommandWithPre(w, r, "commerce.delegate", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			return domainkit.Change{Body: out.Data, Audit: &audit.Event{Action: "commerce.delegate", TargetType: "pickup_permit", TargetID: out.Data.ID, Changes: map[string]any{"state": out.Data.State}}}, nil
		})
	}
}

func (s *svc) inspectDelegate(w http.ResponseWriter, r *http.Request) {
	permit, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input domainkit.PickupInspection
	var out struct {
		Data struct {
			Evidence string `json:"evidence_digest,omitempty"`
			Shipment ids.ID `json:"shipment_id"`
			State    string `json:"state"`
		}
	}
	pre := func(ctx context.Context) error {
		if input.Shipment.ValidateV7() != nil {
			return checkoutChanged()
		}
		evidence, e := s.inspectionEvidence(ctx, input, permit)
		if e != nil {
			return e
		}
		if s.deps.Artisans == nil {
			return apperrors.Unavailable("Collection unavailable.")
		}
		d := domainkit.DelegatedInspection{PickupInspection: input, Delegate: domainkit.ActorID(ctx), Permit: permit}
		req := httpx.Request{Method: "POST", Path: commitmentPath + "delegate-inspection", Body: d, IdempotencyKey: security.SHA256Hex([]byte(permit.String() + ":" + r.Header.Get("Idempotency-Key")))}
		if err := s.deps.Artisans.Do(ctx, req, &out); err != nil {
			return httpx.ToAppError(err)
		}
		if out.Data.Shipment != input.Shipment || out.Data.State != input.Outcome || out.Data.Evidence != evidence {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.delegate_inspection", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: out.Data, Audit: &audit.Event{Action: "commerce.delegate_inspected", TargetType: "pickup_permit", TargetID: permit}}, nil
	})
}
