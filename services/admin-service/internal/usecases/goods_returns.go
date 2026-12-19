package usecases

import (
	"context"
	"errors"
	"strings"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

type returnDecision struct {
	Order      *ids.ID `json:"order_id,omitempty"`
	Allocation *ids.ID `json:"allocation_id,omitempty"`
	Agreement  string  `json:"agreement_digest,omitempty"`
	Rental     bool    `json:"rental,omitempty"`
	Return     ids.ID  `json:"return_id"`
	Case       ids.ID  `json:"admin_case_id"`
	Digest     string  `json:"digest"`
	Amount     int64   `json:"amount_minor"`
	Reviewer   ids.ID  `json:"reviewer_id"`
	Supervisor ids.ID  `json:"supervisor_id"`
	Decision   string  `json:"decision"`
}

func queueReturnDecision(ctx context.Context, tx pgx.Tx, c Case) error {
	rental := strings.HasPrefix(c.SourceReference, "rental-deposit:")
	prefix := "goods-return:"
	factory := strings.HasPrefix(c.SourceReference, "manufacturing-return:")
	if factory {
		prefix = "manufacturing-return:"
	}
	if rental {
		prefix = "rental-deposit:"
	}
	if c.Kind != "FINANCIAL_REMEDY" || c.SourceService != string(platform.ArtisanService) || !strings.HasPrefix(c.SourceReference, prefix) {
		return nil
	}
	id, err := ids.ParseV7(strings.TrimPrefix(c.SourceReference, prefix))
	digest, _ := c.Attributes["digest"].(string)
	if err != nil || len(digest) != 64 || c.AmountMinor == nil || c.Currency == nil || *c.Currency != "NGN" || c.ProposedBy == nil || c.DecidedBy == nil || *c.ProposedBy == *c.DecidedBy || c.Outcome == nil {
		return apperrors.InvalidRequest("Return decision needs the original reviewed amount and digest.")
	}
	in := returnDecision{Rental: rental, Return: id, Case: c.ID, Digest: digest, Amount: *c.AmountMinor, Reviewer: *c.ProposedBy, Supervisor: *c.DecidedBy, Decision: *c.Outcome}
	if factory {
		order, _ := c.Attributes["order_id"].(string)
		allocation, _ := c.Attributes["allocation_id"].(string)
		quote, _ := c.Attributes["quote_id"].(string)
		in.Agreement, _ = c.Attributes["agreement_digest"].(string)
		o, oe := ids.ParseV7(order)
		a, ae := ids.ParseV7(allocation)
		if oe != nil || ae != nil || quote != id.String() || len(in.Agreement) != 64 {
			return apperrors.InvalidRequest("Return decision needs the original manufacturing order, agreement and installment.")
		}
		in.Order, in.Allocation = &o, &a
	}
	_, err = tx.Exec(ctx, "INSERT INTO admin_goods_return_delivery(case_id,payload) VALUES($1,$2)", c.ID, in)
	return err
}

func (s *svc) deliverReturnDecisions(ctx context.Context) error {
	if s.deps.Payment == nil {
		return nil
	}
	rows, err := s.rt.Pool.Query(ctx, `WITH due AS (SELECT case_id FROM admin_goods_return_delivery WHERE next_attempt<=now() ORDER BY next_attempt LIMIT 25 FOR UPDATE SKIP LOCKED)
 UPDATE admin_goods_return_delivery d SET next_attempt=now()+interval '30 seconds' FROM due WHERE due.case_id=d.case_id RETURNING d.payload`)
	if err != nil {
		return err
	}
	items, err := pgx.CollectRows(rows, pgx.RowTo[returnDecision])
	if err != nil {
		return err
	}
	var problems []error
	for _, in := range items {
		var out struct {
			Data struct {
				Order      *ids.ID `json:"order_id"`
				Allocation *ids.ID `json:"allocation_id"`
				Agreement  string  `json:"agreement_digest"`
				Case       ids.ID  `json:"admin_case_id"`
				Return     ids.ID  `json:"return_id"`
				Digest     string  `json:"digest"`
				Amount     int64   `json:"amount_minor"`
				Decision   string  `json:"decision"`
			}
		}
		path := "/internal/v1/goods-return-decisions"
		factory := in.Order != nil
		if factory {
			path = "/internal/v1/manufacturing-return-decisions"
		}
		rental := in.Rental
		if rental {
			path = "/internal/v1/rental-return-decisions"
			in.Rental = false
		}
		e := s.deps.Payment.Do(ctx, httpx.Request{Method: "POST", Path: path, IdempotencyKey: "decision-" + in.Case.String(), Body: in}, &out)
		if e == nil {
			badFactory := factory && (out.Data.Order == nil || *out.Data.Order != *in.Order || in.Allocation == nil || out.Data.Allocation == nil || *out.Data.Allocation != *in.Allocation || in.Agreement != out.Data.Agreement)
			if badFactory || (rental || factory) && out.Data.Case != in.Case || out.Data.Return != in.Return || out.Data.Digest != in.Digest || out.Data.Amount != in.Amount || out.Data.Decision != in.Decision {
				e = apperrors.Unavailable("Payment decision readback mismatch.")
			} else {
				_, e = s.rt.Pool.Exec(ctx, "UPDATE admin_goods_return_delivery SET delivered_at=now(),next_attempt=NULL WHERE case_id=$1 AND delivered_at IS NULL", in.Case)
			}
		}
		if e != nil {
			problems = append(problems, e)
		}
	}
	return errors.Join(problems...)
}
