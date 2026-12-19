package usecases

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
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

func staleManaged() error {
	return apperrors.Conflict("SUPPLY_CHANGED", "Refresh the approved source command, listing, quote and availability.")
}
func managedError(e error) error {
	if errors.Is(e, pgx.ErrNoRows) {
		return staleManaged()
	}
	return e
}
func (s *svc) managedGrant(ctx context.Context, in domainkit.ManagedDispatch) (domainkit.ManagedGrant, error) {
	var grant domainkit.ManagedGrant
	if in.Command.ValidateV7() != nil {
		return grant, staleManaged()
	}
	path := "/managed-supply/" + in.Command.String()
	ctx = requestcontext.WithActor(ctx, requestcontext.Actor{})
	switch in.Source {
	case "OWNER":
		if in.Organisation != nil || s.rt.Owner == nil {
			return grant, apperrors.Unavailable("Owner authority unavailable.")
		}
		var env struct{ Data domainkit.ManagedGrant }
		if e := s.rt.Owner.Do(ctx, httpx.Request{Method: "GET", Path: domainkit.OwnerPrefix + path}, &env); e != nil {
			return grant, httpx.ToAppError(e)
		}
		grant = env.Data
	case "BUSINESS":
		if in.Organisation == nil || in.Organisation.ValidateV7() != nil {
			return grant, staleManaged()
		}
		if e := s.rt.CallBusiness(ctx, *in.Organisation, "GET", path, "", nil, &grant); e != nil {
			return grant, e
		}
	default:
		return grant, staleManaged()
	}
	raw, _ := json.Marshal(grant.Terms)
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil {
		return grant, staleManaged()
	}
	now := s.rt.Now()
	// A residual delivery decision cannot extend authority for new work.
	if grant.Decision != nil && (grant.Decision.Action == "ACCEPT" || grant.Decision.Action == "DISPUTE") && (grant.Action == domainkit.ManagedPurchase || grant.Action == domainkit.ManagedReturn && grant.Terms.Claim != "") && !grant.Terms.Deadline.After(now) {
		now = grant.Terms.Deadline.Add(-time.Second)
	}
	if grant.Action == domainkit.ManagedRental && grant.RentalAuthority != nil &&
		(grant.RentalAuthority.Allocation != nil || grant.Decision != nil && grant.Decision.Action == "RETURN_RENTAL") && !grant.Terms.Deadline.After(now) {
		now = grant.Terms.Deadline.Add(-time.Second)
	}
	_, valid := domainkit.ParseManagedTerms(grant.Action, payload, now)
	if !valid || grant.Command != in.Command || grant.Actor.ValidateV7() != nil || grant.Property.ValidateV7() != nil || grant.Assignment.ValidateV7() != nil || grant.Approval.ValidateV7() != nil || grant.Manager.ValidateV7() != nil || len(grant.Digest) != 64 {
		return grant, staleManaged()
	}
	return grant, nil
}

type managedRecord struct {
	domainkit.ManagedResult
	workspace                    ids.ID
	stock, job, rental, original *ids.ID
	claimDelivery                *ids.ID
	snapshot                     any
}

func (s *svc) managedDispatch(w http.ResponseWriter, r *http.Request) {
	s.submitManagedSupply(w, r, false)
}
func (s *svc) submitManagedSupply(w http.ResponseWriter, r *http.Request, award bool) {
	var in domainkit.ManagedDispatch
	var g domainkit.ManagedGrant
	var quote domainkit.CommerceQuote
	var checks saleChecks
	var hire projectHire
	var equipment domainkit.RentalTerms
	var eligibility rentalEligibility
	rec := managedRecord{ManagedResult: domainkit.ManagedResult{ID: ids.New(), State: "REQUESTED", Version: 1}}
	pre := func(ctx context.Context) error {
		var e error
		g, e = s.managedGrant(ctx, in)
		if e != nil {
			return e
		}
		actor := requestcontext.From(ctx).Actor
		if _, e := domainkit.RequireCaller(ctx, platform.PropertyManagerService); e == nil {
			if actor.Domain != string(platform.DomainPropertyManager) || g.Actor != actor.ID || g.Assignment == g.Command {
				return staleManaged()
			}
		} else if !sourceCaller(ctx, in.Source) || g.Assignment != g.Command || g.Manager != g.Actor {
			return staleManaged()
		}
		t := g.Terms
		if t.WholesaleBook != nil && (in.Source != "BUSINESS" || in.Organisation == nil || g.Assignment != g.Command || award) {
			return staleManaged()
		}
		if (t.RFQ != nil) != award || award && (g.Assignment != g.Command || g.Action != domainkit.ManagedPurchase) {
			return staleManaged()
		}
		if g.Decision != nil {
			return staleManaged()
		}
		rec.Command = g.Command
		switch g.Action {
		case domainkit.ManagedPurchase:
			quote = domainkit.CommerceQuote{Expires: t.Deadline, Lines: []domainkit.QuotedLine{{CommerceLine: domainkit.CommerceLine{Product: t.Listing, Revision: t.Revision, Variant: *t.Variant, Quantity: t.Quantity, Unit: t.Unit}}}}
			checks, e = s.verifySale(ctx, quote)
			if e == nil && checks.validUntil.Before(t.Deadline) {
				return staleManaged()
			}
		case domainkit.ManagedRental:
			equipment = domainkit.RentalTerms{ID: rec.ID, Equipment: t.Listing, Start: t.Start.UTC().Truncate(time.Microsecond), Units: t.Duration}
			e = s.rt.Pool.QueryRow(ctx, `SELECT e.terms,e.product_id,e.product_version,d.region,v.payload->>'title',e.workspace_id`+rentalDirectory+" AND e.id=$1 AND e.state='SAFE' AND NOT e.operator_required", t.Listing).Scan(&equipment.EquipmentRates, &equipment.Product, &equipment.Revision, &equipment.Region, &equipment.Title, &rec.workspace)
			if e != nil {
				return managedError(e)
			}
			equipment.End = rentalEnd(equipment.Start, equipment.Unit, t.Duration)
			if equipment.Revision != t.Revision || equipment.Currency != t.Currency || equipment.Minimum > t.Duration || equipment.Maximum < t.Duration || equipment.End.IsZero() || equipment.End.After(equipment.Start.AddDate(1, 0, 0)) || equipment.Deposit >= t.Amount || equipment.Rate > (t.Amount-equipment.Deposit)/int64(t.Duration) {
				return staleManaged()
			}
			equipment.Rent = equipment.Rate * int64(t.Duration)
			if equipment.Rent+equipment.Deposit != t.Amount-t.RentalTax || t.RentalDeposit != 0 && t.RentalDeposit != equipment.Deposit {
				return staleManaged()
			}
			if t.ProjectHire != nil {
				hire, e = s.projectHire(ctx, g, in.Source, equipment)
				if e != nil {
					return e
				}
			}
			eligibility, e = s.rentalEligibility(ctx, equipment, rec.ID)
		}
		return e
	}
	s.rt.CommandWithPre(w, r, "managed-supply.submit", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		t := g.Terms
		if !t.Deadline.After(s.rt.Now()) {
			return domainkit.Change{}, staleManaged()
		}
		var e error
		switch g.Action {
		case domainkit.ManagedPurchase:
			if award {
				e = s.awardBusinessStock(ctx, tx, &rec, g, in, checks, quote)
			} else {
				e = rec.reserve(ctx, tx, t, checks, quote)
			}
		case domainkit.ManagedRental:
			e = s.managedRental(ctx, tx, &rec, t, equipment, eligibility)
		case domainkit.ManagedService:
			demand := domainkit.JobDemand{Service: t.Listing, Revision: t.Revision, Region: t.Region, Property: t.PropertyType, Access: "Entry requires a separate source authorization", Description: t.Scope, Deadline: t.Deadline, Budget: t.Amount}
			if _, e = liveJobService(ctx, tx, demand); e != nil {
				return domainkit.Change{}, e
			}
			e = tx.QueryRow(ctx, "SELECT workspace_id FROM artisan_services WHERE id=$1", t.Listing).Scan(&rec.workspace)
			if e == nil {
				_, e = tx.Exec(ctx, "INSERT INTO artisan_job_requests(id,buyer_ref,service_id,service_version,demand,state) VALUES($1,$1,$2,$3,$4,'OPEN')", rec.ID, t.Listing, t.Revision, demand)
			}
			if e == nil {
				e = queueRequestAlerts(ctx, tx, rec.ID)
			}
			if e == nil {
				e = s.jobEvent(ctx, tx, rec.ID, "OPEN", 1)
			}
			rec.job = &rec.ID
			rec.snapshot = demand
		case domainkit.ManagedReturn:
			if t.Claim != "" {
				e = prepareSupplyClaim(ctx, tx, &rec, g, in)
			} else {
				e = s.managedReturn(ctx, tx, &rec, g, in)
			}
		default:
			return domainkit.Change{}, staleManaged()
		}
		if e != nil {
			return domainkit.Change{}, managedError(e)
		}
		tag, e := tx.Exec(ctx, `INSERT INTO managed_supply_requests(id,command_id,mandate_source,assignment_id,actor_id,approval_id,digest,action,workspace_id,reservation_id,rental_id,job_id,original_id,snapshot,state,organisation_id,direct_order,tax_minor)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18) ON CONFLICT DO NOTHING`, rec.ID, g.Command, in.Source, g.Assignment, g.Actor, g.Approval, g.Digest, g.Action, rec.workspace, rec.stock, rec.rental, rec.job, rec.original, rec.snapshot, rec.State, in.Organisation, g.Assignment == g.Command, g.Terms.Tax)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, staleManaged()
		}
		if t.ProjectHire != nil {
			if e = hire.record(ctx, tx, rec.ID); e != nil {
				return domainkit.Change{}, e
			}
			if e = s.supplyEvent(ctx, tx, rec.ID, "equipment_reserved", 1); e != nil {
				return domainkit.Change{}, e
			}
		}
		if award {
			a := t.RFQ
			_, e = tx.Exec(ctx, "INSERT INTO vendor_business_awards(order_id,line_id,bid_id,bid_version,approved_digest,qty,amount_minor) VALUES($1,$2,$3,$4,$5,$6::text::numeric,$7)", rec.ID, a.Line, a.Bid, a.BidVersion, g.Digest, t.Quantity, t.Amount)
			if e != nil {
				return domainkit.Change{}, e
			}
		}
		if rec.claimDelivery != nil {
			if e = bindReturnAllocation(ctx, tx, rec.ID, *rec.claimDelivery, g); e != nil {
				return domainkit.Change{}, e
			}
			event := domainkit.SupplyClaimEvent{Request: rec.ID, Version: 1, Kind: t.Claim, Action: "OPEN", State: rec.State, Reason: t.Scope, Previous: t.Delivery}
			if e = recordClaimEvent(ctx, tx, event, *rec.claimDelivery, nil, &g.Approval); e != nil {
				return domainkit.Change{}, e
			}
		}
		e = s.emit(ctx, tx, "artisan.managed_supply.changed.v1", "managed_supply", rec.ID, map[string]any{"id": rec.ID, "command_id": rec.Command, "version": 1, "state": rec.State})
		return domainkit.Change{Status: 201, Body: rec.ManagedResult, Audit: &audit.Event{Action: "managed_supply.created", TargetType: "managed_supply", TargetID: rec.ID}}, e
	})
}

func (rec *managedRecord) reserve(ctx context.Context, tx pgx.Tx, t domainkit.ManagedTerms, checks saleChecks, q domainkit.CommerceQuote) error {
	if e := checks.lockNewSale(ctx, tx, q); e != nil {
		return e
	}
	line, e := priceProduct(ctx, tx, q.Lines[0].CommerceLine, nil, pricingContext{BusinessBook: t.WholesaleBook, Through: t.Deadline})
	if e != nil {
		return e
	}
	if t.WholesaleBook != nil && !line.Wholesale {
		return wholesaleUnavailable()
	}
	return rec.reserveQuoted(ctx, tx, t, checks, line)
}
func (rec *managedRecord) reserveQuoted(ctx context.Context, tx pgx.Tx, t domainkit.ManagedTerms, checks saleChecks, line domainkit.QuotedLine) error {
	if t.Amount-t.Tax != line.Amount {
		return staleManaged()
	}
	if e := checks.allowNewSale(ctx, tx); e != nil {
		return e
	}
	rec.workspace = checks.scopes[0].Workspace
	var lot, seller ids.ID
	e := tx.QueryRow(ctx, `SELECT l.id,w.created_by FROM vendor_stock_lots l JOIN provider_workspaces w ON w.id=l.workspace_id
 WHERE l.workspace_id=$1 AND l.sku_id=$2 AND l.owner_ref='VENDOR' AND l.unit=$3 AND (l.expires_at IS NULL OR l.expires_at>$4)
 AND l.on_hand>=$5::text::numeric+(SELECT coalesce(sum(qty),0) FROM vendor_stock_reservations WHERE lot_id=l.id AND state='HELD' AND expires_at>clock_timestamp())
 ORDER BY l.expires_at NULLS LAST,l.id LIMIT 1 FOR UPDATE OF l`, rec.workspace, t.Variant, t.Unit, t.Deadline, t.Quantity).Scan(&lot, &seller)
	if e != nil {
		return e
	}
	hold := ids.New()
	tag, e := tx.Exec(ctx, `WITH held AS (INSERT INTO vendor_stock_reservations(id,lot_id,qty,created_by,expires_at,state)
 SELECT $1,id,$3::text::numeric,$4,$5,'HELD' FROM vendor_stock_lots WHERE id=$2
 AND on_hand>=$3::text::numeric+(SELECT coalesce(sum(qty),0) FROM vendor_stock_reservations WHERE lot_id=$2 AND state='HELD' AND expires_at>clock_timestamp())
 RETURNING *) INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,actor_id)
 SELECT $6,lot_id,id,'HOLD',qty,created_by FROM held`, hold, lot, t.Quantity, seller, t.Deadline, ids.New())
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return staleManaged()
	}
	rec.stock = &hold
	rec.State = "RESERVED"
	rec.snapshot = line
	rec.WarrantyDays = line.WarrantyDays
	return nil
}
func (s *svc) managedRental(ctx context.Context, tx pgx.Tx, rec *managedRecord, t domainkit.ManagedTerms, v domainkit.RentalTerms, checks rentalEligibility) error {
	var rates domainkit.EquipmentRates
	e := tx.QueryRow(ctx, "SELECT terms FROM vendor_equipment WHERE id=$1 AND product_version=$2 FOR UPDATE", v.Equipment, v.Revision).Scan(&rates)
	if e != nil {
		return e
	}
	if rates != v.EquipmentRates {
		return staleManaged()
	}
	if e = checks.check(ctx, tx, v, rec.ID, false); e != nil {
		return e
	}
	if e = checks.vendor.allowNewSale(ctx, tx); e != nil {
		return e
	}
	b := domainkit.Rental{ID: rec.ID, Terms: v, Version: 1, State: "HELD", Digest: v.Digest(), Expires: t.Deadline}
	_, e = tx.Exec(ctx, `INSERT INTO vendor_rentals(id,equipment_id,buyer_ref,starts_at,ends_at,expires_at,state,version,agreement)
 VALUES($1,$2,$1,$3,$4,$5,'HELD',1,$6)`, rec.ID, v.Equipment, v.Start, v.End, t.Deadline, b)
	if e != nil {
		return e
	}
	_, e = s.rentalEvent(ctx, tx, b, "reserve", "BUYER", "Managed equipment request", nil)
	rec.rental = &rec.ID
	rec.snapshot = b
	rec.State = "RESERVED"
	return e
}
func (s *svc) managedReturn(ctx context.Context, tx pgx.Tx, rec *managedRecord, g domainkit.ManagedGrant, dispatch domainkit.ManagedDispatch) error {
	var original ids.ID
	var stock, rental *ids.ID
	t := g.Terms
	e := tx.QueryRow(ctx, `SELECT id,reservation_id,rental_id,workspace_id FROM managed_supply_requests
 WHERE command_id=$1 AND assignment_id=$2 AND mandate_source=$3 AND state='RESERVED' AND version=$4 AND (NOT direct_order OR $7)
 AND organisation_id IS NOT DISTINCT FROM $5::uuid
 AND CASE action WHEN 'SUPPLY_PURCHASE' THEN snapshot->>'product_id' WHEN 'SUPPLY_RENTAL' THEN snapshot->'terms'->>'equipment_id' END=$6
 AND NOT EXISTS(SELECT FROM managed_supply_deliveries d WHERE d.request_id=managed_supply_requests.id) FOR UPDATE`, *t.Original, g.Assignment, dispatch.Source, t.Revision, dispatch.Organisation, t.Listing.String(), g.Command == *t.Original && g.Decision != nil && g.Decision.Action == "CANCEL").Scan(&original, &stock, &rental, &rec.workspace)
	if e != nil {
		return e
	}
	if stock != nil {
		tag, e := tx.Exec(ctx, `WITH rel AS (UPDATE vendor_stock_reservations SET state='RELEASED' WHERE id=$1 AND state='HELD' RETURNING *)
 INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,actor_id) SELECT $2,lot_id,id,'RELEASE',qty,created_by FROM rel`, *stock, ids.New())
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return staleManaged()
		}
	} else if rental != nil {
		var b domainkit.Rental
		e = tx.QueryRow(ctx, "SELECT agreement FROM vendor_rentals WHERE id=$1 AND state='HELD' FOR UPDATE", *rental).Scan(&b)
		if e != nil {
			return e
		}
		b.Version++
		b.State = "CANCELLED"
		if _, e = tx.Exec(ctx, "UPDATE vendor_rentals SET state='CANCELLED',version=$2,agreement=$3 WHERE id=$1", *rental, b.Version, b); e != nil {
			return e
		}
		if _, e = s.rentalEvent(ctx, tx, b, "cancel", "BUYER", "Source-approved return", nil); e != nil {
			return e
		}
	} else {
		return staleManaged()
	}
	if _, e = tx.Exec(ctx, "UPDATE managed_supply_requests SET state='CANCELLED',version=version+1 WHERE id=$1", original); e != nil {
		return e
	}
	rec.original = &original
	rec.snapshot = map[string]any{"reason": t.Scope}
	rec.State = "CANCELLED"
	return s.emit(ctx, tx, "artisan.managed_supply.changed.v1", "managed_supply", original, map[string]any{"id": original, "command_id": *t.Original, "version": t.Revision + 1, "state": "CANCELLED"})
}
