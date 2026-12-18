package usecases

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

const suggestionRules = "provider-operations-3"

func localSuggestions(ctx context.Context, tx pgx.Tx, id ids.ID, filters reportFilters, owner bool) (json.RawMessage, error) {
	metrics, e := queryReport(ctx, tx, filters)
	if e != nil {
		return nil, e
	}
	var result json.RawMessage
	e = tx.QueryRow(ctx, `WITH data AS (SELECT $1::jsonb AS m),
 suggestions AS (
 SELECT 'REVIEW_STOCK' action,jsonb_build_object('sku_id',row->'sku_id','unit',row->'unit','weekly_units',row->'trailing_weekly_units','on_hand',row->'on_hand') evidence
 FROM data CROSS JOIN LATERAL jsonb_array_elements(coalesce(nullif(m#>'{vendor,inventory}','null'::jsonb),'[]')) row
 WHERE (row->>'trailing_weekly_units')::numeric>(row->>'on_hand')::numeric
 UNION ALL SELECT 'FORECAST_STOCK',jsonb_build_object('sku_id',row->'sku_id','unit',row->'unit',
 'horizon_days',7,'basis','TRAILING_SALES_RATE','sample_units',row->'sold','expected_demand',row->'trailing_weekly_units',
 'physical_stock',row->'on_hand','projected_shortfall',greatest(0,(row->>'trailing_weekly_units')::numeric-(row->>'on_hand')::numeric),
 'days_of_stock',round(7*(row->>'on_hand')::numeric/nullif((row->>'trailing_weekly_units')::numeric,0),2))
 FROM data CROSS JOIN LATERAL jsonb_array_elements(coalesce(nullif(m#>'{vendor,inventory}','null'::jsonb),'[]')) row
 WHERE (row->>'trailing_weekly_units')::numeric>0 AND $4::timestamptz BETWEEN now()-interval '1 day' AND now()
 UNION ALL SELECT 'REVIEW_SLOW_MOVERS',jsonb_build_object('skus',m#>'{vendor,slow_skus}') FROM data WHERE (m#>>'{vendor,slow_skus}')::int>0
 UNION ALL SELECT 'REVIEW_PICKUP_ROUTE',m#>'{vendor,shipments}' FROM data WHERE (m#>>'{vendor,shipments,late}')::int>0
 UNION ALL SELECT 'REVIEW_DELIVERY_ROUTE',jsonb_build_object('warehouse_id',row->'warehouse_id','region',row->'region',
 'earliest_window_end',row->'window_end','shipments',row->'shipments')
 FROM data CROSS JOIN LATERAL jsonb_array_elements(coalesce(nullif(m#>'{vendor,shipments,delivery_queue}','null'::jsonb),'[]')) row
 WHERE row->>'mode'='VENDOR' AND row->>'state'='BOOKED'
 UNION ALL SELECT 'REVIEW_DELIVERY_EXCEPTIONS',jsonb_build_object('failed',m#>'{vendor,shipments,delivery_failed}','overdue',m#>'{vendor,shipments,delivery_overdue}')
 FROM data WHERE (m#>>'{vendor,shipments,delivery_failed}')::int>0 OR (m#>>'{vendor,shipments,delivery_overdue}')::int>0
 UNION ALL SELECT 'REVIEW_UNRESOLVED_RETURNS',m#>'{vendor,returns}' FROM data WHERE (m#>>'{vendor,returns,unresolved}')::int>0
 UNION ALL SELECT 'REVIEW_SLOT_CAPACITY',m#>'{artisan,capacity}' FROM data WHERE (m#>>'{artisan,capacity,occupancy}')::numeric>=0.9
 UNION ALL SELECT 'MATCH_OPEN_JOBS',m#>'{artisan,quotes}' FROM data WHERE (m#>>'{artisan,quotes,open}')::int>0
 UNION ALL SELECT 'REVIEW_REWORK',m#>'{artisan,visits}' FROM data WHERE (m#>>'{artisan,visits,reworked}')::int>0
 UNION ALL SELECT 'REVIEW_PAYMENT_EXCEPTIONS',jsonb_build_object('components',m#>'{financial,payment_reviews}','reversed',m#>'{financial,reversed_components}') FROM data WHERE (m#>>'{financial,payment_reviews}')::int>0
 UNION ALL SELECT 'REVIEW_FINANCIAL_BASIS',jsonb_build_object('components',m#>'{financial,missing_net_basis}') FROM data WHERE (m#>>'{financial,missing_net_basis}')::int>0
 )
 SELECT jsonb_build_object('advisory_only',true,'engine','DETERMINISTIC','version',$2::text,'id',$3::uuid,'as_of',m->'as_of',
 'items',coalesce((SELECT jsonb_agg(jsonb_build_object('action',action,'evidence',evidence) ORDER BY action,evidence::text) FROM suggestions),'[]'::jsonb)) FROM data`, metrics, suggestionRules, id, filters.Until).Scan(&result)
	if e == nil && owner && (filters.View == "ARTISAN" || filters.View == "ALL") && filters.Warehouse == nil {
		return suggestCrewWindows(ctx, tx, filters, result)
	}
	return result, e
}

func (s *svc) recommendations(w http.ResponseWriter, r *http.Request) {
	var in struct {
		reportFilters
		Consent bool `json:"ai_ranking_consent"`
	}
	// Resolve the current role, branch and consent before any cached
	// response is served. Never reuse a previous warehouse's receipt.
	w.Header().Set("Cache-Control", "private, no-store")
	raw, e := httpx.ReadBody(w, r, 16384)
	if e == nil {
		e = httpx.DecodeJSONBytes(raw, &in)
	}
	if e == nil {
		e = in.normalize(s.rt.Now().UTC())
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	actor := domainkit.ActorID(r.Context())
	var consent int64
	var owner bool
	e = database.WithTx(r.Context(), s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		access, e := authorizeReport(ctx, tx, actor, &in.reportFilters)
		owner = access.Owner
		if e == nil && in.Consent {
			consent, e = advisoryConsent(ctx, tx, actor, access)
		}
		return e
	})
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	scope := "report.recommendations:" + in.View
	if owner {
		scope += ":owner"
	}
	if in.Warehouse != nil {
		scope += ":" + in.Warehouse.String()
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var receipt advisoryReceipt
	id := ids.New()
	pre := func(ctx context.Context) error {
		if !in.Consent {
			return nil
		}
		actor := domainkit.ActorID(ctx)
		var q AdvisoryRequest
		e := database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			access, e := authorizeReport(ctx, tx, actor, &in.reportFilters)
			if e != nil {
				return e
			}
			current, e := advisoryConsent(ctx, tx, actor, access)
			if e != nil {
				return e
			}
			if current != consent {
				return reportForbidden()
			}
			raw, e := localSuggestions(ctx, tx, id, in.reportFilters, access.Owner)
			if e != nil {
				return e
			}
			q, e = actionCounts(raw)
			return e
		})
		if e != nil {
			return e
		}
		// Never wait on an adapter while holding an authorization or reporting lock.
		receipt = rankActions(ctx, s.advisory, q)
		return nil
	}
	s.rt.CommandWithPre(w, r, scope, nil, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		access, e := authorizeReport(ctx, tx, actor, &in.reportFilters)
		if e != nil {
			return domainkit.Change{}, e
		}
		result, e := localSuggestions(ctx, tx, id, in.reportFilters, access.Owner)
		if e != nil {
			return domainkit.Change{}, e
		}
		if in.Consent {
			current, e := advisoryConsent(ctx, tx, actor, access)
			if e != nil {
				return domainkit.Change{}, e
			}
			if current != consent {
				return domainkit.Change{}, reportForbidden()
			}
			q, e := actionCounts(result)
			if e != nil {
				return domainkit.Change{}, e
			}
			if q.Digest != receipt.Request.Digest {
				receipt.Status = "STALE"
				receipt.Priority = []string{}
				receipt.Model = ""
			}
			e = tx.QueryRow(ctx, `SELECT $1::jsonb||jsonb_build_object('ranking_status',$2::text,'ranking_model',nullif($3::text,''),'priority',$4::text[])`, result, receipt.Status, receipt.Model, receipt.Priority).Scan(&result)
			if e != nil {
				return domainkit.Change{}, e
			}
		}
		_, e = tx.Exec(ctx, "INSERT INTO provider_recommendations(id,workspace_id,requested_by,filters,rules_version,result) VALUES($1,$2,$3,$4,$5,$6)", id, in.Workspace, actor, in.reportFilters, suggestionRules, result)
		if e == nil && in.Consent {
			e = receipt.record(ctx, tx, id, consent)
		}
		return domainkit.Change{Body: result, Audit: &audit.Event{Action: "report.recommendations", TargetType: "recommendation", TargetID: id}}, e
	})
}
