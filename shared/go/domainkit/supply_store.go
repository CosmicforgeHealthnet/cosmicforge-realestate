package domainkit

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

// OpenSupplyCommitment filters delegated_command_receipts in either source.
// An ambiguous or missing receipt is still committed. Only a signed terminal
// readback of an entirely unused hold can restore the mandate's spending cap.
const OpenSupplyCommitment = `NOT EXISTS(
 SELECT FROM property_supply_orders o
 WHERE o.id=delegated_command_receipts.command_id
 AND o.grant_data->>'assignment_id'=delegated_command_receipts.assignment_id::text
 AND o.state IN ('CANCELLED','EXPIRED')
 AND o.projection->'provider'->>'source_digest'=delegated_command_receipts.digest
 AND o.projection->'provider'->>'command_id'=o.id::text
 AND o.projection->'provider'->>'state'=o.state
 AND NOT (o.projection->'provider' ?| array['deliveries','invoice','booking_id'])
 AND NOT (o.projection ?| array['payment','payment_approval_id']))`

// A returned hire must remain reconcilable after project revocation. None of
// these states can start work, issue a new invoice or authorize pickup.
func (o SupplyOrder) ResidualProjectHire() bool {
	if o.Action != ManagedRental || o.Provider == nil || o.Provider.Digest != o.Digest {
		return false
	}
	switch o.Provider.State {
	case "OUT", "OVERDUE", "BREAKDOWN", "RETURNED", "REVIEW", "DISPUTED", "REFUND_DUE", "CLOSED":
		return true
	}
	return false
}

// A schedule revision and line identify one authorized exposure, even when
// two spending approvals are attempted with different idempotency keys.
func (o SupplyOrder) CheckProjectHireSlot(ctx context.Context, tx pgx.Tx, principal ids.ID) error {
	r := o.Terms.ProjectHire
	if !o.Direct || o.Action != ManagedRental || r == nil || !r.valid() {
		return SupplyConflict()
	}
	_, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,160))", r.Contract.String()+"/"+r.Line.String())
	if e != nil {
		return e
	}
	var busy bool
	e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM property_supply_orders WHERE principal_id=$1 AND property_id=$2 AND id<>$3
 AND grant_data#>>'{terms,project_hire,contract_id}'=$4 AND grant_data#>>'{terms,project_hire,line_id}'=$5
 AND grant_data#>>'{terms,project_hire,schedule_digest}'=$6 AND state NOT IN ('CANCELLED','EXPIRED'))`,
		principal, o.Property, o.ID, r.Contract.String(), r.Line.String(), r.Digest).Scan(&busy)
	if e != nil {
		return e
	}
	if busy {
		return SupplyConflict()
	}
	return nil
}

// SupplyRecord is source-local. Owner and Business each persist a private
// ledger in their own database. Only the projection goes to clients.
type SupplyRecord struct {
	Order                         SupplyOrder
	Grant                         ManagedGrant
	Principal, Authority, Creator ids.ID
	Line                          *int
}

type SupplyReview struct {
	Usage   int64  `json:"usage_minutes,omitempty"`
	Version int64  `json:"version"`
	Digest  string `json:"digest"`
	Action  string `json:"action"`
	Reason  string `json:"reason,omitempty"`
}

func ProposeSupply(principal, authority, creator ids.ID, in SupplyInput, budget *ids.ID, line *int) SupplyRecord {
	id := ids.New()
	g := ManagedGrant{Command: id, Assignment: id, Manager: creator, Actor: creator, Property: in.Property, Terms: in.Terms, Action: in.Action}
	raw, _ := json.Marshal([]any{principal, authority, budget, line, g})
	g.Digest = security.SHA256Hex(raw)
	rec := DelegatedSupply(principal, authority, g)
	rec.Order.Direct = true
	rec.Order.State = "PENDING"
	rec.Order.Budget = budget
	rec.Line = line
	return rec
}
func DelegatedSupply(principal, authority ids.ID, g ManagedGrant) SupplyRecord {
	return SupplyRecord{Order: SupplyOrder{ID: g.Command, Version: 1, Property: g.Property, Action: g.Action, Terms: g.Terms, Digest: g.Digest, State: "AUTHORIZED"}, Grant: g, Principal: principal, Authority: authority, Creator: g.Actor}
}
func (s *SupplyRecord) Review(r SupplyReview, approval ids.ID, now time.Time) error {
	o := &s.Order
	if r.Usage < 0 || r.Usage != 0 && r.Action != "RETURN_RENTAL" {
		return SupplyConflict()
	}
	if o.Version != r.Version {
		return SupplyConflict()
	}
	if r.Action == "PAY" {
		if o.Action == ManagedRental && (o.Provider == nil || o.Provider.State != "PAYMENT_PENDING" || o.Pending != nil) || o.PaymentApproval != nil || approval.ValidateV7() != nil || o.Provider == nil || o.Provider.Invoice == nil || !o.Provider.Invoice.Valid(*o) || o.Provider.Invoice.Digest != r.Digest || !o.Provider.Invoice.Expires.After(now) {
			return SupplyConflict()
		}
		o.PaymentApproval = &approval
		o.PaymentDigest = r.Digest
	} else if r.Action == "AUTHORIZE" {
		if o.State != "PENDING" || !o.Direct || o.Digest != r.Digest || approval.ValidateV7() != nil || !o.Terms.Deadline.After(now) {
			return SupplyConflict()
		}
		s.Grant.Approval = approval
		o.State = "AUTHORIZED"
	} else {
		d, e := o.Decide(r.Action, r.Digest, r.Reason, now)
		if e != nil {
			return e
		}
		d.Usage = r.Usage
		o.Pending = &d
		s.Grant.Decision = &d
	}
	o.Version++
	return nil
}
func (s *SupplyRecord) Observe(p SupplyStatus, version int64, now time.Time) error {
	o := &s.Order
	if o.Version != version || p.Digest != o.Digest || p.Command != o.ID || o.State == "PENDING" || o.Provider != nil && p.Version < o.Provider.Version || !currentSupplyInvoice(*o, p) || !currentSupplyClaim(*o, p) {
		return SupplyConflict()
	}
	// Do not resurrect a hold after a terminal observation released its cap.
	if o.Provider != nil && (o.State == "CANCELLED" || o.State == "EXPIRED") && len(o.Provider.Deliveries) == 0 && o.Provider.Booking == nil && o.Provider.Invoice == nil &&
		((p.State != "CANCELLED" && p.State != "EXPIRED") || len(p.Deliveries) > 0 || p.Booking != nil || p.Invoice != nil) {
		return SupplyConflict()
	}
	if o.Pending != nil && p.Version > o.Pending.Version {
		o.Pending = nil
		s.Grant.Decision = nil
	}
	o.Provider = &p
	o.State = p.State
	o.Observed = &now
	o.Version++
	return nil
}
func (s SupplyRecord) Write(ctx context.Context, tx pgx.Tx, actor ids.ID) error {
	o := s.Order
	if o.Terms.Claim != "" && (o.Version == 1 || o.Direct && o.Version == 2) {
		if e := s.bindClaim(ctx, tx); e != nil {
			return e
		}
	}
	var approval *ids.ID
	if !s.Grant.Approval.IsZero() {
		approval = &s.Grant.Approval
	}
	if o.Version == 1 {
		_, e := tx.Exec(ctx, `INSERT INTO property_supply_orders(id,principal_id,property_id,authority_id,created_by,approval_id,budget_id,budget_line_no,amount_minor,grant_data,projection,version,state)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,1,$12)`, o.ID, s.Principal, o.Property, s.Authority, s.Creator, approval, o.Budget, s.Line, o.Terms.Amount, s.Grant, o, o.State)
		if e != nil {
			return e
		}
	} else {
		tag, e := tx.Exec(ctx, `UPDATE property_supply_orders SET grant_data=$3,projection=$4,version=version+1,state=$5,approval_id=$6,updated_at=clock_timestamp()
 ,sync_after=clock_timestamp()+interval '2 minutes',sync_failures=0 WHERE id=$1 AND principal_id=$2 AND version=$7`, o.ID, s.Principal, s.Grant, o, o.State, approval, o.Version-1)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return SupplyConflict()
		}
	}
	_, e := tx.Exec(ctx, "INSERT INTO property_supply_history(order_id,version,actor_id,state,projection) VALUES($1,$2,$3,$4,$5)", o.ID, o.Version, actor, o.State, o)
	return e
}
func LoadSupply(ctx context.Context, tx pgx.Tx, principal, id ids.ID, lock bool) (SupplyRecord, error) {
	sql := "SELECT principal_id,authority_id,created_by,budget_line_no,grant_data,projection FROM property_supply_orders WHERE id=$1 AND principal_id=$2"
	if lock {
		sql += " FOR UPDATE"
	}
	var rec SupplyRecord
	e := tx.QueryRow(ctx, sql, id, principal).Scan(&rec.Principal, &rec.Authority, &rec.Creator, &rec.Line, &rec.Grant, &rec.Order)
	if errors.Is(e, pgx.ErrNoRows) {
		e = apperrors.NotFound("SUPPLY_NOT_FOUND", "No accessible supply order.")
	}
	return rec, e
}
func ListSupply(ctx context.Context, tx pgx.Tx, principal, property, cursor ids.ID) ([]SupplyOrder, error) {
	var before *ids.ID
	if !cursor.IsZero() {
		before = &cursor
	}
	rows, e := tx.Query(ctx, `SELECT projection FROM property_supply_orders WHERE principal_id=$1 AND property_id=$2 AND ($3::uuid IS NULL OR id<$3) ORDER BY id DESC LIMIT 50`, principal, property, before)
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, pgx.RowTo[SupplyOrder])
}
