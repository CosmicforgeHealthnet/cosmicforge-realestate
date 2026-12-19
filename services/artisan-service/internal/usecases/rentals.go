package usecases

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) listRentals(vendor bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		predicate := "x.buyer_ref=$1 AND x.id<>x.buyer_ref"
		if vendor {
			predicate = "EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=e.workspace_id AND m.account_id=$1 AND m.membership='OWNER') AND x.state<>'QUOTED'"
		} else if !signedBuyer(r.Context(), domainkit.ActorID(r.Context())) {
			domainkit.Fail(w, r, rentalMissing())
			return
		}
		s.privatePage(w, r, `SELECT x.id,x.agreement||jsonb_build_object('handed_at',x.handed_at,'returned_at',x.returned_at,'confirmed_at',x.confirmed_at,
 'history',(SELECT jsonb_agg(jsonb_build_object('action',h.action,'at',h.created_at,'state',h.state,'detail',h.detail,'version',h.version,'evidence',h.media_id IS NOT NULL) ORDER BY h.version)
 FROM vendor_rental_history h WHERE h.rental_id=x.id))
 FROM vendor_rentals x JOIN vendor_equipment e ON e.id=x.equipment_id WHERE `+predicate+" AND ($2::uuid IS NULL OR x.id<$2) ORDER BY x.id DESC LIMIT 51")
	}
}

func (s *svc) rentalEvent(ctx context.Context, tx pgx.Tx, b domainkit.Rental, action, kind, detail string, media *ids.ID) (domainkit.Change, error) {
	var actor *ids.ID
	if kind != "SYSTEM" {
		id := domainkit.ActorID(ctx)
		actor = &id
	}
	tag, e := tx.Exec(ctx, `INSERT INTO vendor_rental_history(rental_id,version,action,state,actor_id,actor_kind,agreement,detail,media_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT DO NOTHING`, b.ID, b.Version, action, b.State, actor, kind, b, detail, media)
	if e != nil {
		return domainkit.Change{}, e
	}
	if tag.RowsAffected() != 1 {
		return domainkit.Change{}, rentalConflict()
	}
	e = s.emit(ctx, tx, "artisan.rental.state_changed.v1", "rental", b.ID, map[string]any{"id": b.ID, "version": b.Version, "state": b.State})
	return domainkit.Change{Body: b, Audit: &audit.Event{Action: "rental." + strings.ReplaceAll(action, "-", "_"), TargetType: "rental", TargetID: b.ID}}, e
}

func (s *svc) quoteRental(w http.ResponseWriter, r *http.Request) {
	var in domainkit.RentalInput
	var b domainkit.Rental
	var c rentalEligibility
	pre := func(ctx context.Context) error {
		if !signedBuyer(ctx, domainkit.ActorID(ctx)) {
			return rentalMissing()
		}
		if in.Equipment.ValidateV7() != nil || in.Units < 1 || in.Start.Before(s.rt.Now()) || in.Start.After(s.rt.Now().AddDate(1, 0, 0)) {
			return apperrors.InvalidRequest("Choose an equipment unit, a future start and a positive duration.")
		}
		t := domainkit.RentalTerms{ID: ids.New(), Equipment: in.Equipment, Operator: in.Operator, Start: in.Start.UTC().Truncate(time.Microsecond), Units: in.Units}
		e := s.rt.Pool.QueryRow(ctx, `SELECT e.terms,e.product_id,e.product_version,d.region,v.payload->>'title'`+rentalDirectory+" AND e.id=$1 AND e.state='SAFE'", in.Equipment).Scan(&t.EquipmentRates, &t.Product, &t.Revision, &t.Region, &t.Title)
		if e != nil {
			return rentalError(e)
		}
		if in.Destination != nil {
			if in.Destination.ValidateV7() != nil || t.DeliveryTerms == "" {
				return rentalConflict()
			}
			t.Destination = in.Destination
		}
		t.End = rentalEnd(t.Start, t.Unit, t.Units)
		if t.Units < t.Minimum || t.Units > t.Maximum || t.End.IsZero() || t.End.After(t.Start.AddDate(1, 0, 0)) {
			return rentalConflict()
		}
		t.Rent = t.Rate * int64(t.Units)
		if e = selectOperatorPackage(ctx, s.rt.Pool, in, &t); e != nil {
			return e
		}
		b = domainkit.Rental{ID: t.ID, Terms: t, Version: 1, State: "QUOTED", Digest: t.Digest(), Expires: s.rt.Now().UTC().Add(15 * time.Minute)}
		c, e = s.rentalEligibility(ctx, t, domainkit.ActorID(ctx))
		return e
	}
	s.rt.CommandWithPre(w, r, "rental.quote", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		t := b.Terms
		buyer := domainkit.ActorID(ctx)
		if _, e := tx.Exec(ctx, "SELECT id FROM vendor_equipment WHERE id=$1 FOR UPDATE", t.Equipment); e != nil {
			return domainkit.Change{}, e
		}
		if e := c.vendor.allowNewSale(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		if e := c.check(ctx, tx, t, buyer, false); e != nil {
			return domainkit.Change{}, e
		}
		if e := validateOperatorHire(ctx, tx, c, t, buyer); e != nil {
			return domainkit.Change{}, e
		}
		_, e := tx.Exec(ctx, `INSERT INTO vendor_rentals(id,equipment_id,buyer_ref,operator_booking,starts_at,ends_at,expires_at,state,version,agreement)
 VALUES($1,$2,$3,$4,$5,$6,$7,'QUOTED',1,$8)`, b.ID, t.Equipment, buyer, t.Operator, t.Start, t.End, b.Expires, b)
		if e != nil {
			return domainkit.Change{}, e
		}
		if p := t.Package; p != nil {
			_, e = tx.Exec(ctx, `INSERT INTO provider_operator_hires(rental_id,package_id,booking_id,booking_digest) VALUES($1,$2,$3,$4)`, b.ID, p.Package, *t.Operator, p.Consent)
			if e != nil {
				return domainkit.Change{}, e
			}
		}
		return s.rentalEvent(ctx, tx, b, "quote", "BUYER", "", nil)
	})
}

type rentalCommand struct {
	domainkit.RentalInput
	Media *ids.ID `json:"media_id,omitempty"`
	Safe  *bool   `json:"safe,omitempty"`
}
type rentalRecord struct {
	domainkit.Rental
	Workspace, Buyer ids.ID
	Payment          *ids.ID
}

func readRental(ctx context.Context, db querier, id ids.ID, vendor, lock bool) (rentalRecord, error) {
	var rec rentalRecord
	predicate := "x.buyer_ref=$2 AND x.id<>x.buyer_ref"
	if vendor {
		predicate = "EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=e.workspace_id AND m.account_id=$2 AND m.membership='OWNER')"
	} else if !signedBuyer(ctx, domainkit.ActorID(ctx)) {
		return rec, rentalMissing()
	}
	if lock {
		var equipment ids.ID
		if err := db.QueryRow(ctx, "SELECT e.id FROM vendor_rentals x JOIN vendor_equipment e ON e.id=x.equipment_id WHERE x.id=$1 AND "+predicate+" FOR UPDATE OF e", id, domainkit.ActorID(ctx)).Scan(&equipment); err != nil {
			return rec, rentalError(err)
		}
		predicate += " FOR UPDATE OF x"
	}
	e := db.QueryRow(ctx, "SELECT x.agreement,e.workspace_id,x.buyer_ref,x.payment_quote FROM vendor_rentals x JOIN vendor_equipment e ON e.id=x.equipment_id WHERE x.id=$1 AND "+predicate, id, domainkit.ActorID(ctx)).Scan(&rec.Rental, &rec.Workspace, &rec.Buyer, &rec.Payment)
	return rec, rentalError(e)
}

func (s *svc) rentalRead(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	b, e := readRental(r.Context(), s.rt.Pool, id, false, false)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, b.Rental)
}

func (s *svc) rentalAction(action string, vendor bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in rentalCommand
		var rec rentalRecord
		var c rentalEligibility
		var backing domainkit.RentalBacking
		var funding managedRentalFunding
		var wallet earningWallet
		kind := "BUYER"
		if vendor {
			kind = "VENDOR"
		}
		needsCheck := action == "dispatch" || action == "receive" || action == "earnings" || action == "authorize" || action == "reserve" || action == "confirm" || action == "handover" || action == "extend" || action == "approve-extension"
		pre := func(ctx context.Context) error {
			var e error
			rec, e = readRental(ctx, s.rt.Pool, id, vendor, false)
			if e != nil {
				return e
			}
			// Managed hires can be returned only by the issuing property source.
			// An extension or equipment change requires a new signed order.
			if rec.ID == rec.Buyer && action != "earnings" && action != "handover" && action != "report-damage" && action != "inspect" && action != "close" {
				return rentalConflict()
			}
			if rec.Version != in.Version || in.Digest != rec.Digest {
				return rentalConflict()
			}
			if action == "dispatch" || action == "handover" || action == "inspect" || action == "report-damage" {
				if !vendor || in.Media == nil || !jobText(in.Detail) {
					return apperrors.InvalidRequest("Supply an inspection note and a separate scanned photograph.")
				}
				if e = s.validateProductMedia(ctx, productDraft{Workspace: rec.Workspace, MediaIDs: []ids.ID{*in.Media}}); e != nil {
					return e
				}
			} else if in.Media != nil {
				return rentalConflict()
			}
			if needsCheck {
				t := rec.Terms
				if t.ContinuationOf != nil {
					if action == "extend" || action == "approve-extension" {
						return rentalConflict()
					}
					if e = s.verifyContinuation(ctx, rec, vendor); e != nil {
						return e
					}
				}
				if action == "extend" {
					if in.Units <= t.Units || in.Units > t.Maximum {
						return rentalConflict()
					}
					t.Units = in.Units
					t.End = rentalEnd(t.Start, t.Unit, t.Units)
					if t.End.After(t.Start.AddDate(1, 0, 0)) {
						return rentalConflict()
					}
				}
				if action == "approve-extension" {
					if rec.Extension == nil || in.ExtensionDigest != rec.ExtensionDigest {
						return rentalConflict()
					}
					t = *rec.Extension
				}
				c, e = s.rentalEligibility(ctx, t, rec.Buyer)
				if e != nil {
					return e
				}
			}
			if rec.ID == rec.Buyer && (action == "earnings" || action == "handover") {
				if e = s.managedRentalSeller(ctx, rec, c, action == "earnings", &funding); e != nil {
					return e
				}
			} else if action == "earnings" {
				if rec.State != "HELD" || rec.Extension != nil || rec.EarningsReady || !rec.Expires.After(s.rt.Now()) || s.payment == nil || s.verify == nil {
					return rentalConflict()
				}
				var proof financialAttestation
				if e = s.registerVendorEarnings(ctx, c.vendor.scopes[0], rec.Workspace, id, rec.Expires, rec.Terms.Rent, "rental:"+id.String(), "RENTAL", rec.Digest, &wallet, &proof); e != nil {
					return e
				}
			}
			if action == "dispatch" || action == "receive" || action == "authorize" || action == "confirm" || action == "handover" || action == "remedy" || action == "close" {
				ref := rec.Payment
				if action == "authorize" {
					if in.Payment == nil || *in.Payment != id {
						return rentalConflict()
					}
					ref = in.Payment
				}
				if ref == nil || ref.ValidateV7() != nil {
					return rentalConflict()
				}
				backing, e = s.rentalBacking(ctx, rec, *ref)
				if e != nil {
					return e
				}
				if rec.ID == rec.Buyer && action == "handover" && !rentalAuthorityMatches(funding.grant, backing) {
					return rentalConflict()
				}
				if action == "authorize" && backing.State != "UNATTEMPTED" {
					return rentalConflict()
				}
				if action == "confirm" && (in.Payment == nil || *in.Payment != *ref) {
					return rentalConflict()
				}
				if action != "authorize" && action != "close" && (!backing.Protected || backing.State != "VERIFIED_SUCCESS") {
					return rentalConflict()
				}
			}
			return nil
		}
		s.rt.CommandWithPre(w, r, "rental."+strings.ReplaceAll(action, "-", "_"), &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			cur, e := readRental(ctx, tx, id, vendor, true)
			if e != nil {
				return domainkit.Change{}, e
			}
			if cur.Version != rec.Version || cur.Digest != rec.Digest {
				return domainkit.Change{}, rentalConflict()
			}
			if cur.ID == cur.Buyer && (action == "earnings" || action == "handover") {
				if e = requireStaffStepUp(ctx, tx); e != nil {
					return domainkit.Change{}, e
				}
			}
			b := cur.Rental
			now := s.rt.Now().UTC()
			if (b.State == "QUOTED" || b.State == "HELD") && !b.Expires.After(now) {
				return domainkit.Change{}, rentalConflict()
			}
			if b.Terms.Package != nil && b.Terms.ContinuationOf == nil && (action == "reserve" || action == "earnings" || action == "authorize" || action == "extend" || action == "approve-extension") {
				if e = validateOperatorHire(ctx, tx, c, b.Terms, cur.Buyer); e != nil {
					return domainkit.Change{}, e
				}
			}
			newEquipment := ""
			switch action {
			case "reserve":
				if b.State != "QUOTED" {
					return domainkit.Change{}, rentalConflict()
				}
				b.State = "HELD"
			case "earnings":
				if b.State != "HELD" || b.EarningsReady || b.Extension != nil {
					return domainkit.Change{}, rentalConflict()
				}
				b.EarningsReady = true
				if cur.Buyer == cur.ID {
					if e = funding.issue(ctx, tx); e != nil {
						return domainkit.Change{}, e
					}
					b.State = "PAYMENT_PENDING"
					cur.Payment = &funding.invoice.Command
				} else if _, e = tx.Exec(ctx, "INSERT INTO vendor_hire_wallets(rental_id,wallet_ref,approved_by) VALUES($1,$2,$3)", id, wallet.ID, domainkit.ActorID(ctx)); e != nil {
					return domainkit.Change{}, e
				}
			case "authorize":
				if b.State != "HELD" || !b.EarningsReady || b.Extension != nil {
					return domainkit.Change{}, rentalConflict()
				}
				cur.Payment = in.Payment
				b.State = "PAYMENT_PENDING"
			case "extend":
				if b.State != "HELD" || b.EarningsReady {
					return domainkit.Change{}, rentalConflict()
				}
				t := b.Terms
				t.Units = in.Units
				t.Rent = t.Rate * int64(t.Units)
				t.End = rentalEnd(t.Start, t.Unit, t.Units)
				b.Extension = &t
				b.ExtensionDigest = t.Digest()
				b.ExtensionExpires = &b.Expires
			case "approve-extension":
				if b.State != "HELD" || b.Extension == nil || b.ExtensionExpires == nil || !b.ExtensionExpires.After(now) || b.ExtensionDigest != in.ExtensionDigest {
					return domainkit.Change{}, rentalConflict()
				}
				b.Terms = *b.Extension
				b.Digest = b.Terms.Digest()
				b.Extension = nil
				b.ExtensionDigest = ""
				b.ExtensionExpires = nil
			case "cancel":
				if b.State != "QUOTED" && b.State != "HELD" {
					return domainkit.Change{}, rentalConflict()
				}
				b.State = "CANCELLED"
			case "confirm":
				if b.State != "PAYMENT_PENDING" || b.Extension != nil {
					return domainkit.Change{}, rentalConflict()
				}
				if backing.Intent == nil || backing.Allocation == nil || backing.Intent.ValidateV7() != nil || backing.Allocation.ValidateV7() != nil {
					return domainkit.Change{}, rentalConflict()
				}
				// A pre-upgrade hire can still be fulfilled. Never guess its wallet.
				if _, e = tx.Exec(ctx, "INSERT INTO vendor_hire_collections(rental_id,intent_ref,allocation_ref) SELECT rental_id,$2,$3 FROM vendor_hire_wallets WHERE rental_id=$1", id, backing.Intent, backing.Allocation); e != nil {
					return domainkit.Change{}, e
				}
				b.State = "CONFIRMED"
				if b.Terms.ContinuationOf != nil {
					b.State = "CLOSED"
				}
			case "dispatch":
				if b.State != "CONFIRMED" || b.DispatchedAt != nil || b.Terms.Destination == nil || now.Before(b.Terms.Start) || !now.Before(b.Terms.End) {
					return domainkit.Change{}, rentalConflict()
				}
				b.DispatchedAt = &now
				newEquipment = "OUT"
			case "receive":
				if b.State != "CONFIRMED" || b.DispatchedAt == nil || in.Destination == nil || b.Terms.Destination == nil || *in.Destination != *b.Terms.Destination || !jobText(in.Detail) || !now.Before(b.Terms.End) {
					return domainkit.Change{}, rentalConflict()
				}
				b.ReceivedAt = &now
				b.State = "OUT"
			case "handover":
				if b.Terms.Destination != nil || b.State != "CONFIRMED" || now.Before(b.Terms.Start) || !now.Before(b.Terms.End) {
					return domainkit.Change{}, rentalConflict()
				}
				b.State = "OUT"
				newEquipment = "OUT"
			case "request-early-return":
				if e = requestEarlyReturn(ctx, tx, &b, in, now); e != nil {
					return domainkit.Change{}, e
				}
			case "decide-early-return":
				if e = decideEarlyReturn(&b, in, now); e != nil {
					return domainkit.Change{}, e
				}
			case "report-damage", "breakdown":
				if b.State != "OUT" && b.State != "OVERDUE" || !jobText(in.Detail) {
					return domainkit.Change{}, rentalConflict()
				}
				b.State = "BREAKDOWN"
			case "return":
				failedDelivery := b.State == "CONFIRMED" && b.DispatchedAt != nil && b.ReceivedAt == nil
				if b.State != "OUT" && b.State != "OVERDUE" && b.State != "BREAKDOWN" && !failedDelivery || in.Usage == nil || failedDelivery && *in.Usage != 0 || *in.Usage < 0 || *in.Usage > int64(now.Sub(b.Terms.Start)/time.Minute)+1 || !jobText(in.Detail) {
					return domainkit.Change{}, rentalConflict()
				}
				b.Replacement = nil
				b.State = "RETURNED"
				b.Usage = *in.Usage
				newEquipment = "RETURNED"
			case "inspect":
				if b.RemedyState == "QUEUED" || b.RemedyState == "IN_REVIEW" || b.State != "RETURNED" && b.State != "DISPUTED" || in.Damage == nil || *in.Damage < 0 || *in.Damage > b.Terms.Deposit || in.Safe == nil || *in.Safe && *in.Damage > 0 || b.DispatchedAt != nil && b.ReceivedAt == nil && *in.Damage > 0 {
					return domainkit.Change{}, rentalConflict()
				}
				b.Damage = *in.Damage
				b.DamageDetail = in.Detail
				b.State = "REVIEW"
				if cur.State == "RETURNED" {
					newEquipment = "UNSAFE"
					if *in.Safe {
						newEquipment = "UNINSPECTED"
					}
				}
				if b.Damage == 0 {
					b.State = "REFUND_DUE"
				}
			case "dispute", "accept-damage":
				if b.State != "REVIEW" || in.Damage == nil || *in.Damage != b.Damage || !jobText(in.Detail) {
					return domainkit.Change{}, rentalConflict()
				}
				b.State = "DISPUTED"
				if action == "accept-damage" {
					b.State = "REFUND_DUE"
				}
			case "remedy":
				if vendor || s.admin == nil || cur.Payment == nil || in.Damage == nil || *in.Damage != b.Damage || !jobText(in.Detail) {
					return domainkit.Change{}, rentalConflict()
				}
				if e = queueRentalRemedy(ctx, tx, &b, *cur.Payment, in.Detail); e != nil {
					return domainkit.Change{}, e
				}
			case "close":
				if !canCloseRental(b, backing) {
					return domainkit.Change{}, rentalConflict()
				}
				b.State = "CLOSED"
				b.Refund = backing.Refund
			default:
				return domainkit.Change{}, rentalConflict()
			}
			if needsCheck {
				t := b.Terms
				if action == "extend" {
					t = *b.Extension
				}
				if t.ContinuationOf != nil {
					if e = s.applyContinuation(ctx, tx, cur, b.State); e != nil {
						return domainkit.Change{}, e
					}
				}
				if action == "reserve" || action == "confirm" || action == "extend" || action == "approve-extension" {
					if e = c.vendor.allowNewSale(ctx, tx); e != nil {
						return domainkit.Change{}, e
					}
				}
				if e = c.check(ctx, tx, t, cur.Buyer, t.ContinuationOf != nil || action == "receive"); e != nil {
					return domainkit.Change{}, e
				}
			}
			if newEquipment != "" {
				var version int64
				e = tx.QueryRow(ctx, "UPDATE vendor_equipment SET state=$2,version=version+1,inspection_until=CASE WHEN $2='OUT' THEN inspection_until END WHERE id=$1 RETURNING version", b.ActiveEquipment(), newEquipment).Scan(&version)
				if e != nil {
					return domainkit.Change{}, e
				}
				if _, e = s.equipmentEvent(ctx, tx, b.ActiveEquipment(), action, newEquipment, version, 200); e != nil {
					return domainkit.Change{}, e
				}
			}
			var pendingReturn *time.Time
			if t := b.EarlyReturn; t != nil && !t.Accepted {
				if b.State == "OUT" {
					pendingReturn = &t.ReturnBy
				} else {
					// Breakdown or physical return supersedes an unanswered request.
					b.EarlyReturn = nil
				}
			}
			b.Version++
			_, e = tx.Exec(ctx, `UPDATE vendor_rentals SET state=$2,version=$3,agreement=$4,ends_at=$5,payment_quote=$6,
 confirmed_at=CASE WHEN $2='CONFIRMED' AND confirmed_at IS NULL OR $2='CLOSED' AND continuation_of IS NOT NULL THEN clock_timestamp() ELSE confirmed_at END,
 pending_return_at=$7, handed_at=CASE WHEN $2='OUT' AND handed_at IS NULL THEN clock_timestamp() ELSE handed_at END,
 returned_at=CASE WHEN $2='RETURNED' AND returned_at IS NULL THEN clock_timestamp() ELSE returned_at END WHERE id=$1`, id, b.State, b.Version, b, b.DueAt(), cur.Payment, pendingReturn)
			if e != nil {
				return domainkit.Change{}, e
			}
			if cur.Buyer == cur.ID && (action == "earnings" || action == "handover") {
				if _, e = s.supplyChange(ctx, tx, id, funding.grant.Command, b.Version, b.State); e != nil {
					return domainkit.Change{}, e
				}
			}
			entry := action
			if action == "decide-early-return" {
				entry = "decline-early-return"
				if b.EarlyReturn != nil {
					entry = "approve-early-return"
				}
			}
			return s.rentalEvent(ctx, tx, b, entry, kind, in.Detail, in.Media)
		})
	}
}
