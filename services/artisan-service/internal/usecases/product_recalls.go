package usecases

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

type recallScope struct {
	ID      ids.ID `json:"recall_id"`
	Product ids.ID `json:"product_id"`
	Version int64  `json:"product_version"`
	Reason  string `json:"reason"`
}

func (s *svc) recallEvent(ctx context.Context, tx pgx.Tx, rec recallScope, state string) error {
	return s.emit(ctx, tx, "artisan.product_recall.changed.v1", "product_recall", rec.ID, map[string]any{"product_id": rec.Product, "product_version": rec.Version, "state": state})
}

// Stop every version immediately, even when Admin is offline.
func (s *svc) reportRecall(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in struct {
		Version int64  `json:"version"`
		Reason  string `json:"reason"`
	}
	s.rt.Command(w, r, "vendor.product.recall", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		p, e := scanProduct(tx.QueryRow(ctx, productQuery+" AND p.id=$2 FOR UPDATE OF p", actor, id))
		if e != nil {
			return domainkit.Change{}, e
		}
		reason := strings.TrimSpace(in.Reason)
		if len(reason) < 10 || len(reason) > 1000 {
			return domainkit.Change{}, apperrors.InvalidRequest("Describe the safety issue in 10 to 1000 bytes.")
		}
		if p.Version != in.Version || p.Recall != "" {
			return domainkit.Change{}, apperrors.Conflict("RECALL_CHANGED", "Refresh the product and review its safety status.")
		}
		rec := recallScope{ids.New(), id, p.Version, reason}
		_, e = tx.Exec(ctx, `INSERT INTO vendor_recall_cases(id,product_id,product_version,reported_by,reason,state) VALUES($1,$2,$3,$4,$5,'PENDING')`, rec.ID, id, p.Version, actor, reason)
		if e != nil {
			return domainkit.Change{}, e
		}
		p.Recall = "PENDING"
		if _, e = tx.Exec(ctx, "UPDATE vendor_products SET recall_state='PENDING',updated_at=now() WHERE id=$1", id); e != nil {
			return domainkit.Change{}, e
		}
		return domainkit.Change{Body: p, Audit: &audit.Event{Action: "product.recall_reported", TargetType: "product", TargetID: id}}, s.recallEvent(ctx, tx, rec, p.Recall)
	})
}

func (s *svc) syncRecalls(ctx context.Context) error {
	if s.admin == nil {
		return nil
	}
	rows, err := s.rt.Pool.Query(ctx, `WITH due AS (SELECT id FROM vendor_recall_cases WHERE state='PENDING' AND reconcile_at<=now() ORDER BY reconcile_at LIMIT 25 FOR UPDATE SKIP LOCKED)
 UPDATE vendor_recall_cases c SET reconcile_at=now()+interval '15 seconds' FROM due WHERE c.id=due.id RETURNING c.id,c.product_id,c.product_version,c.reason`)
	if err != nil {
		return err
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[recallScope])
	if err != nil {
		return err
	}
	var problems []error
	for _, rec := range items {
		if e := s.checkRecall(ctx, rec); e != nil {
			problems = append(problems, e)
		}
	}
	return errors.Join(problems...)
}

func (s *svc) checkRecall(ctx context.Context, rec recallScope) error {
	ref := "vendor-recall:" + rec.ID.String()
	body := map[string]any{"kind": "MODERATION", "source_reference": ref, "title": "Product safety recall", "summary": "REMOVE confirms a product-wide recall. KEEP clears the precautionary block. " + rec.Reason, "attributes": map[string]any{"recall": rec}}
	if err := s.admin.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/cases", IdempotencyKey: ref, Body: body}, nil); err != nil {
		return err
	}
	var response struct{ Data moderationCase }
	if err := s.admin.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/cases/by-source", Query: url.Values{"kind": {"MODERATION"}, "reference": {ref}}}, &response); err != nil {
		return err
	}
	d := response.Data
	if d.State != "DECIDED" {
		return nil
	}
	if d.Source != string(platform.ArtisanService) || d.Reference != ref || d.Kind != "MODERATION" || d.ID.ValidateV7() != nil || d.Checker.ValidateV7() != nil || d.Maker.ValidateV7() != nil || d.Checker == d.Maker || d.Attributes.Recall != rec || (d.Outcome != "REMOVE" && d.Outcome != "KEEP") {
		return errors.New("unmatched recall decision")
	}
	state, block := "RECALLED", "RECALLED"
	if d.Outcome == "KEEP" {
		state, block = "CLEARED", ""
	}
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, `UPDATE vendor_recall_cases SET state=$2,admin_case=$3,decided_at=now() WHERE id=$1 AND state='PENDING'`, rec.ID, state, d.ID)
		if e != nil || tag.RowsAffected() == 0 {
			return e
		}
		if _, e = tx.Exec(ctx, "UPDATE vendor_products SET recall_state=$2,updated_at=now() WHERE id=$1", rec.Product, block); e != nil {
			return e
		}
		return s.recallEvent(ctx, tx, rec, state)
	})
}

func checkShipmentSafety(ctx context.Context, tx pgx.Tx, order, line, shipment ids.ID) error {
	var status string
	err := tx.QueryRow(ctx, `SELECT p.recall_state FROM vendor_order_lines l JOIN vendor_products p ON p.id=(l.snapshot->>'product_id')::uuid
 WHERE l.order_id=$1 AND (l.id=$2 OR EXISTS(SELECT FROM vendor_shipments s WHERE s.line_id=l.id AND s.id=$3)) FOR SHARE OF p`, order, line, shipment).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && status != "" {
		return shipmentConflict()
	}
	return err
}
