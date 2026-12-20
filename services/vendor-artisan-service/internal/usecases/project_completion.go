package usecases

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

const projectWorkmanship = `jsonb_build_object('warranty_id',pw.warranty_id,'booking_id',pw.booking_id,
 'terms',pw.terms,'starts_at',pw.starts_at,'ends_at',pw.ends_at)`

// The signed Professional caller checks its current principal/inspector or
// property source. Re-read the approved schedule before disclosing outcomes.
func (s *svc) projectCompletion(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	ctx := r.Context()
	plan, e := s.approvedSchedule(ctx, id, r.URL.Query().Get("digest"))
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	out, e := s.verifiedProjectOutcome(ctx, plan)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, out)
}

// After handover the original proposal route is closed. An authenticated
// source can still present its accepted schedule to compare the stored
// receipt against the identical independently derived Provider outcome.
func (s *svc) verifiedProjectOutcome(ctx context.Context, plan domainkit.ProjectSchedule) (domainkit.ProjectOutcome, error) {
	g := plan.Grant
	rows, e := s.rt.Pool.Query(ctx, `SELECT m.payload || COALESCE((SELECT jsonb_build_object('invoice_matches',jsonb_agg(r.payload ORDER BY r.order_id))
 FROM project_invoice_readback r WHERE r.request_id=m.id AND r.payload->>'receipt_digest' IS NOT NULL HAVING count(*)>0),'{}'::jsonb)
 || coalesce((SELECT jsonb_build_object('workmanship',`+projectWorkmanship+`)
 FROM project_trade_warranties pw WHERE pw.request_id=m.id AND pw.booking_id=(m.payload->>'booking_id')::uuid),'{}'::jsonb)
 FROM provider_project_outcomes m
 WHERE contract_id=$1 AND source_domain=$2 AND grant_id=$3 AND contractor=$4 AND inspector=$5 AND digest=$6
 UNION ALL SELECT payload FROM project_equipment_outcomes
 WHERE contract_id=$1 AND source_domain=$2 AND grant_id=$3 AND contractor=$4 AND inspector=$5 AND digest=$6`, g.Contract, g.Source, g.ID, g.Contractor, g.Inspector, plan.Digest)
	if e != nil {
		return domainkit.ProjectOutcome{}, e
	}
	defer rows.Close()
	byLine := map[ids.ID]domainkit.ProjectLineOutcome{}
	for rows.Next() {
		var x domainkit.ProjectLineOutcome
		if e = rows.Scan(&x); e != nil {
			return domainkit.ProjectOutcome{}, e
		}
		byLine[x.Line] = x
	}
	if e = rows.Err(); e != nil {
		return domainkit.ProjectOutcome{}, e
	}
	out := domainkit.ProjectOutcome{Grant: g.ID, Contract: g.Contract, Schedule: plan.Digest, DesignDigest: g.DesignDigest, Currency: g.Currency}
	for _, line := range plan.Lines {
		x, ok := byLine[line.ID]
		if !ok || x.Amount > line.Ceiling {
			return domainkit.ProjectOutcome{}, staleProject()
		}
		out.Total += x.Amount
		out.Lines = append(out.Lines, x)
	}
	out.Digest = out.ComputeDigest()
	if len(byLine) != len(plan.Lines) || !out.Valid(plan, s.rt.Now()) {
		return domainkit.ProjectOutcome{}, staleProject()
	}
	return out, nil
}
