package customer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

type customerRecall struct {
	Event   ids.ID `json:"event_id"`
	Recall  ids.ID `json:"recall_id"`
	Product ids.ID `json:"product_id"`
	Version int64  `json:"product_version"`
	State   string `json:"state"`
}

func queueCustomerRecall(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
	var in customerRecall
	if e.AggregateType != "product_recall" || e.AggregateID.ValidateV7() != nil || e.EventID.ValidateV7() != nil || e.OccurredAt.IsZero() ||
		e.DecodePayload(&in) != nil || in.Product.ValidateV7() != nil || in.Version <= 0 {
		return events.Permanent(errors.New("invalid recall hint"))
	}
	if in.State == "PENDING" || in.State == "CLEARED" {
		return nil
	}
	if in.State != "RECALLED" {
		return events.Permanent(errors.New("unknown recall decision"))
	}
	_, err := tx.Exec(ctx, `INSERT INTO customer_recall_sources(event_id,recall_id,product_id,product_version,expires_at)
 VALUES($1,$2,$3,$4,now()+interval '30 days') ON CONFLICT(event_id) DO NOTHING`, e.EventID, e.AggregateID, in.Product, in.Version)
	return err
}

// Only the final signed recall authorizes customer matching. Revisit recent
// decisions so an allocation that settles after the alert is still covered.
func (s *svc) sweepCustomerRecalls(ctx context.Context) error {
	if s.deps.Artisans == nil {
		return nil
	}
	rows, err := s.rt.Pool.Query(ctx, `WITH due AS (SELECT event_id FROM customer_recall_sources
 WHERE next_attempt<=now() AND expires_at>now() ORDER BY next_attempt,event_id LIMIT 5 FOR UPDATE SKIP LOCKED)
 UPDATE customer_recall_sources r SET next_attempt=now()+interval '5 minutes' FROM due
 WHERE r.event_id=due.event_id RETURNING r.event_id,recall_id,product_id,product_version,'RECALLED'`)
	if err != nil {
		return err
	}
	hints, err := pgx.CollectRows(rows, pgx.RowToStructByPos[customerRecall])
	if err != nil {
		return err
	}
	for _, hint := range hints {
		var proof struct{ Data customerRecall }
		req := httpx.Request{Method: "GET", Path: "/internal/v1/vendor-artisan/product-recalls/" + hint.Recall.String() + "/notice"}
		if e := s.deps.Artisans.Do(requestcontext.WithRequestID(ctx, ids.New().String()), req, &proof); e != nil || proof.Data != hint {
			continue
		}
		if err = s.bindRecalledPurchases(ctx, hint); err != nil {
			return err
		}
	}
	return nil
}

func (s *svc) bindRecalledPurchases(ctx context.Context, h customerRecall) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT c.account_id
 FROM commerce_checkouts c JOIN domain_accounts d ON d.id=c.account_id AND d.status='ACTIVE'
 JOIN commerce_acceptances a ON a.checkout_id=c.id AND a.buyer_id=c.account_id
 JOIN commerce_collections p ON p.checkout_id=c.id AND p.quote_ref=a.id AND p.payment_state='VERIFIED_SUCCESS'
 WHERE c.state='PAID' AND p.intent_ref IS NOT NULL AND p.allocation_ref IS NOT NULL
 AND c.quote->>'checkout_ref'=c.id::text AND a.snapshot->>'checkout_id'=c.id::text
 AND a.snapshot->>'quote_digest'=c.quote->>'digest' AND a.snapshot->>'digest'=a.digest
 AND EXISTS(SELECT FROM jsonb_array_elements(c.quote->'lines') l WHERE l->>'product_id'=$1::text
 AND (l->>'product_version')::bigint BETWEEN 1 AND $2)
 AND NOT EXISTS(SELECT FROM customer_provider_alerts prev WHERE prev.resource_id=$3 AND prev.buyer_id=c.account_id AND prev.kind='RECALLED')
 ORDER BY c.account_id LIMIT 100`, h.Product.String(), h.Version, h.Recall)
		if err != nil {
			return err
		}
		buyers, err := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE customer_recall_sources SET verified_at=now(),
 next_attempt=now()+CASE WHEN $2 THEN interval '30 seconds' ELSE interval '1 hour' END WHERE event_id=$1`, h.Event, len(buyers) == 100)
		if err != nil {
			return err
		}
		for _, buyer := range buyers {
			if _, err = tx.Exec(ctx, `INSERT INTO customer_provider_alerts(event_id,recall_event_id,resource_id,event_type,kind,buyer_id,expires_at)
   VALUES($1,$2,$3,'artisan.product_recall.changed.v1','RECALLED',$4,now()+interval '24 hours') ON CONFLICT DO NOTHING`,
				ids.New(), h.Event, h.Recall, buyer); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *svc) customerRecalls(w http.ResponseWriter, r *http.Request) {
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT jsonb_build_object('recall_id',s.recall_id,'product_id',s.product_id,
 'product_version',s.product_version,'state','RECALLED','notification_state',a.state,'recorded_at',a.created_at)
 FROM customer_provider_alerts a JOIN customer_recall_sources s ON s.event_id=a.recall_event_id
 WHERE a.buyer_id=$1 AND a.kind='RECALLED' AND s.verified_at IS NOT NULL ORDER BY a.created_at DESC LIMIT 100`, domainkit.ActorID(r.Context()))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"items": list})
}
