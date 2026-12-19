package usecases

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
	"net/http"
	"slices"
)

func checkCrewReceipt(t domainkit.CrewTerms, company ids.ID, b domainkit.CrewBacking) error {
	if b.Terms != t.Digest() {
		return invoiceChanged()
	}
	return checkPayableReceipt(t.Payment, t.Sheet, company, t.Amount, t.Fee, t.Tax, domainkit.DeliveryBacking{Payment: b.Payment, Job: b.Sheet, Payer: b.Payer, Amount: b.Amount, Tax: b.Tax, Fee: b.Fee, State: b.State, Intent: b.Intent, Allocation: b.Allocation, Released: b.Released, Refunded: b.Refunded, Reversed: b.Reversed, Checkout: b.Checkout})
}
func checkFreightReceipt(t domainkit.DeliveryTerms, payer ids.ID, b domainkit.DeliveryBacking) error {
	if b.Terms != t.Digest() {
		return invoiceChanged()
	}
	return checkPayableReceipt(t.Payment, t.Job, payer, t.Amount, t.Fee, t.Tax, b)
}
func checkPayableReceipt(payment, record, payer ids.ID, amount, fee, tax int64, b domainkit.DeliveryBacking) error {
	net := amount - fee - tax
	if b.Payment != payment || b.Payer != payer || b.Job != record || b.Amount != amount || b.Tax != tax || b.Fee != fee ||
		!slices.Contains([]string{"AUTHORIZED", "PENDING", "FUNDED", "RELEASED", "FAILED", "REVIEW", "REFUNDED"}, b.State) || b.Intent != nil && b.Intent.ValidateV7() != nil ||
		b.Allocation != nil && (b.Intent == nil || b.Allocation.ValidateV7() != nil) || b.Refunded < 0 || b.Refunded > amount || b.Released < 0 || b.Released > net ||
		b.Released > 0 && (b.Allocation == nil || b.State == "PENDING" || b.State == "FAILED") || b.State == "REFUNDED" && b.Refunded != amount || b.Reversed && b.State != "REVIEW" || b.Refunded > 0 && b.State != "REFUNDED" && b.State != "REVIEW" ||
		b.State == "RELEASED" && b.Released != net || (b.State == "FUNDED" || b.State == "RELEASED") && b.Allocation == nil ||
		b.State == "AUTHORIZED" && b.Intent != nil || b.State != "AUTHORIZED" && b.State != "FAILED" && b.Intent == nil || b.State != "PENDING" && b.Checkout != nil {
		return invoiceChanged()
	}
	return nil
}

func saveFreightReceipt(ctx context.Context, db querier, version int64, b domainkit.DeliveryBacking) error {
	var v int64
	e := db.QueryRow(ctx, `UPDATE provider_delivery_payments SET version=version+1,checked_at=clock_timestamp(),
 next_check=now()+CASE WHEN $3='PENDING' THEN interval '1 minute' ELSE interval '10 minutes' END,
 state=$3,intent_ref=$4,allocation_ref=$5,refunded_minor=$6,released_minor=$7
 WHERE id=$1 AND version=$2 AND terms_digest=$8 AND authorized_at IS NOT NULL
 AND (intent_ref IS NULL OR intent_ref=$4) AND (allocation_ref IS NULL OR allocation_ref=$5)
 AND (state NOT IN ('FUNDED','RELEASED','REFUNDED') OR $3 NOT IN ('PENDING','FAILED')) RETURNING version`,
		b.Payment, version, b.State, b.Intent, b.Allocation, b.Refunded, b.Released, b.Terms).Scan(&v)
	if errors.Is(e, pgx.ErrNoRows) {
		return invoiceChanged()
	}
	return e
}

// Reconcile even after release. A timeout does not imply failure and the
// worker cannot initiate a collection, release a line or approve a carrier.
func (s *svc) syncFreight(ctx context.Context) error {
	if _, e := s.rt.Pool.Exec(ctx, `UPDATE provider_delivery_payments SET state='FAILED',version=version+1
 WHERE id IN (SELECT id FROM provider_delivery_payments WHERE state='PREPARED' AND (terms->>'expires_at')::timestamptz<=now()
 ORDER BY id LIMIT 100 FOR UPDATE SKIP LOCKED)`); e != nil {
		return e
	}
	if s.payment == nil {
		return nil
	}
	rows, e := s.rt.Pool.Query(ctx, `WITH due AS(
 SELECT id FROM provider_delivery_payments WHERE state NOT IN ('PREPARED','FAILED') AND next_check<=now()
 ORDER BY next_check,id LIMIT 20 FOR UPDATE SKIP LOCKED)
 UPDATE provider_delivery_payments p SET next_check=now()+interval '1 minute' FROM due
 WHERE p.id=due.id RETURNING p.terms,p.payer_ref,p.version,p.state`)
	if e != nil {
		return e
	}
	type lease struct {
		Terms   domainkit.DeliveryTerms
		Payer   ids.ID
		Version int64
		State   string
	}
	items, e := pgx.CollectRows(rows, pgx.RowToStructByPos[lease])
	if e != nil {
		return e
	}
	var problems []error
	for _, l := range items {
		var reply struct{ Data domainkit.DeliveryBacking }
		path := "/internal/v1/delivery-collections/" + l.Terms.Payment.String()
		err := s.payment.Do(ctx, httpx.Request{Method: http.MethodGet, Path: path}, &reply)
		var remote *httpx.RemoteError
		if errors.As(err, &remote) && remote.Status == 404 && remote.Code == "DELIVERY_PAYMENT_NOT_FOUND" && l.State == "AUTHORIZED" {
			_, err = s.rt.Pool.Exec(ctx, `UPDATE provider_delivery_payments SET state='FAILED',version=version+1 WHERE id=$1 AND version=$2 AND state='AUTHORIZED' AND (terms->>'expires_at')::timestamptz<=now()`, l.Terms.Payment, l.Version)
		} else if err == nil {
			err = checkFreightReceipt(l.Terms, l.Payer, reply.Data)
			if err == nil {
				err = saveFreightReceipt(ctx, s.rt.Pool, l.Version, reply.Data)
			}
		}
		if err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}
