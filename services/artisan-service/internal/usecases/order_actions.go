package usecases

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) submitOrders(w http.ResponseWriter, r *http.Request) {
	var in domainkit.SellerOrderRequest
	var quote domainkit.CommerceQuote
	var checks saleChecks
	pre := func(ctx context.Context) error {
		if !signedBuyer(ctx, in.Buyer) {
			return commitmentMissing()
		}
		if in.Acceptance.ValidateV7() != nil || in.Policy.ValidateV7() != nil || in.Version == "" || len(in.Terms) != 64 || !in.Expires.After(s.rt.Now()) {
			return staleSale()
		}
		err := s.rt.Pool.QueryRow(ctx, "SELECT snapshot"+boundQuote, in.Quote, in.Buyer, in.Checkout, in.Digest).Scan(&quote)
		if errors.Is(err, pgx.ErrNoRows) {
			return commitmentMissing()
		}
		if err != nil {
			return err
		}
		if in.Expires.After(quote.Expires) || len(in.Lines) != len(quote.Lines) {
			return staleSale()
		}
		for i, c := range in.Lines {
			line := quote.Lines[i]
			if c.Variant != line.Variant || c.Goods != line.Amount || c.Fee < 0 || c.Fee >= c.Goods || c.Tax < 0 || c.Tax > c.Goods {
				return staleSale()
			}
		}
		checks, err = s.verifySale(ctx, quote)
		return err
	}
	s.rt.CommandWithPre(w, r, "commerce.orders", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		plan, err := checkoutPickup(ctx, tx, domainkit.PickupRequest{CommerceHoldRequest: in.CommerceHoldRequest})
		if err != nil {
			return domainkit.Change{}, err
		}
		if !plan.Addresses.Same(in.Addresses) {
			return domainkit.Change{}, staleSale()
		}
		group, err := orderGroup(ctx, tx, plan.Hold)
		if err != nil {
			return domainkit.Change{}, err
		}
		if len(group.Orders) != 0 {
			if group.Acceptance != in.Acceptance || group.Terms != in.Terms {
				return domainkit.Change{}, staleSale()
			}
			return domainkit.Change{Body: group}, nil
		}
		if err = verifyHeldSale(ctx, tx, quote, plan.Hold, checks, in.Expires); err != nil {
			return domainkit.Change{}, err
		}
		seller := map[ids.ID]ids.ID{}
		for _, scope := range checks.scopes {
			seller[scope.Product] = scope.Workspace
		}
		origins := map[ids.ID]ids.ID{}
		for _, line := range quote.Lines {
			origins[line.Variant] = seller[line.Product]
		}
		pickups := map[ids.ID][]domainkit.PickupGroup{}
		for _, g := range plan.Groups {
			if g.Selected == nil || len(g.Options) != 1 || len(g.Items) == 0 {
				return domainkit.Change{}, staleSale()
			}
			workspace := origins[g.Items[0].Variant]
			for _, item := range g.Items {
				if origins[item.Variant] != workspace {
					return domainkit.Change{}, staleSale()
				}
			}
			pickups[workspace] = append(pickups[workspace], g)
		}
		orders := map[ids.ID]ids.ID{}
		for i, line := range quote.Lines {
			workspace := seller[line.Product]
			if len(pickups[workspace]) == 0 {
				return domainkit.Change{}, staleSale()
			}
			id, ok := orders[workspace]
			if !ok {
				id = ids.New()
				orders[workspace] = id
				_, err = tx.Exec(ctx, `INSERT INTO vendor_seller_orders(id,hold_id,workspace_id,acceptance_ref,terms_digest,policy_ref,policy_version,pickup,expires_at,state)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'AWAITING_SELLER')`, id, plan.Hold, workspace, in.Acceptance, in.Terms, in.Policy, in.Version, pickups[workspace], in.Expires)
				if err != nil {
					return domainkit.Change{}, err
				}

			}
			_, err = tx.Exec(ctx, `INSERT INTO vendor_order_lines(id,order_id,sku_id,snapshot,tax_minor,fee_minor) VALUES($1,$2,$3,$4,$5,$6)`, ids.New(), id, line.Variant, line, in.Lines[i].Tax, in.Lines[i].Fee)
			if err != nil {
				return domainkit.Change{}, err
			}
		}
		for _, order := range orders {
			if err = s.orderEvent(ctx, tx, order, in.Checkout, "AWAITING_SELLER", 1); err != nil {
				return domainkit.Change{}, err
			}
		}
		if quote.Visit != nil {
			l := in.Labour
			if l == nil || l.Booking != quote.Visit.Booking || l.Amount != quote.Visit.Terms.Service.Rate || l.Tax < 0 || l.Tax > l.Amount || l.Fee < 0 || l.Fee >= l.Amount || len(orders) != 1 {
				return domainkit.Change{}, mixedChanged()
			}
			tag, e := tx.Exec(ctx, `UPDATE provider_mixed_checkouts SET order_id=$2,labour_tax_minor=$3,labour_fee_minor=$4 WHERE hold_id=$1 AND booking_id=$5 AND labour_minor=$6`, plan.Hold, orders[checks.scopes[0].Workspace], l.Tax, l.Fee, l.Booking, l.Amount)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, mixedChanged()
			}
		} else if in.Labour != nil {
			return domainkit.Change{}, mixedChanged()
		}
		group, err = orderGroup(ctx, tx, plan.Hold)
		return domainkit.Change{Body: group, Audit: &audit.Event{Action: "commerce.orders.requested", TargetType: "commerce_hold", TargetID: plan.Hold}}, err
	})
}

const ownedOrder = ` FROM vendor_seller_orders o JOIN provider_workspace_memberships m ON m.workspace_id=o.workspace_id
 JOIN vendor_checkout_holds h ON h.id=o.hold_id JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 WHERE o.id=$1 AND m.account_id=$2 AND m.membership='OWNER'`

func (s *svc) decideOrder(cancel bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var input struct {
			Version int64 `json:"version"`
		}
		var q domainkit.CommerceQuote
		var checks saleChecks
		action := "confirm"
		if cancel {
			action = "cancel"
		}
		pre := func(ctx context.Context) error {
			if cancel {
				return nil
			}
			e := s.rt.Pool.QueryRow(ctx, "SELECT q.snapshot"+ownedOrder, id, domainkit.ActorID(ctx)).Scan(&q)
			if errors.Is(e, pgx.ErrNoRows) {
				return missingOrder()
			}
			if e != nil {
				return e
			}
			checks, e = s.verifySale(ctx, q)
			return e
		}
		s.rt.CommandWithPre(w, r, "seller.order."+action, &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			var hold domainkit.CommerceHold
			var checkout ids.ID
			var state string
			var version int64
			var expiry time.Time
			actor := domainkit.ActorID(ctx)
			// The hold lock serializes every decision for the same checkout.
			e := tx.QueryRow(ctx, "SELECT h.id,h.state,h.quote_id,q.expires_at,q.checkout_ref"+ownedOrder+" FOR UPDATE OF h", id, actor).Scan(&hold.ID, &hold.State, &hold.Quote, &hold.Expires, &checkout)
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, missingOrder()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			e = tx.QueryRow(ctx, "SELECT state,version,expires_at FROM vendor_seller_orders WHERE id=$1 FOR UPDATE", id).Scan(&state, &version, &expiry)
			if e != nil {
				return domainkit.Change{}, e
			}
			if version != input.Version || hold.State != "HELD" || state != "AWAITING_SELLER" || !expiry.After(s.rt.Now()) {
				return domainkit.Change{}, apperrors.Conflict("ORDER_CHANGED", "Refresh the order before responding.")
			}
			if cancel {
				hold.State = "CANCELLED"
				if e = closeCommitment(ctx, tx, hold.ID, hold.State); e != nil {
					return domainkit.Change{}, e
				}
				e = s.emitCommitment(ctx, tx, checkout, hold)
				state = hold.State
			} else {
				if e = verifyHeldSale(ctx, tx, q, hold.ID, checks, expiry); e != nil {
					return domainkit.Change{}, e
				}
				state = "AWAITING_PAYMENT"
				_, e = tx.Exec(ctx, "UPDATE vendor_seller_orders SET state=$2,version=version+1,decided_by=$3 WHERE id=$1", id, state, actor)
				if e == nil {
					e = s.orderEvent(ctx, tx, id, checkout, state, version+1)
				}
			}
			return domainkit.Change{Body: map[string]any{"id": id, "version": version + 1, "state": state}, Audit: &audit.Event{Action: "seller.order." + action, TargetType: "seller_order", TargetID: id}}, e
		})
	}
}
