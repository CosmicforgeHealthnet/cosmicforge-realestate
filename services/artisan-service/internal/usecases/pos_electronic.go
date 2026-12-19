package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

// A device/local ID identifies a single sale across cash, offline and electronic tenders.
func lockPOSLocal(ctx context.Context, tx pgx.Tx, c posCart, electronic bool) error {
	if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", c.Device.String()+":"+c.Local.String()); e != nil {
		return e
	}
	sql := "SELECT EXISTS(SELECT FROM vendor_pos_charges WHERE device_id=$1 AND local_id=$2)"
	if electronic {
		sql = "SELECT EXISTS(SELECT FROM vendor_pos_receipts WHERE device_id=$1 AND local_id=$2 AND mode<>'ELECTRONIC')"
	}
	var conflict bool
	if e := tx.QueryRow(ctx, sql, c.Device, c.Local).Scan(&conflict); e != nil {
		return e
	}
	if conflict {
		return posChanged()
	}
	return nil
}

const posChargeSelect = `SELECT c.id,c.digest,c.workspace_id,c.lines,c.goods_minor,c.expires_at,c.state,coalesce(c.terms_digest,''),c.refunded_minor,
 (SELECT number FROM vendor_pos_receipts WHERE id=c.id) FROM vendor_pos_charges c `

func scanCharge(row pgx.Row) (domainkit.POSCharge, error) {
	var c domainkit.POSCharge
	e := row.Scan(&c.Payment, &c.Agreement, &c.Seller, &c.Lines, &c.Goods, &c.Expires, &c.State, &c.Terms, &c.Refunded, &c.Receipt)
	return c, posError(e)
}

func chargeResult(ctx context.Context, tx pgx.Tx, id ids.ID, status int, action string) (domainkit.Change, error) {
	c, e := scanCharge(tx.QueryRow(ctx, posChargeSelect+" WHERE c.id=$1", id))
	return domainkit.Change{Body: c, Status: status, Audit: posAudit(action, "pos_charge", id)}, e
}

const posRegisterJoin = ` JOIN vendor_pos_shifts st ON st.id=c.shift_id JOIN provider_workspaces w ON w.id=c.workspace_id `

func (s *svc) readCharge(buyer bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		ctx := r.Context()
		actor := domainkit.ActorID(ctx)
		query := posChargeSelect + posRegisterJoin + ` WHERE c.id=$1 AND (w.created_by=$2 OR st.cashier=$2 AND EXISTS(
 SELECT FROM provider_staff g JOIN vendor_pos_registers pr ON pr.id=st.register_id
 WHERE g.id=st.membership_id AND g.account_id=$2 AND g.warehouse_id=pr.warehouse_id AND g.state='ACTIVE' AND 'VENDOR_CASHIER'=ANY(g.permissions)))`
		if buyer {
			if !signedBuyer(ctx, actor) {
				domainkit.Fail(w, r, posMissing())
				return
			}
			query = posChargeSelect + " WHERE c.id=$1 AND c.buyer_ref=$2 AND c.state<>'AWAITING_APPROVAL'"
		}
		c, e := scanCharge(s.rt.Pool.QueryRow(ctx, query, id, actor))
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		domainkit.Data(w, 200, c)
	}
}

func (s *svc) createCharge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Cart  posCart `json:"cart"`
		Buyer ids.ID  `json:"buyer_ref"`
	}
	var q domainkit.CommerceQuote
	var checks saleChecks
	var digest string
	pre := func(ctx context.Context) error {
		c := in.Cart
		if c.Mode != "ELECTRONIC" || c.Discount != 0 || c.Tax != nil || in.Buyer.ValidateV7() != nil {
			return apperrors.InvalidRequest("Specify an online buyer and the undiscounted register basket. Payment determines tax.")
		}
		c.Mode = "CASH"
		if e := c.validate(false); e != nil {
			return e
		}
		if _, e := shiftAccess(ctx, s.rt.Pool, c.Shift, false); e != nil {
			return e
		}
		raw, _ := json.Marshal(in)
		digest = security.SHA256Hex(raw)
		q.Expires = s.rt.Now().UTC().Add(10 * time.Minute)
		for _, line := range c.Items {
			q.Lines = append(q.Lines, domainkit.QuotedLine{CommerceLine: line.CommerceLine})
		}
		var e error
		checks, e = s.verifySale(ctx, q)
		return e
	}
	s.rt.CommandWithPre(w, r, "pos.electronic", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		c := in.Cart
		a, e := shiftAccess(ctx, tx, c.Shift, true)
		if e != nil {
			return domainkit.Change{}, e
		}
		actor := domainkit.ActorID(ctx)
		var valid bool
		e = tx.QueryRow(ctx, `SELECT state='OPEN' AND opened_at<=$4 AND $4<=clock_timestamp()
 FROM vendor_pos_shifts WHERE id=$1 AND cashier=$2 AND device_id=$3 AND membership_id IS NOT DISTINCT FROM $5::uuid FOR UPDATE`, c.Shift, actor, c.Device, c.Occurred, a.Member).Scan(&valid)
		if e != nil {
			return domainkit.Change{}, posError(e)
		}
		if e = lockPOSLocal(ctx, tx, c, true); e != nil {
			return domainkit.Change{}, e
		}
		var id ids.ID
		var prior string
		e = tx.QueryRow(ctx, "SELECT id,digest FROM vendor_pos_charges WHERE device_id=$1 AND local_id=$2", c.Device, c.Local).Scan(&id, &prior)
		if e == nil {
			if prior != digest {
				return domainkit.Change{}, posChanged()
			}
			return chargeResult(ctx, tx, id, 200, "read")
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, e
		}
		if e = requireIntake(ctx, tx, vendorRole, a.Workspace); e != nil {
			return domainkit.Change{}, e
		}
		if !valid || checks.validUntil.Before(q.Expires) {
			return domainkit.Change{}, posChanged()
		}
		lines, e := c.price(ctx, tx, a, q, checks)
		if e != nil {
			return domainkit.Change{}, e
		}
		id = ids.New()
		_, e = tx.Exec(ctx, `INSERT INTO vendor_pos_charges(id,shift_id,workspace_id,device_id,local_id,buyer_ref,digest,cart,lines,goods_minor,expires_at,state,next_check)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'AWAITING_APPROVAL',$11)`, id, c.Shift, a.Workspace, c.Device, c.Local, in.Buyer, digest, c, lines, c.Amount, q.Expires)
		if e != nil {
			return domainkit.Change{}, e
		}
		for _, line := range c.Items {
			h := ids.New()
			tag, e := tx.Exec(ctx, `INSERT INTO vendor_stock_reservations(id,lot_id,qty,created_by,expires_at,state)
 SELECT $1,id,$3::text::numeric,$4,$5,'HELD' FROM vendor_stock_lots WHERE id=$2 AND (expires_at IS NULL OR expires_at>$5)`, h, line.Lot, line.Quantity, actor, q.Expires)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, staleSale()
			}
			if _, e = tx.Exec(ctx, "INSERT INTO vendor_pos_charge_holds(charge_id,reservation_id) VALUES($1,$2)", id, h); e != nil {
				return domainkit.Change{}, e
			}
			if _, e = tx.Exec(ctx, `INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,actor_id)
 SELECT $1,lot_id,id,'HOLD',qty,$3 FROM vendor_stock_reservations WHERE id=$2`, ids.New(), h, actor); e != nil {
				return domainkit.Change{}, e
			}
		}
		return chargeResult(ctx, tx, id, 201, "reserved")
	})
}

func (s *svc) chargeEarnings(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Digest string `json:"agreement_digest"`
	}
	var c domainkit.POSCharge
	var checks saleChecks
	var q domainkit.CommerceQuote
	var wallet earningWallet
	var proof financialAttestation
	pre := func(ctx context.Context) error {
		actor := domainkit.ActorID(ctx)
		if e := requireStaffStepUp(ctx, s.rt.Pool); e != nil {
			return e
		}
		c, e = scanCharge(s.rt.Pool.QueryRow(ctx, posChargeSelect+posRegisterJoin+` WHERE c.id=$1 AND w.created_by=$2 AND st.state='OPEN' AND c.state='AWAITING_APPROVAL' AND c.expires_at>clock_timestamp()`, id, actor))
		if e != nil {
			return e
		}
		if input.Digest != c.Agreement {
			return posChanged()
		}
		q = domainkit.CommerceQuote{Lines: c.Lines, Expires: c.Expires}
		checks, e = s.verifySale(ctx, q)
		if e != nil {
			return e
		}
		if s.payment == nil || s.verify == nil {
			return apperrors.Unavailable("Payment or verification is unavailable.")
		}
		legal := checks.scopes[0]
		for _, sc := range checks.scopes {
			if sc.Workspace != c.Seller || sc.LegalProof != legal.LegalProof {
				return staleSale()
			}
		}
		if checks.validUntil.Before(c.Expires) {
			return staleSale()
		}
		return s.registerVendorEarnings(ctx, legal, c.Seller, id, c.Expires, c.Goods, "pos:"+id.String(), "GOODS", c.Agreement, &wallet, &proof)
	}
	s.rt.CommandWithPre(w, r, "pos.earnings", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		if e := checks.lock(ctx, tx, q); e != nil {
			return domainkit.Change{}, e
		}
		tag, e := tx.Exec(ctx, `UPDATE vendor_pos_charges c SET state='READY',approved_by=$2,wallet_ref=$3,proof_ref=$4
 FROM provider_workspaces w WHERE c.id=$1 AND w.id=c.workspace_id AND w.created_by=$2 AND c.state='AWAITING_APPROVAL' AND c.expires_at>clock_timestamp()`, id, domainkit.ActorID(ctx), wallet.ID, proof.ID)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, posChanged()
		}
		return chargeResult(ctx, tx, id, 200, "approved")
	})
}
