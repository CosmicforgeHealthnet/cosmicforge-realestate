package usecases

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) reserveReturnCollection(ctx context.Context, tx pgx.Tx, id ids.ID, in domainkit.BuyerReturn) error {
	c := in.Collection
	if c == nil {
		return nil
	}
	if !c.Valid(s.rt.Now()) || !pickupCode.MatchString(c.Code) {
		return returnConflict()
	}
	tag, e := tx.Exec(ctx, `INSERT INTO vendor_return_collections(return_id,starts_at,ends_at,state,pickup_ref,code_hash)
 SELECT $1,$2,$3,'REQUESTED',$4,$5
 FROM vendor_returns r JOIN vendor_order_lines l ON l.id=r.line_id JOIN vendor_seller_orders o ON o.id=l.order_id
 LEFT JOIN vendor_checkout_addresses a ON a.hold_id=o.hold_id
 WHERE r.id=$1 AND (a.hold_id IS NULL OR a.recipient_ref=$4)
 AND $3::timestamptz>clock_timestamp() ON CONFLICT DO NOTHING`, id, c.Start, c.End, c.Pickup, hashCode(c.Code))
	if e == nil && tag.RowsAffected() != 1 {
		return returnConflict()
	}
	return e
}

type collectionDecision struct {
	Action string  `json:"collection_action,omitempty"`
	Code   string  `json:"collection_code,omitempty"`
	Proof  *ids.ID `json:"collection_proof_ref,omitempty"`
}

func collectionTransition(ctx context.Context, tx pgx.Tx, id ids.ID, action string, in *collectionDecision) error {
	var state string
	e := tx.QueryRow(ctx, `SELECT state FROM vendor_return_collections WHERE return_id=$1 FOR UPDATE`, id).Scan(&state)
	if errors.Is(e, pgx.ErrNoRows) || e == nil && (state == "DECLINED" || state == "EXPIRED") {
		if in.Action != "" || in.Code != "" || in.Proof != nil {
			return returnConflict()
		}
		return nil
	}
	if e != nil {
		return e
	}
	if e = requireStaffStepUp(ctx, tx); e != nil {
		return e
	}
	switch {
	case action == "authorize" && state == "REQUESTED" && in.Code == "" && in.Proof == nil && (in.Action == "BOOK" || in.Action == "DECLINE"):
		tag, e := tx.Exec(ctx, `UPDATE vendor_return_collections SET state=CASE WHEN $2 THEN 'BOOKED' ELSE 'DECLINED' END,
 pickup_ref=CASE WHEN $2 THEN pickup_ref END,code_hash=CASE WHEN $2 THEN code_hash END
 WHERE return_id=$1 AND (NOT $2::boolean OR ends_at>clock_timestamp())`, id, in.Action == "BOOK")
		if e == nil && tag.RowsAffected() != 1 {
			return returnConflict()
		}
		return e
	case action == "receive" && state == "BOOKED" && in.Action == "" && pickupCode.MatchString(in.Code) && in.Proof != nil && in.Proof.ValidateV7() == nil:
		tag, e := tx.Exec(ctx, `UPDATE vendor_return_collections SET state='COLLECTED',code_hash=NULL,pickup_ref=NULL,proof_ref=$3
 WHERE return_id=$1 AND code_hash=$2 AND starts_at<=clock_timestamp() AND ends_at>clock_timestamp()
 AND NOT EXISTS(SELECT FROM vendor_return_collections WHERE proof_ref=$3)`, id, hashCode(in.Code), in.Proof)
		if database.IsUniqueViolation(e, "vendor_return_collections_proof_ref_key") || e == nil && tag.RowsAffected() != 1 {
			return returnConflict()
		}
		in.Code = ""
		return e
	}
	return returnConflict()
}

func (s *svc) returnCollection(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	id, e := pathID(r)
	if e == nil {
		e = requireStaffStepUp(ctx, s.rt.Pool)
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var out struct {
		Pickup ids.ID    `json:"pickup_ref"`
		Start  time.Time `json:"starts_at"`
		End    time.Time `json:"ends_at"`
	}
	e = s.rt.Pool.QueryRow(ctx, `SELECT c.pickup_ref,c.starts_at,c.ends_at FROM vendor_return_collections c
 JOIN vendor_returns r ON r.id=c.return_id JOIN vendor_order_lines l ON l.id=r.line_id
 JOIN vendor_seller_orders o ON o.id=l.order_id JOIN provider_workspaces w ON w.id=o.workspace_id
 WHERE c.return_id=$1 AND w.created_by=$2 AND w.closed_at IS NULL AND c.state='BOOKED'
 AND r.state='AUTHORIZED' AND c.ends_at>clock_timestamp()`, id, domainkit.ActorID(ctx)).Scan(&out.Pickup, &out.Start, &out.End)
	if errors.Is(e, pgx.ErrNoRows) {
		e = missingReturn()
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, http.StatusOK, out)
}
