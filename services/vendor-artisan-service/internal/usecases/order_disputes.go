package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

// These are the seller's internal fulfilment notes. They never enter the
// buyer-facing order projection, dispute evidence or outbox payloads.
func (s *svc) orderNotes(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	const owner = ` FROM vendor_seller_orders o JOIN provider_workspace_memberships m ON m.workspace_id=o.workspace_id AND m.membership='OWNER'
 JOIN provider_workspaces w ON w.id=o.workspace_id AND w.closed_at IS NULL `
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method == "GET" {
		var ok bool
		err = s.rt.Pool.QueryRow(r.Context(), "SELECT EXISTS(SELECT"+owner+"WHERE m.account_id=$1 AND o.id=$2)", domainkit.ActorID(r.Context()), id).Scan(&ok)
		if err != nil || !ok {
			if err == nil {
				err = missingOrder()
			}
			domainkit.Fail(w, r, err)
			return
		}
		s.privatePage(w, r, `SELECT n.id,jsonb_build_object('id',n.id,'order_id',n.order_id,'order_version',n.order_version,'note',n.note,'created_at',n.created_at)`+
			owner+` JOIN vendor_order_notes n ON n.order_id=o.id WHERE m.account_id=$1 AND ($2::uuid IS NULL OR n.id<$2) AND o.id=$3 ORDER BY n.id DESC LIMIT 51`, id)
		return
	}
	var in struct {
		Version int64  `json:"order_version"`
		Note    string `json:"note"`
	}
	s.rt.Command(w, r, "seller_order.note", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !jobText(in.Note) || strings.ContainsRune(in.Note, 0) {
			return domainkit.Change{}, apperrors.InvalidRequest("Supply an internal order note of 3 to 1500 characters.")
		}
		var version int64
		actor := domainkit.ActorID(ctx)
		err := tx.QueryRow(ctx, "SELECT o.version"+owner+"WHERE m.account_id=$1 AND o.id=$2 FOR SHARE OF o,m,w", actor, id).Scan(&version)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, missingOrder()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if version != in.Version {
			return domainkit.Change{}, disputeChanged()
		}
		note := ids.New()
		_, err = tx.Exec(ctx, "INSERT INTO vendor_order_notes(id,order_id,order_version,author_id,note) VALUES($1,$2,$3,$4,$5)", note, id, version, actor, strings.TrimSpace(in.Note))
		return domainkit.Change{Status: 201, Body: map[string]any{"id": note, "order_id": id, "order_version": version}, Audit: &audit.Event{Action: "seller_order.note", TargetType: "seller_order", TargetID: id}}, err
	})
}

func disputeChanged() error {
	return apperrors.Conflict("ORDER_DISPUTE_CHANGED", "Refresh the order and dispute before continuing.")
}

func (s *svc) orderDispute(w http.ResponseWriter, r *http.Request) {
	var in domainkit.BuyerOrderDispute
	pre := func(ctx context.Context) error {
		if !signedBuyer(ctx, in.Buyer) {
			return missingOrder()
		}
		if len(strings.TrimSpace(in.Detail)) < 10 || len(in.Detail) > 1500 || strings.ContainsRune(in.Detail, 0) {
			return apperrors.InvalidRequest("Describe the issue, appeal or accepted resolution in 10 to 1500 characters.")
		}
		switch in.Action {
		case "OPEN":
			if in.Case != nil || in.CaseVersion != 0 || !slices.Contains([]string{"QUALITY", "DELIVERY", "PAYMENT", "WARRANTY", "COUNTERFEIT", "FRAUD", "CONTRACT", "RETURN", "MIXED"}, in.Reason) {
				return apperrors.InvalidRequest("Choose a supported order dispute reason.")
			}
			return s.caseFiles(ctx, true, in.Evidence)
		case "APPEAL", "ACKNOWLEDGE":
			if in.Case == nil || in.Case.ValidateV7() != nil || in.CaseVersion < 1 || in.Reason != "" || len(in.Evidence) > 0 {
				return disputeChanged()
			}
		default:
			return apperrors.InvalidRequest("Choose a supported order dispute action.")
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "order_line.dispute", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var version int64
		var terms string
		err := tx.QueryRow(ctx, `SELECT o.version,o.terms_digest`+paidLine+`
 JOIN provider_workspaces w ON w.id=o.workspace_id
 WHERE o.id=$1 AND l.id=$2 AND q.buyer_ref=$3 AND q.checkout_ref=$4 AND q.id=$5 AND q.digest=$6
 AND o.state IN ('PAID','PARTIAL','COLLECTED','EXCEPTION') AND w.closed_at IS NULL
 FOR UPDATE OF o FOR SHARE OF l,pay,w`, in.Order, in.Line, in.Buyer, in.Checkout, in.Quote, in.Digest).Scan(&version, &terms)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, missingOrder()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if version != in.Version {
			return domainkit.Change{}, disputeChanged()
		}
		id := ids.New()
		if in.Case != nil {
			id = *in.Case
		}
		raw, err := json.Marshal([]any{id, terms, in})
		if err != nil {
			return domainkit.Change{}, err
		}
		digest := security.SHA256Hex(raw)
		var changed bool
		switch in.Action {
		case "OPEN":
			if in.Evidence == nil {
				in.Evidence = []ids.ID{}
			}
			tag, e := tx.Exec(ctx, `INSERT INTO vendor_order_disputes(id,line_id,order_version,reason,detail,evidence,digest,state)
 VALUES($1,$2,$3,$4,$5,$6,$7,'PENDING') ON CONFLICT(line_id,reason) DO NOTHING`, id, in.Line, in.Version, in.Reason, in.Detail, in.Evidence, digest)
			changed, err = tag.RowsAffected() == 1, e
		case "APPEAL":
			tag, e := tx.Exec(ctx, `UPDATE vendor_order_disputes SET state='APPEALED',grounds=$4,appeal_digest=$5,version=version+1,appealed_at=clock_timestamp(),next_check=now()
 WHERE id=$1 AND line_id=$2 AND version=$3 AND state='REJECTED' AND appeal_digest IS NULL`, id, in.Line, in.CaseVersion, in.Detail, digest)
			changed, err = tag.RowsAffected() == 1, e
		case "ACKNOWLEDGE":
			tag, e := tx.Exec(ctx, `UPDATE vendor_order_disputes SET state='RESOLVED',acknowledgement=$4,resolved_at=clock_timestamp(),version=version+1
 WHERE id=$1 AND line_id=$2 AND version=$3 AND state IN ('UPHELD','PARTIALLY_UPHELD')`, id, in.Line, in.CaseVersion, in.Detail)
			changed, err = tag.RowsAffected() == 1, e
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if !changed {
			return domainkit.Change{}, disputeChanged()
		}
		return s.publishDispute(ctx, tx, id)
	})
}

func (s *svc) publishDispute(ctx context.Context, tx pgx.Tx, id ids.ID) (domainkit.Change, error) {
	var out domainkit.OrderDispute
	var checkout ids.ID
	var state string
	var version int64
	err := tx.QueryRow(ctx, `UPDATE vendor_seller_orders o SET version=o.version+1
 FROM vendor_order_dispute_status d,vendor_checkout_holds h,vendor_commerce_quotes q
 WHERE d.id=$1 AND d.order_id=o.id AND h.id=o.hold_id AND q.id=h.quote_id
 RETURNING d.summary,q.checkout_ref,o.state,o.version`, id).Scan(&out, &checkout, &state, &version)
	if err != nil {
		return domainkit.Change{}, err
	}
	if err = s.orderEvent(ctx, tx, out.Order, checkout, state, version); err != nil {
		return domainkit.Change{}, err
	}
	return domainkit.Change{Body: out, Audit: &audit.Event{Action: "order_line.dispute", TargetType: "order_line", TargetID: out.Line, Changes: map[string]any{"dispute_id": out.ID, "state": out.State, "version": out.Version}}}, nil
}
