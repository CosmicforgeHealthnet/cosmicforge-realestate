package usecases

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) protectedRental(ctx context.Context, b rentalRecord) error {
	if b.Payment == nil {
		return rentalConflict()
	}
	p, e := s.rentalBacking(ctx, b, *b.Payment)
	if e != nil {
		return e
	}
	if !p.Protected || p.State != "VERIFIED_SUCCESS" {
		return rentalConflict()
	}
	return nil
}

// An in-use serial stays in custody. The seller proposes an incremental
// quote. Only the original buyer can reserve and fund that exact quote.
func (s *svc) rentalContinuation(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Version int64  `json:"version"`
		Digest  string `json:"digest"`
		Units   int    `json:"units"`
	}
	var b domainkit.Rental
	var c rentalEligibility
	pre := func(ctx context.Context) error {
		rec, e := readRental(ctx, s.rt.Pool, id, true, false)
		if e != nil {
			return e
		}
		original := rec.Terms
		total := original.Units + rec.AdditionalUnits
		if rec.ID == rec.Buyer || rec.State != "OUT" || rec.EarlyReturn != nil || rec.Version != input.Version || rec.Digest != input.Digest || input.Units <= 0 || input.Units > original.Maximum-total {
			return rentalConflict()
		}
		t := original
		t.ID = ids.New()
		t.ContinuationOf = &id
		t.Equipment = rec.ActiveEquipment()
		t.Start = rec.DueAt()
		t.End = rentalEnd(original.Start, t.Unit, total+input.Units)
		t.Units = input.Units
		t.Rent = t.Rate * int64(input.Units)
		t.Deposit = 0
		now := s.rt.Now().UTC()
		if !t.Start.After(now) || !t.End.After(t.Start) || t.End.After(original.Start.AddDate(1, 0, 0)) {
			return rentalConflict()
		}
		expires := now.Add(15 * time.Minute)
		if t.Start.Before(expires) {
			expires = t.Start
		}
		b = domainkit.Rental{ID: t.ID, Terms: t, Version: 1, State: "QUOTED", Digest: t.Digest(), Expires: expires}
		if e = s.protectedRental(ctx, rec); e != nil {
			return e
		}
		c, e = s.rentalEligibility(ctx, t, rec.Buyer)
		return e
	}
	s.rt.CommandWithPre(w, r, "rental.continuation", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		rec, e := readRental(ctx, tx, id, true, true)
		if e != nil {
			return domainkit.Change{}, e
		}
		if rec.State != "OUT" || rec.EarlyReturn != nil || rec.Version != input.Version || rec.Digest != input.Digest || !b.Expires.After(s.rt.Now()) {
			return domainkit.Change{}, rentalConflict()
		}
		t := b.Terms
		if e = c.check(ctx, tx, t, rec.Buyer, true); e != nil {
			return domainkit.Change{}, e
		}
		_, e = tx.Exec(ctx, `INSERT INTO vendor_rentals(id,continuation_of,equipment_id,buyer_ref,operator_booking,starts_at,ends_at,expires_at,state,version,agreement)
  VALUES($1,$2,$3,$4,$5,$6,$7,$8,'QUOTED',1,$9)`, b.ID, id, t.Equipment, rec.Buyer, t.Operator, t.Start, t.End, b.Expires, b)
		if e != nil {
			return domainkit.Change{}, e
		}
		change, e := s.rentalEvent(ctx, tx, b, "offer-continuation", "VENDOR", "", nil)
		change.Status = 201
		return change, e
	})
}

func (s *svc) verifyContinuation(ctx context.Context, b rentalRecord, vendor bool) error {
	parent, e := readRental(ctx, s.rt.Pool, *b.Terms.ContinuationOf, vendor, false)
	if e != nil {
		return e
	}
	if parent.EarlyReturn != nil || parent.Buyer != b.Buyer || parent.Workspace != b.Workspace || parent.ActiveEquipment() != b.Terms.Equipment || parent.State != "OUT" && parent.State != "OVERDUE" || !parent.DueAt().Equal(b.Terms.Start) {
		return rentalConflict()
	}
	return s.protectedRental(ctx, parent)
}

// Apply additional time only after Payment verifies the increment. Any
// conflicting transition rolls back both records. The original agreement
// digest still governs the original payment and its refundable deposit.
func (s *svc) applyContinuation(ctx context.Context, tx pgx.Tx, b rentalRecord, next string) error {
	t := b.Terms
	var parent domainkit.Rental
	err := tx.QueryRow(ctx, `SELECT agreement FROM vendor_rentals WHERE id=$1 AND continuation_of IS NULL AND equipment_id=$2
 AND buyer_ref=$3 AND ends_at=$4 AND (state='OUT' OR state='OVERDUE' AND $5='CLOSED') FOR UPDATE`, *t.ContinuationOf, t.Equipment, b.Buyer, t.Start, next).Scan(&parent)
	if errors.Is(err, pgx.ErrNoRows) {
		return rentalConflict()
	}
	if err != nil {
		return err
	}
	if parent.EarlyReturn != nil {
		return rentalConflict()
	}
	if next != "CLOSED" {
		return nil
	}
	parent.RevisedEnd = &t.End
	parent.AdditionalUnits += t.Units
	parent.Version++
	parent.State = "OUT"
	_, err = tx.Exec(ctx, "UPDATE vendor_rentals SET ends_at=$2,version=$3,state='OUT',agreement=$4 WHERE id=$1", parent.ID, t.End, parent.Version, parent)
	if err != nil {
		return err
	}
	_, err = s.rentalEvent(ctx, tx, parent, "extend-paid", "BUYER", "Paid extension "+b.ID.String(), nil)
	return err
}
