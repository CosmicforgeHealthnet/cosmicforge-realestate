package usecases

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func sourceCaller(ctx context.Context, source string) bool {
	p, e := domainkit.RequireCaller(ctx, platform.IndividualOwnerService, platform.BusinessOperationsService)
	return e == nil && (source == "OWNER" && p.Service == platform.IndividualOwnerService || source == "BUSINESS" && p.Service == platform.BusinessOperationsService)
}

func (s *svc) sourceSupplyStatus(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	var org *ids.ID
	source := "OWNER"
	if x := r.URL.Query().Get("organisation_id"); x != "" {
		v, err := ids.ParseV7(x)
		if err != nil {
			domainkit.Fail(w, r, staleManaged())
			return
		}
		org = &v
		source = "BUSINESS"
	}
	if e != nil || !sourceCaller(r.Context(), source) {
		domainkit.Fail(w, r, staleManaged())
		return
	}
	var out domainkit.SupplyStatus
	e = s.rt.Pool.QueryRow(r.Context(), `SELECT s.id,s.command_id,s.digest,`+managedStatus+`,coalesce(j.version,b.version,s.version),
 coalesce((s.snapshot->>'warranty_days')::integer,0),j.booking_id,CASE WHEN h.state='HELD' THEN h.qty::text ELSE '' END,
 (SELECT q.terms FROM artisan_job_quotes q WHERE q.request_id=j.id ORDER BY q.revision DESC LIMIT 1),
 (SELECT jsonb_agg(jsonb_build_object('id',d.id,'digest',d.digest,'quantity',d.qty::text,'reference',d.reference,'dispatched_at',d.dispatched_at,
 'decision',d.decision,'decided_at',d.decided_at,'reason',d.reason) ORDER BY d.version DESC) FROM managed_supply_deliveries d WHERE d.request_id=s.id), coalesce((SELECT invoice FROM managed_supply_invoices WHERE request_id=s.id),(SELECT invoice FROM managed_rental_invoices WHERE request_id=s.id)),`+supplyClaimHistory+`,`+latestManagedDelivery+`
 `+managedStates+` WHERE s.command_id=$1 AND s.mandate_source=$2 AND s.organisation_id IS NOT DISTINCT FROM $3::uuid`, id, source, org).Scan(&out.ID, &out.Command, &out.Digest, &out.State, &out.Version, &out.WarrantyDays, &out.Booking, &out.Remaining, &out.Quote, &out.Deliveries, &out.Invoice, &out.Claim, &out.Delivery)
	if e != nil {
		domainkit.Fail(w, r, managedError(e))
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, out)
}

// The request supplies a reference only. Re-read the current grant and
// compare its original source digest before dispatch or buyer decisions.
func (s *svc) liveSupply(ctx context.Context, id, seller ids.ID) (domainkit.ManagedGrant, error) {
	var in domainkit.ManagedDispatch
	var digest string
	var sellerRef *ids.ID
	if !seller.IsZero() {
		sellerRef = &seller
	}
	e := s.rt.Pool.QueryRow(ctx, `SELECT command_id,mandate_source,organisation_id,digest FROM managed_supply_requests s
 WHERE id=$1 AND ($2::uuid IS NULL OR EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=s.workspace_id AND m.account_id=$2 AND m.membership='OWNER'))`, id, sellerRef).Scan(&in.Command, &in.Source, &in.Organisation, &digest)
	if e != nil {
		return domainkit.ManagedGrant{}, managedError(e)
	}
	if seller.IsZero() && !sourceCaller(ctx, in.Source) {
		return domainkit.ManagedGrant{}, staleManaged()
	}
	g, e := s.managedGrant(ctx, in)
	if e != nil {
		return g, e
	}
	if g.Digest != digest || sellerRef != nil && g.Decision != nil {
		return g, staleManaged()
	}
	return g, nil
}

var shipmentReference = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_./-]{3,79}$")

func (s *svc) dispatchSupply(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in struct {
		Version   int64  `json:"version"`
		Quantity  string `json:"quantity"`
		Reference string `json:"reference"`
	}
	var g domainkit.ManagedGrant
	var checks saleChecks
	var q domainkit.CommerceQuote
	seller := domainkit.ActorID(r.Context())
	pre := func(ctx context.Context) error {
		var e error
		g, e = s.liveSupply(ctx, id, seller)
		if e != nil {
			return e
		}
		t := g.Terms
		if g.Action != domainkit.ManagedPurchase || !domainkit.ValidStockQuantity(in.Quantity, t.Unit) || !shipmentReference.MatchString(in.Reference) {
			return staleManaged()
		}
		q = domainkit.CommerceQuote{Expires: t.Deadline, Lines: []domainkit.QuotedLine{{CommerceLine: domainkit.CommerceLine{Product: t.Listing, Revision: t.Revision, Variant: *t.Variant, Quantity: t.Quantity, Unit: t.Unit}}}}
		checks, e = s.verifySale(ctx, q)
		return e
	}
	s.rt.CommandWithPre(w, r, "managed-supply.dispatch", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := checks.lock(ctx, tx, q); e != nil {
			return domainkit.Change{}, e
		}
		var hold ids.ID
		e := tx.QueryRow(ctx, `UPDATE managed_supply_requests s SET version=version+1,state='DISPATCHED'
 WHERE s.id=$1 AND s.version=$2 AND s.state='RESERVED' AND s.command_id=$3 AND s.digest=$4 AND $5::timestamptz>clock_timestamp()
 AND EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=s.workspace_id AND m.membership='OWNER' AND m.account_id=$6 FOR SHARE)
 RETURNING reservation_id`, id, in.Version, g.Command, g.Digest, checks.validUntil, seller).Scan(&hold)
		if e != nil {
			return domainkit.Change{}, managedError(e)
		}
		delivery := ids.New()
		raw, _ := json.Marshal([]any{delivery, id, g.Digest, in.Version, in.Quantity, in.Reference})
		_, e = tx.Exec(ctx, `INSERT INTO managed_supply_deliveries(id,request_id,seller_id,version,qty,reference,digest) VALUES($1,$2,$3,$4,$5::text::numeric,$6,$7)`, delivery, id, seller, in.Version+1, in.Quantity, in.Reference, security.SHA256Hex(raw))
		if e != nil {
			return domainkit.Change{}, e
		}
		tag, e := tx.Exec(ctx, `WITH handed AS (UPDATE vendor_stock_reservations SET state=CASE WHEN qty=$2::text::numeric THEN 'COLLECTED' ELSE 'HELD' END,
 qty=CASE WHEN qty=$2::text::numeric THEN $3::text::numeric ELSE qty-$2::text::numeric END
 WHERE id=$1 AND state='HELD' AND expires_at>clock_timestamp() AND qty>=$2::text::numeric RETURNING id,lot_id),
 physical AS (UPDATE vendor_stock_lots l SET on_hand=l.on_hand-$2::text::numeric,version=l.version+1 FROM handed h
 WHERE l.id=h.lot_id AND l.on_hand>=$2::text::numeric AND (l.expires_at IS NULL OR l.expires_at>clock_timestamp()) RETURNING l.id)
 INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,actor_id,delivery_id)
 SELECT $4,id,$1,'HANDOVER',$2::text::numeric,$5,$6 FROM physical`, hold, in.Quantity, g.Terms.Quantity, ids.New(), seller, delivery)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, staleManaged()
		}
		return s.supplyChange(ctx, tx, id, g.Command, in.Version+1, "DISPATCHED")
	})
}
func (s *svc) supplyChange(ctx context.Context, tx pgx.Tx, id, command ids.ID, version int64, state string) (domainkit.Change, error) {
	e := s.emit(ctx, tx, "artisan.managed_supply.changed.v1", "managed_supply", id, map[string]any{"id": id, "command_id": command, "version": version, "state": state})
	return domainkit.Change{Body: map[string]any{"id": id, "state": state, "version": version}, Audit: &audit.Event{Action: "managed_supply.updated", TargetType: "managed_supply", TargetID: id}}, e
}

func (s *svc) sourceSupplyDecision(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var funding managedRentalFunding
	var in domainkit.SupplyDecision
	var g domainkit.ManagedGrant
	pre := func(ctx context.Context) error {
		var e error
		g, e = s.liveSupply(ctx, id, ids.ID{})
		if e != nil {
			return e
		}
		if g.Decision == nil || *g.Decision != in || in.ID.ValidateV7() != nil {
			return staleManaged()
		}
		if g.Action == domainkit.ManagedRental && in.Action != "CANCEL" {
			return s.prepareRentalDecision(ctx, id, g, &funding)
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "managed-supply.decide", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if g.Action == domainkit.ManagedRental && in.Action != "CANCEL" {
			return s.applyRentalDecision(ctx, tx, id, g, funding)
		}
		var state string
		var hold *ids.ID
		var dispatch domainkit.ManagedDispatch
		e := tx.QueryRow(ctx, `SELECT state,reservation_id,mandate_source,organisation_id FROM managed_supply_requests WHERE id=$1 AND command_id=$2 AND version=$3 AND digest=$4 FOR UPDATE`, id, g.Command, in.Version, g.Digest).Scan(&state, &hold, &dispatch.Source, &dispatch.Organisation)
		if e != nil {
			return domainkit.Change{}, managedError(e)
		}
		switch in.Action {
		case "CANCEL":
			if state != "RESERVED" || g.Digest != in.Digest {
				return domainkit.Change{}, staleManaged()
			}
			var rec managedRecord
			g.Terms.Revision = in.Version
			g.Terms.Original = &g.Command
			if e := s.managedReturn(ctx, tx, &rec, g, dispatch); e != nil {
				return domainkit.Change{}, managedError(e)
			}
			return domainkit.Change{Body: map[string]any{"state": "CANCELLED", "version": in.Version + 1}, Audit: &audit.Event{Action: "managed_supply.cancelled", TargetType: "managed_supply", TargetID: id}}, nil
		case "ACCEPT", "DISPUTE":
			if g.Action == domainkit.ManagedReturn && g.Terms.Claim != "" {
				return s.advanceSupplyClaim(ctx, tx, id, claimStep{Version: in.Version, Digest: in.Digest, Reason: in.Reason, Action: in.Action}, &in.ID)
			}
			if state != "DISPATCHED" || hold == nil || in.Action == "DISPUTE" && !jobText(in.Reason) {
				return domainkit.Change{}, staleManaged()
			}
			tag, e := tx.Exec(ctx, `UPDATE managed_supply_deliveries SET decision=$2,decision_id=$3,decided_at=clock_timestamp(),reason=$4
 WHERE request_id=$1 AND digest=$5 AND version=$6 AND decision IS NULL`, id, in.Action, in.ID, in.Reason, in.Digest, in.Version)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, staleManaged()
			}
			if e = tx.QueryRow(ctx, `SELECT CASE WHEN state='COLLECTED' THEN 'ACCEPTED' ELSE 'RESERVED' END FROM vendor_stock_reservations WHERE id=$1`, *hold).Scan(&state); e != nil {
				return domainkit.Change{}, e
			}
			if in.Action == "DISPUTE" {
				state = "DISPUTED"
			}
		default:
			return domainkit.Change{}, staleManaged()
		}
		_, e = tx.Exec(ctx, "UPDATE managed_supply_requests SET version=version+1,state=$2 WHERE id=$1", id, state)
		if e != nil {
			return domainkit.Change{}, e
		}
		return s.supplyChange(ctx, tx, id, g.Command, in.Version+1, state)
	})
}
