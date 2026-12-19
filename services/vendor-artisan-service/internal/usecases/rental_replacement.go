package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

// A breakdown stops use immediately. The swap is an offer, not an
// additional reservation. Only signed buyer confirmation changes custody.
func (s *svc) rentalReplacement(vendor bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var in rentalCommand
		var checks rentalEligibility
		kind, action := "BUYER", "accept-replacement"
		if vendor {
			kind, action = "VENDOR", "offer-replacement"
		}
		pre := func(ctx context.Context) error {
			b, err := readRental(ctx, s.rt.Pool, id, vendor, false)
			if err != nil {
				return err
			}
			if b.ID == b.Buyer || b.State != "BREAKDOWN" || b.Version != in.Version || b.Digest != in.Digest || b.Payment == nil || !b.DueAt().After(s.rt.Now()) || in.Equipment.ValidateV7() != nil || in.Equipment == b.ActiveEquipment() {
				return rentalConflict()
			}
			if vendor {
				if in.Media == nil || !jobText(in.Detail) {
					return rentalConflict()
				}
				if err = s.validateProductMedia(ctx, productDraft{Workspace: b.Workspace, MediaIDs: []ids.ID{*in.Media}}); err != nil {
					return err
				}
			} else if in.Media != nil || in.Detail != "" || b.Replacement == nil || b.Replacement.Digest != in.ReplacementDigest || b.Replacement.Equipment != in.Equipment || !b.Replacement.Expires.After(s.rt.Now()) {
				return rentalConflict()
			}
			if _, err = replacementVersion(ctx, s.rt.Pool, b.ActiveEquipment(), in.Equipment, false); err != nil {
				return err
			}
			funding, err := s.rentalBacking(ctx, b, *b.Payment)
			if err != nil {
				return err
			}
			if !funding.Protected || funding.State != "VERIFIED_SUCCESS" {
				return rentalConflict()
			}
			t := b.Terms
			t.End = b.DueAt()
			t.Equipment = in.Equipment
			checks, err = s.rentalEligibility(ctx, t, b.Buyer)
			return err
		}
		s.rt.CommandWithPre(w, r, "rental."+action, &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			b, err := readRental(ctx, tx, id, vendor, true)
			if err != nil {
				return domainkit.Change{}, err
			}
			now := s.rt.Now().UTC().Truncate(time.Microsecond)
			if b.State != "BREAKDOWN" || b.Version != in.Version || b.Digest != in.Digest || !b.DueAt().After(now) {
				return domainkit.Change{}, rentalConflict()
			}
			original := b.ActiveEquipment()
			version, err := replacementVersion(ctx, tx, original, in.Equipment, true)
			if err != nil {
				return domainkit.Change{}, err
			}
			t := b.Terms
			t.End = b.DueAt()
			t.Equipment, t.Start = in.Equipment, now
			if err = checks.check(ctx, tx, t, b.Buyer, false); err != nil {
				return domainkit.Change{}, err
			}
			b.Version++
			if vendor {
				until := now.Add(10 * time.Minute)
				if t.End.Before(until) {
					until = t.End
				}
				raw, _ := json.Marshal([]any{b.ID, b.Version, b.Digest, original, in.Equipment, version, until, in.Media, in.Detail})
				b.Replacement = &domainkit.RentalReplacement{Equipment: in.Equipment, EquipmentVersion: version, Expires: until, Digest: security.SHA256Hex(raw)}
			} else {
				offer := b.Replacement
				if offer == nil || offer.Equipment != in.Equipment || offer.EquipmentVersion != version || offer.Digest != in.ReplacementDigest || !offer.Expires.After(now) {
					return domainkit.Change{}, rentalConflict()
				}
				for _, change := range []struct {
					id    ids.ID
					state string
				}{{original, "UNSAFE"}, {in.Equipment, "OUT"}} {
					var v int64
					err = tx.QueryRow(ctx, "UPDATE vendor_equipment SET state=$2,version=version+1,inspection_until=CASE WHEN $2='OUT' THEN inspection_until END WHERE id=$1 RETURNING version", change.id, change.state).Scan(&v)
					if err != nil {
						return domainkit.Change{}, err
					}
					if _, err = s.equipmentEvent(ctx, tx, change.id, action, change.state, v, 200); err != nil {
						return domainkit.Change{}, err
					}
				}
				b.CurrentEquipment = &in.Equipment
				b.AcceptedReplacement = offer.Digest
				b.Replacement = nil
				b.State = "OUT"
			}
			if _, err = tx.Exec(ctx, "UPDATE vendor_rentals SET state=$2,version=$3,agreement=$4,equipment_id=$5 WHERE id=$1", id, b.State, b.Version, b.Rental, b.ActiveEquipment()); err != nil {
				return domainkit.Change{}, err
			}
			return s.rentalEvent(ctx, tx, b.Rental, action, kind, in.Detail, in.Media)
		})
	}
}

// Only equivalent serials from the original depot can move under this
// contract. A changed price, product or operator rule needs a new agreement.
func replacementVersion(ctx context.Context, q querier, old, next ids.ID, lock bool) (int64, error) {
	sql := `SELECT e.version FROM vendor_equipment a JOIN vendor_equipment e
 ON e.workspace_id=a.workspace_id AND e.warehouse_id=a.warehouse_id AND e.product_id=a.product_id AND e.product_version=a.product_version
 AND e.operator_required=a.operator_required AND e.terms=a.terms
 WHERE a.id=$1 AND a.state='OUT' AND e.id=$2 AND e.state='SAFE'`
	if lock {
		sql += " FOR UPDATE OF e"
	}
	var v int64
	err := q.QueryRow(ctx, sql, old, next).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, rentalConflict()
	}
	return v, err
}
