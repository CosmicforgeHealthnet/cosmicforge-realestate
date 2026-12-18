package usecases

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
	"net/url"
	"slices"
)

type disputeReview struct {
	ID, Order, Line               ids.ID
	State, Reason, Detail, Digest string
	Files                         []ids.ID
	Parent, Case                  *ids.ID
	Version                       int64
}

func (s *svc) sweepOrderDisputes(ctx context.Context) error {
	if s.admin == nil {
		return nil
	}
	rows, err := s.rt.Pool.Query(ctx, `WITH due AS (SELECT id FROM vendor_order_disputes WHERE next_check<=now()
 ORDER BY next_check,id LIMIT 20 FOR UPDATE SKIP LOCKED)
 UPDATE vendor_order_disputes d SET next_check=now()+interval '1 minute'
 FROM due,vendor_order_lines l WHERE d.id=due.id AND l.id=d.line_id
 RETURNING d.id,l.order_id,d.line_id,d.state,d.reason,coalesce(d.grounds,d.detail),coalesce(d.appeal_digest,d.digest),d.evidence,
 CASE WHEN d.state='APPEALED' THEN d.admin_case END,CASE WHEN d.state='APPEALED' THEN d.appeal_case ELSE d.admin_case END,d.version`)
	if err != nil {
		return err
	}
	batch, err := pgx.CollectRows(rows, pgx.RowToStructByPos[disputeReview])
	if err != nil {
		return err
	}
	for _, d := range batch {
		err = errors.Join(err, s.reviewOrderDispute(ctx, d))
	}
	return err
}

// Admin decides the merits only. A financial remedy always has its own
// authorization, Payment readback and stock reconciliation.
func (s *svc) reviewOrderDispute(ctx context.Context, t disputeReview) error {
	path, kind, ref := "/internal/v1/cases", "ORDER_DISPUTE", "vendor-dispute:"+t.ID.String()
	severity := "STANDARD"
	if t.Reason == "FRAUD" || t.Reason == "COUNTERFEIT" {
		severity = "URGENT"
	}
	facts := map[string]any{"role": "VENDOR", "source_kind": "ORDER_LINE", "signal": t.Reason, "provenance": map[string]string{"severity": severity}, "evidence_media_ids": t.Files}
	attrs := map[string]any{"digest": t.Digest, "order_id": t.Order, "line_id": t.Line, "facts": facts}
	body := map[string]any{"kind": kind, "source_reference": ref, "title": "Paid order dispute", "summary": t.Detail, "attributes": attrs}
	if t.Parent != nil {
		body = map[string]any{"appellant_reference": ref, "digest": t.Digest, "grounds": t.Detail}
		path, kind, ref = path+"/"+t.Parent.String()+"/appeals", "APPEAL", "appeal:"+t.Parent.String()
	}
	if t.Case == nil {
		if err := s.admin.Do(ctx, httpx.Request{Method: "POST", Path: path, IdempotencyKey: ref, Body: body}, nil); err != nil {
			return httpx.ToAppError(err)
		}
	}
	var result struct {
		Data struct {
			feedbackDecision
			Attributes struct {
				Digest    string `json:"digest"`
				Order     ids.ID `json:"order_id"`
				Line      ids.ID `json:"line_id"`
				Appellant string `json:"appellant_reference"`
			} `json:"attributes"`
		}
	}
	if err := s.admin.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/cases/by-source", Query: url.Values{"kind": {kind}, "reference": {ref}}}, &result); err != nil {
		return httpx.ToAppError(err)
	}
	d := result.Data
	if d.ID.ValidateV7() != nil || d.Source != string(platform.ArtisanService) || d.Kind != kind || d.Reference != ref || d.Attributes.Digest != t.Digest || t.Case != nil && d.ID != *t.Case ||
		t.Parent == nil && (d.Parent != nil || d.Attributes.Order != t.Order || d.Attributes.Line != t.Line) ||
		t.Parent != nil && (d.Parent == nil || *d.Parent != *t.Parent || d.ID == *t.Parent || d.Attributes.Appellant != "vendor-dispute:"+t.ID.String()) {
		return disputeChanged()
	}
	if d.State != "DECIDED" {
		if !slices.Contains([]string{"OPEN", "IN_REVIEW", "PROPOSED"}, d.State) {
			return disputeChanged()
		}
		_, err := s.rt.Pool.Exec(ctx, `UPDATE vendor_order_disputes SET admin_case=CASE WHEN state='PENDING' THEN $3 ELSE admin_case END,
 appeal_case=CASE WHEN state='APPEALED' THEN $3 ELSE appeal_case END
 WHERE id=$1 AND version=$2 AND CASE WHEN state='PENDING' THEN admin_case ELSE appeal_case END IS NULL`, t.ID, t.Version, d.ID)
		return err
	}
	if d.Version < 2 || d.Maker == nil || d.Checker == nil || *d.Maker == *d.Checker || d.Maker.ValidateV7() != nil || d.Checker.ValidateV7() != nil ||
		t.Parent == nil && !slices.Contains([]string{"UPHELD", "PARTIALLY_UPHELD", "REJECTED"}, d.Outcome) ||
		t.Parent != nil && !slices.Contains([]string{"UPHELD", "OVERTURNED"}, d.Outcome) {
		return disputeChanged()
	}
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT id FROM vendor_seller_orders WHERE id=$1 FOR UPDATE", t.Order); err != nil {
			return err
		}
		sql := `UPDATE vendor_order_disputes SET admin_case=$3,outcome=$4,state=$4,proposed_by=$5,decided_by=$6,decided_at=clock_timestamp(),version=version+1,next_check=NULL
 WHERE id=$1 AND version=$2 AND state='PENDING' AND (admin_case IS NULL OR admin_case=$3) AND digest=$7`
		if t.Parent != nil {
			sql = `UPDATE vendor_order_disputes SET appeal_case=$3,appeal_outcome=$4,state=CASE WHEN $4='OVERTURNED' THEN 'UPHELD' ELSE 'REJECTED' END,
 appeal_proposed_by=$5,appeal_decided_by=$6,appeal_decided_at=clock_timestamp(),version=version+1,next_check=NULL
 WHERE id=$1 AND version=$2 AND state='APPEALED' AND (appeal_case IS NULL OR appeal_case=$3) AND appeal_digest=$7`
		}
		tag, err := tx.Exec(ctx, sql, t.ID, t.Version, d.ID, d.Outcome, d.Maker, d.Checker, t.Digest)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		_, err = s.publishDispute(ctx, tx, t.ID)
		return err
	})
}
