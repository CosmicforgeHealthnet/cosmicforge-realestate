package usecases

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

const supplyClaimHistory = `(SELECT jsonb_agg(c.event ORDER BY c.version) FROM managed_supply_claim_events c WHERE c.request_id=s.id)`
const latestManagedDelivery = `coalesce((SELECT d.digest FROM managed_supply_deliveries d WHERE d.request_id=s.id AND s.state='ACCEPTED' AND d.decision='ACCEPT' ORDER BY d.version DESC LIMIT 1),'')`

func prepareSupplyClaim(ctx context.Context, tx pgx.Tx, rec *managedRecord, g domainkit.ManagedGrant, in domainkit.ManagedDispatch) error {
	t, proof := g.Terms, g.Origin
	if proof == nil || t.Original == nil || proof.Assignment.ValidateV7() != nil || proof.Order.ValidateV7() != nil ||
		g.Assignment != g.Command && g.Assignment != proof.Assignment {
		return staleManaged()
	}
	var delivery ids.ID
	e := tx.QueryRow(ctx, `SELECT s.workspace_id,d.id FROM managed_supply_requests s
 JOIN LATERAL (SELECT id,digest,decision,decided_at FROM managed_supply_deliveries WHERE request_id=s.id ORDER BY version DESC LIMIT 1)d ON TRUE
 WHERE s.id=$1 AND s.command_id=$2 AND s.assignment_id=$3 AND s.digest=$4 AND s.mandate_source=$5 AND s.organisation_id IS NOT DISTINCT FROM $6::uuid
 AND s.action='SUPPLY_PURCHASE' AND s.snapshot->>'product_id'=$7 AND s.version=$8 AND s.state='ACCEPTED'
 AND d.decision='ACCEPT' AND d.digest=$9 AND d.decided_at+coalesce((s.snapshot->>(CASE $10::text WHEN 'RETURN' THEN 'return_window_days' ELSE 'warranty_days' END))::int,0)*interval '1 day'>clock_timestamp()
 FOR UPDATE OF s`, proof.Order, t.Original, proof.Assignment, proof.Digest, in.Source, in.Organisation, t.Listing.String(), t.Revision, t.Delivery, t.Claim).Scan(&rec.workspace, &delivery)
	if e != nil {
		return managedError(e)
	}
	rec.original = &proof.Order
	rec.claimDelivery = &delivery
	rec.State = "CLAIM_OPEN"
	rec.snapshot = map[string]any{"original_order_id": proof.Order, "listing_id": t.Listing, "claim_kind": t.Claim, "delivery_digest": t.Delivery, "reason": t.Scope}
	return nil
}

func recordClaimEvent(ctx context.Context, tx pgx.Tx, event domainkit.SupplyClaimEvent, delivery ids.ID, seller, approval *ids.ID) error {
	event.At = time.Now().UTC().Truncate(time.Microsecond)
	event.Digest = event.ComputeDigest()
	tag, e := tx.Exec(ctx, `INSERT INTO managed_supply_claim_events(request_id,version,delivery_id,seller_actor,source_action_id,event)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, event.Request, event.Version, delivery, seller, approval, event)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return staleManaged()
	}
	return nil
}

type claimStep struct {
	Action    string `json:"action"`
	Version   int64  `json:"version"`
	Digest    string `json:"digest"`
	Reason    string `json:"reason"`
	Reference string `json:"reference"`
}

func (s *svc) sellerSupplyClaim(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in claimStep
	s.rt.Command(w, r, "managed-supply.claim", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		in.Reference = strings.TrimSpace(in.Reference)
		if !shipmentReference.MatchString(in.Reference) || !jobText(in.Reason) {
			return domainkit.Change{}, staleManaged()
		}
		return s.advanceSupplyClaim(ctx, tx, id, in, nil)
	})
}

// A seller may authorize, decline, or record the physical remedy. Only the
// source can acknowledge or dispute that exact result. Neither side posts
// inventory, payment, refund or release entries from these decisions.
func (s *svc) advanceSupplyClaim(ctx context.Context, tx pgx.Tx, id ids.ID, in claimStep, decision *ids.ID) (domainkit.Change, error) {
	var workspace, command, delivery ids.ID
	var before domainkit.SupplyClaimEvent
	e := tx.QueryRow(ctx, `SELECT s.workspace_id,s.command_id,c.delivery_id,c.event FROM managed_supply_requests s
 JOIN managed_supply_claim_events c ON c.request_id=s.id AND c.version=s.version
 WHERE s.id=$1 AND s.action='SUPPLY_RETURN' AND s.version=$2 AND s.state=c.event->>'state' FOR UPDATE OF s`, id, in.Version).Scan(&workspace, &command, &delivery, &before)
	if e != nil {
		return domainkit.Change{}, managedError(e)
	}
	next := domainkit.ClaimTransition(before.State, before.Kind, in.Action)
	if next == "" || before.Digest != in.Digest || before.ComputeDigest() != before.Digest || before.Request != id || before.Version != in.Version ||
		(in.Action == "ACCEPT" || in.Action == "DISPUTE") != (decision != nil) || in.Action == "DISPUTE" && !jobText(in.Reason) {
		return domainkit.Change{}, staleManaged()
	}
	var seller *ids.ID
	if decision == nil {
		if e = procurementOwner(ctx, tx, workspace); e != nil {
			return domainkit.Change{}, e
		}
		actor := domainkit.ActorID(ctx)
		seller = &actor
	}
	change := domainkit.SupplyClaimEvent{Request: id, Version: in.Version + 1, Kind: before.Kind, Action: in.Action, State: next, Reason: in.Reason, Reference: in.Reference, Previous: in.Digest}
	if e = recordClaimEvent(ctx, tx, change, delivery, seller, decision); e != nil {
		return domainkit.Change{}, e
	}
	if _, e = tx.Exec(ctx, "UPDATE managed_supply_requests SET version=version+1,state=$2 WHERE id=$1", id, next); e != nil {
		return domainkit.Change{}, e
	}
	if before.Kind == "RETURN" && before.Action == "RECEIVED" && next == "CLAIM_CLOSED" && decision != nil {
		_, e = tx.Exec(ctx, `UPDATE managed_supply_returns SET reconcile_at=now(),state='PENDING_REVIEW',
 inspection=jsonb_build_object('receipt_digest',$2::text,'source_digest',c.event->>'digest','kind','PROPERTY_SUPPLY')
 FROM managed_supply_claim_events c WHERE return_id=$1 AND c.request_id=return_id AND c.version=$3 AND c.source_action_id=$4 AND state='AWAITING_RECEIPT'`, id, before.Digest, change.Version, *decision)
		if e != nil {
			return domainkit.Change{}, e
		}
	}
	return s.supplyChange(ctx, tx, id, command, change.Version, next)
}
