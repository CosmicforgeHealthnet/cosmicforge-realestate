package domainkit

import (
	"context"
	"errors"
	"reflect"
	"time"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The worker reads signed provider and Payment observations and can request
// a protected allocation for a verified, funded and already approved invoice.
// It cannot authorize spend or release funds. A short claim prevents duplicate polling without
// holding a database connection across either service boundary.
type SupplyPoller struct {
	Pool              *pgxpool.Pool
	Provider, Payment *httpx.Client
	Domain            platform.Domain
	Entity            string
	Commit            func(ctx context.Context, s SupplyRecord) error
	Now               func() time.Time
}

// An expired, unobserved grant is no longer authority to submit a new
// purchase. It still represents a possible obligation until Provider
// confirms the outcome of an earlier request.
func (o SupplyOrder) UnusedGrantExpired(now time.Time) bool {
	return o.State == "GRANT_EXPIRED" || o.State == "AUTHORIZED" && o.Provider == nil && o.Pending == nil && o.Payment == nil && !o.Terms.Deadline.After(now)
}

func (p SupplyPoller) Refresh(ctx context.Context, limit int) error {
	if p.Provider == nil || limit <= 0 {
		return nil
	}
	if p.Domain != platform.DomainBusinessOperations && p.Domain != platform.DomainIndividualOwner {
		return SupplyConflict()
	}
	rows, e := p.Pool.Query(ctx, `UPDATE property_supply_orders SET sync_after=clock_timestamp()+
 CASE WHEN state='GRANT_EXPIRED' THEN interval '6 hours'
 WHEN state IN ('ACCEPTED','CLOSED') AND updated_at<=clock_timestamp()-interval '30 days' THEN interval '1 day'
 ELSE interval '2 minutes' END
 WHERE id IN (SELECT id FROM property_supply_orders WHERE sync_after<=clock_timestamp()
 AND state NOT IN ('PENDING','CANCELLED','DECLINED','WITHDRAWN','EXPIRED','CLAIM_CLOSED','CLAIM_DISPUTED')
 AND (state NOT IN ('ACCEPTED','CLOSED') OR updated_at>clock_timestamp()-interval '30 days' OR projection ? 'payment')
 ORDER BY sync_after,id LIMIT $1 FOR UPDATE SKIP LOCKED)
 RETURNING principal_id,grant_data,projection`, min(limit, 8))
	if e != nil {
		return e
	}
	batch, e := pgx.CollectRows(rows, func(row pgx.CollectableRow) (SupplyRecord, error) {
		var item SupplyRecord
		e := row.Scan(&item.Principal, &item.Grant, &item.Order)
		return item, e
	})
	if e != nil {
		return e
	}
	var failures []error
	for _, s := range batch {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		req, cancel := context.WithTimeout(requestcontext.WithActor(ctx, requestcontext.Actor{}), 8*time.Second)
		version := s.Order.Version
		changed, err := p.read(req, &s)
		cancel()
		if err != nil {
			// Unavailable participants never imply cancellation or payment.
			if _, e = p.Pool.Exec(ctx, `UPDATE property_supply_orders SET sync_after=clock_timestamp()+CASE WHEN state='GRANT_EXPIRED' THEN interval '6 hours'
 WHEN state IN ('ACCEPTED','CLOSED') AND updated_at<=clock_timestamp()-interval '30 days' THEN interval '1 day'
 ELSE interval '2 minutes'*least(sync_failures+1,30) END,sync_failures=sync_failures+1 WHERE id=$1 AND version=$2`, s.Order.ID, version); e != nil {
				failures = append(failures, e)
			}
			continue
		}
		if changed {
			if e = p.Commit(ctx, s); e != nil {
				failures = append(failures, e)
			}
			continue
		}
		if _, e = p.Pool.Exec(ctx, "UPDATE property_supply_orders SET last_checked_at=clock_timestamp(),sync_failures=0 WHERE id=$1 AND version=$2", s.Order.ID, version); e != nil {
			failures = append(failures, e)
		}
	}
	return errors.Join(failures...)
}
func (p SupplyPoller) read(ctx context.Context, s *SupplyRecord) (bool, error) {
	o := s.Order
	dispatch := ManagedDispatch{Source: "OWNER", Command: o.ID}
	if p.Domain == platform.DomainBusinessOperations {
		dispatch.Source = "BUSINESS"
		dispatch.Organisation = &s.Principal
	}
	// Only a directly authorized tender award may be resubmitted.
	// The provider requires a fresh signed grant and the original command key.
	expired := o.UnusedGrantExpired(p.Now())
	submit := !expired && o.Direct && o.State == "AUTHORIZED" && o.Action == ManagedPurchase && o.Terms.RFQ != nil && o.Provider == nil && o.Pending == nil
	status, e := reconcileSupply(ctx, p.Provider, dispatch, o, submit)
	if e != nil && expired && o.State == "AUTHORIZED" {
		// The deadline alone ends permission to submit, even during an outage.
		// Never infer that a missing receipt means cancellation or a free budget.
		s.Order.State = "GRANT_EXPIRED"
		s.Order.Version++
		return true, nil
	}
	if e != nil {
		return false, e
	}
	if o.Payment != nil {
		payment, e := s.reconcileSupplyPayment(ctx, p.Payment, p.Domain, p.Entity, true)
		if e != nil {
			return false, e
		}
		s.Order.Payment = &payment
	}
	if o.Provider != nil && reflect.DeepEqual(*o.Provider, status) && reflect.DeepEqual(o.Payment, s.Order.Payment) {
		return false, nil
	}
	return true, s.Observe(status, o.Version, p.Now())
}

// WriteObservation runs under the source worker transaction. Concurrent
// human decisions take priority over a read started at an older version.
func (s SupplyRecord) WriteObservation(ctx context.Context, tx pgx.Tx, service platform.Service) (bool, error) {
	o := s.Order
	tag, e := tx.Exec(ctx, `UPDATE property_supply_orders SET grant_data=$3,projection=$4,version=version+1,state=$5,updated_at=clock_timestamp(),
 last_checked_at=clock_timestamp(),sync_failures=0 WHERE id=$1 AND principal_id=$2 AND version=$6`, o.ID, s.Principal, s.Grant, o, o.State, o.Version-1)
	if e != nil || tag.RowsAffected() != 1 {
		return false, e
	}
	_, e = tx.Exec(ctx, "INSERT INTO property_supply_history(order_id,version,actor_service,state,projection) VALUES($1,$2,$3,$4,$5)", o.ID, o.Version, string(service), o.State, o)
	return e == nil, e
}
