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
	Return     ids.ID `json:"return_id"`
	Case       ids.ID `json:"admin_case_id"`
	Digest     string `json:"digest"`
	Amount     int64  `json:"amount_minor"`
	Reviewer   ids.ID `json:"reviewer_id"`
	Supervisor ids.ID `json:"supervisor_id"`
	Decision   string `json:"decision"`
}

func queueReturnDecision(ctx context.Context, tx pgx.Tx, c Case) error {
	if c.Kind != "FINANCIAL_REMEDY" || c.SourceService != string(platform.ArtisanService) || !strings.HasPrefix(c.SourceReference, "goods-return:") {
		return nil
	}
	id, err := ids.ParseV7(strings.TrimPrefix(c.SourceReference, "goods-return:"))
	digest, _ := c.Attributes["digest"].(string)
	if err != nil || len(digest) != 64 || c.AmountMinor == nil || c.Currency == nil || *c.Currency != "NGN" || c.ProposedBy == nil || c.DecidedBy == nil || *c.ProposedBy == *c.DecidedBy || c.Outcome == nil {
		return apperrors.InvalidRequest("Return decision needs the original reviewed amount and digest.")
	}
	in := returnDecision{Return: id, Case: c.ID, Digest: digest, Amount: *c.AmountMinor, Reviewer: *c.ProposedBy, Supervisor: *c.DecidedBy, Decision: *c.Outcome}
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
				Return   ids.ID `json:"return_id"`
				Digest   string `json:"digest"`
				Amount   int64  `json:"amount_minor"`
				Decision string `json:"decision"`
			}
		}
		e := s.deps.Payment.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/goods-return-decisions", IdempotencyKey: "decision-" + in.Case.String(), Body: in}, &out)
		if e == nil {
			if out.Data.Return != in.Return || out.Data.Digest != in.Digest || out.Data.Amount != in.Amount || out.Data.Decision != in.Decision {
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
