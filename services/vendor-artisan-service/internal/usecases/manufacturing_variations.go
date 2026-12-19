package usecases

import (
	"context"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/jackc/pgx/v5"
)

type factoryVariation struct {
	Version       int64     `json:"version"`
	Specification string    `json:"specification_digest"`
	Finish        string    `json:"finish"`
	Sample        string    `json:"sample_reference"`
	Due           time.Time `json:"due_at"`
	Until         time.Time `json:"valid_until"`
	Reason        string    `json:"reason"`
}

// Bind the seller's proposal to the actual schedule. A later decision never
// rewrites the original design, quote, BOM, consumption or overdue history.
type factoryProposal struct {
	factoryVariation
	PriorDue   time.Time  `json:"prior_due_at"`
	PriorDelay *time.Time `json:"prior_delayed_at,omitempty"`
}

func (s *svc) proposeVariation(ctx context.Context, tx pgx.Tx, o factoryOrder, in *factoryVariation) (domainkit.Change, error) {
	if !o.Custom || (o.State != "IN_PROGRESS" && o.State != "REWORK") {
		return domainkit.Change{}, factoryConflict()
	}
	now := s.rt.Now()
	if len(in.Specification) != 64 || !jobText(in.Finish) || !jobText(in.Sample) || !jobText(in.Reason) || !in.Until.After(now) || !in.Due.After(in.Until) || in.Due.After(now.AddDate(0, 0, 730)) {
		return domainkit.Change{}, apperrors.InvalidRequest("Supply the specification digest, finish, sample, reason and a decision deadline before the proposed completion date.")
	}
	proposal := factoryProposal{factoryVariation: *in}
	err := tx.QueryRow(ctx, `UPDATE vendor_production_orders p SET pending_variation=$2,variation_until=$3
 FROM vendor_custom_orders o,vendor_manufacturing_history h
 WHERE p.order_id=$1 AND o.id=p.order_id AND h.order_id=o.id AND h.version=coalesce(p.approved_variation,o.design_version)
 AND h.digest=$4 AND p.pending_variation IS NULL AND $3::timestamptz>clock_timestamp() AND $5::timestamptz>p.starts_at
 AND (p.due_at<>$5 OR h.snapshot->>'finish'<>$6 OR h.snapshot->>'sample_reference'<>$7)
 RETURNING p.due_at,p.overdue_at`, o.ID, o.Version+1, in.Until, in.Specification, in.Due, in.Finish, in.Sample).Scan(&proposal.PriorDue, &proposal.PriorDelay)
	if errors.Is(err, pgx.ErrNoRows) {
		return domainkit.Change{}, factoryConflict()
	}
	if err != nil {
		return domainkit.Change{}, err
	}
	return s.commitFactory(ctx, tx, o, o.State, "variations", proposal, false)
}

func decideVariation(ctx context.Context, tx pgx.Tx, o factoryOrder, in *domainkit.ManufacturingVariationDecision) (string, error) {
	if in.Accept == nil || len(in.Digest) != 64 {
		return "", apperrors.InvalidRequest("Supply the proposal digest and an explicit acceptance or rejection.")
	}
	if !o.Custom || (o.State != "IN_PROGRESS" && o.State != "REWORK") {
		return "", factoryConflict()
	}
	tag, err := tx.Exec(ctx, `UPDATE vendor_production_orders p SET
 approved_variation=CASE WHEN $3 THEN pending_variation ELSE approved_variation END,
 due_at=CASE WHEN $3 THEN (h.snapshot->>'due_at')::timestamptz ELSE p.due_at END,
 overdue_at=CASE WHEN $3 AND p.due_at<>(h.snapshot->>'due_at')::timestamptz THEN NULL ELSE p.overdue_at END,
 pending_variation=NULL, variation_until=NULL
 FROM vendor_manufacturing_history h,vendor_custom_orders o,vendor_manufacturing_history spec
 WHERE p.order_id=$1 AND h.order_id=p.order_id AND h.version=p.pending_variation AND h.action='variations'
 AND h.digest=$2 AND p.variation_until>clock_timestamp() AND o.id=p.order_id AND spec.order_id=o.id
 AND spec.version=coalesce(p.approved_variation,o.design_version) AND spec.digest=h.snapshot->>'specification_digest'
 AND p.due_at=(h.snapshot->>'prior_due_at')::timestamptz`, o.ID, in.Digest, *in.Accept)
	if err == nil && tag.RowsAffected() != 1 {
		return "", factoryConflict()
	}
	return o.State, err
}

func (s *svc) expireVariations(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `SELECT o.id,o.version,o.state,h.digest FROM vendor_custom_orders o
 JOIN vendor_production_orders p ON p.order_id=o.id JOIN vendor_manufacturing_history h ON h.order_id=o.id AND h.version=p.pending_variation
 WHERE p.pending_variation IS NOT NULL AND p.variation_until<=now() ORDER BY p.variation_until,o.id LIMIT 30 FOR UPDATE OF o SKIP LOCKED`)
	if err != nil {
		return err
	}
	type expired struct {
		order  factoryOrder
		digest string
	}
	batch, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (expired, error) {
		var item expired
		err := row.Scan(&item.order.ID, &item.order.Version, &item.order.State, &item.digest)
		return item, err
	})
	if err != nil {
		return err
	}
	for _, item := range batch {
		if _, err = tx.Exec(ctx, "UPDATE vendor_production_orders SET pending_variation=NULL,variation_until=NULL WHERE order_id=$1", item.order.ID); err != nil {
			return err
		}
		if _, err = s.commitFactory(ctx, tx, item.order, item.order.State, "variation-expired", map[string]string{"digest": item.digest}, false); err != nil {
			return err
		}
	}
	return nil
}
