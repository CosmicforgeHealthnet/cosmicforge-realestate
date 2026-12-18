package usecases

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) recommendations(w http.ResponseWriter, r *http.Request) {
	var in reportFilters
	s.rt.Command(w, r, "report.recommendations", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := in.normalize(s.rt.Now().UTC()); e != nil {
			return domainkit.Change{}, e
		}
		actor := domainkit.ActorID(ctx)
		if _, e := authorizeReport(ctx, tx, actor, &in); e != nil {
			return domainkit.Change{}, e
		}
		metrics, e := queryReport(ctx, tx, in)
		if e != nil {
			return domainkit.Change{}, e
		}
		const rules = "provider-operations-2"
		id := ids.New()
		var result json.RawMessage
		e = tx.QueryRow(ctx, `WITH data AS (SELECT $1::jsonb AS m),
 suggestions AS (
 SELECT 'REVIEW_STOCK' action,jsonb_build_object('sku_id',row->'sku_id','unit',row->'unit','weekly_units',row->'trailing_weekly_units','on_hand',row->'on_hand') evidence
 FROM data CROSS JOIN LATERAL jsonb_array_elements(coalesce(nullif(m#>'{vendor,inventory}','null'::jsonb),'[]')) row
 WHERE (row->>'trailing_weekly_units')::numeric>(row->>'on_hand')::numeric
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
 'items',coalesce((SELECT jsonb_agg(jsonb_build_object('action',action,'evidence',evidence) ORDER BY action,evidence::text) FROM suggestions),'[]'::jsonb)) FROM data`, metrics, rules, id).Scan(&result)
		if e != nil {
			return domainkit.Change{}, e
		}
		_, e = tx.Exec(ctx, "INSERT INTO provider_recommendations(id,workspace_id,requested_by,filters,rules_version,result) VALUES($1,$2,$3,$4,$5,$6)", id, in.Workspace, actor, in, rules, result)
		return domainkit.Change{Body: result, Audit: &audit.Event{Action: "report.recommendations", TargetType: "recommendation", TargetID: id}}, e
	})
}
