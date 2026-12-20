package businesshttp

import (
	"context"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func (h *Handler) ReconcileSupplyOrders(ctx context.Context, limit int) error {
	worker := domainkit.SupplyPoller{Pool: h.Auth.Service.Pool, Provider: h.Suppliers, Payment: h.SupplyPayments, Domain: platform.DomainBusinessOperations, Entity: "cosmicforge-ng", Now: h.Auth.Service.Now}
	worker.Commit = func(ctx context.Context, record domainkit.SupplyRecord) error {
		return withServiceTx(ctx, h, func(ctx context.Context, tx pgx.Tx) error {
			changed, e := record.WriteObservation(ctx, tx, platform.BusinessOperationsService)
			if e != nil || !changed {
				return e
			}
			o := record.Order
			return h.opsCommit(ctx, tx, tenant{Organisation: record.Principal}, o.Property, o.ID, "supply_order", "RECONCILE", "", o.State, "finance.supply_order.changed.v1", o.Version, map[string]any{"digest": o.Digest})
		})
	}
	return errors.Join(h.recoverRFQs(ctx, limit), worker.Refresh(ctx, limit))
}

// Recover approved publications with bounded leases. No DB transaction
// crosses the supplier network call. The source only serves fresh grants.
func (h *Handler) recoverRFQs(ctx context.Context, limit int) error {
	if h.Suppliers == nil || limit <= 0 {
		return nil
	}
	pool := h.Auth.Service.Pool
	rows, e := pool.Query(ctx, `UPDATE business_supply_rfqs SET sync_after=clock_timestamp()+interval '2 minutes'
 WHERE id IN (SELECT id FROM business_supply_rfqs WHERE state='APPROVED' AND sync_after<=clock_timestamp()
 AND (grant_data->>'deadline')::timestamptz>clock_timestamp() ORDER BY sync_after,id LIMIT $1 FOR UPDATE SKIP LOCKED)
 RETURNING grant_data,state,version`, min(limit, 8))
	if e != nil {
		return e
	}
	batch, e := pgx.CollectRows(rows, func(row pgx.CollectableRow) (CorporateRFQ, error) {
		var q CorporateRFQ
		err := row.Scan(&q.Grant, &q.State, &q.Version)
		return q, err
	})
	if e != nil {
		return e
	}
	var failures []error
	for _, q := range batch {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		g := q.Grant
		req, cancel := context.WithTimeout(ctx, 8*time.Second)
		v, err := h.fetchRFQ(req, q)
		cancel()
		if err != nil {
			if _, e = pool.Exec(ctx, `UPDATE business_supply_rfqs SET sync_after=clock_timestamp()+interval '2 minutes'*least(sync_failures+1,30),sync_failures=sync_failures+1 WHERE id=$1 AND organisation_id=$2 AND version=$3`, g.ID, g.Organisation, q.Version); e != nil {
				failures = append(failures, e)
			}
			continue
		}
		e = withServiceTx(ctx, h, func(ctx context.Context, tx pgx.Tx) error {
			t := tenant{Organisation: g.Organisation}
			if err := tx.QueryRow(ctx, "SELECT state FROM organisations WHERE id=$1 FOR UPDATE", t.Organisation).Scan(&t.State); err != nil {
				return err
			}
			current, err := loadRFQ(ctx, tx, t.Organisation, g.ID, true)
			if err != nil || current.State != "APPROVED" || current.Version != q.Version || current.Grant.Digest != g.Digest {
				return err
			}
			now := h.Auth.Service.Now()
			q.Supplier, q.Observed, q.State, q.Version = v, &now, "PUBLISHED", q.Version+1
			return h.saveRFQ(ctx, tx, t, q, "APPROVED")
		})
		if e != nil {
			failures = append(failures, e)
		}
	}
	return errors.Join(failures...)
}
