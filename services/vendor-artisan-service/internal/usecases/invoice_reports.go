package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

const invoiceSummary = `(to_jsonb(i)-'issuer'-'lines')||jsonb_build_object('state',CASE
 WHEN issued_at IS NULL THEN 'DRAFT' WHEN exception THEN 'REVIEW' WHEN outstanding_minor=0 AND credit_minor=amount_minor THEN 'CREDITED'
 WHEN outstanding_minor=0 AND cash_minor>0 THEN 'CASH_RECORDED' WHEN outstanding_minor=0 THEN 'COLLECTED'
 WHEN due_at<now() THEN 'OVERDUE' WHEN verified_minor>0 THEN 'PARTIAL' ELSE 'OPEN' END)`
const invoiceScope = ` FROM provider_invoice_balances i WHERE issuer=$1 AND ($2::uuid IS NULL OR i.id<$2)
 AND workspace_id=$3 AND ($4='' OR role=$4) AND ($5::uuid IS NULL OR warehouse_id=$5) `

func (s *svc) invoiceByID(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var raw json.RawMessage
	e = s.rt.Pool.QueryRow(r.Context(), "SELECT "+invoiceSummary+` ||jsonb_build_object('lines',i.lines,
 'schedule',(SELECT v.schedule FROM provider_invoice_versions v WHERE v.invoice_id=i.id ORDER BY v.version DESC LIMIT 1),
 'draft_history',(SELECT coalesce(jsonb_agg(jsonb_build_object('version',v.version,'amount_minor',v.amount_minor,'tax_minor',v.tax_minor,'recorded_at',v.recorded_at) ORDER BY v.version),'[]'::jsonb) FROM provider_invoice_versions v WHERE v.invoice_id=i.id),
 'current_source_amount_minor',(SELECT s.amount_minor FROM provider_commercial_sources s WHERE s.source=i.source AND s.source_id=i.source_id AND s.workspace_id=i.workspace_id AND i.issued_at IS NULL AND s.eligible),
 'release',(SELECT jsonb_build_object('released_minor',r.released_minor,'checked_at',r.checked_at)
 FROM provider_release_readbacks r WHERE r.source=i.source AND r.source_id=i.source_id AND r.released_minor IS NOT NULL),
 'credits',coalesce((SELECT jsonb_agg(to_jsonb(n)-'created_by' ORDER BY n.id) FROM provider_credit_notes n WHERE n.invoice_id=i.id),'[]'::jsonb))
 FROM provider_invoice_balances i WHERE i.id=$1 AND issuer=$2`, id, domainkit.ActorID(r.Context())).Scan(&raw)
	if errors.Is(e, pgx.ErrNoRows) {
		e = missingInvoice()
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, raw)
}

func (s *svc) commercialReport(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		query := r.URL.Query()
		workspace, e := ids.ParseV7(query.Get("workspace_id"))
		role := query.Get("role")
		if e != nil || role != "" && role != "ARTISAN" && role != "VENDOR" {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace and optionally one role."))
			return
		}
		if e = financeOwner(ctx, s.rt.Pool, workspace); e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var warehouse *ids.ID
		if value := query.Get("warehouse_id"); value != "" {
			id, e := ids.ParseV7(value)
			if e != nil {
				domainkit.Fail(w, r, apperrors.InvalidRequest("Invalid warehouse."))
				return
			}
			warehouse = &id
		}
		switch kind {
		case "expenses":
			s.privatePage(w, r, `SELECT x.id,to_jsonb(x)-'created_by' FROM provider_expenses x WHERE created_by=$1 AND ($2::uuid IS NULL OR x.id<$2)
 AND x.workspace_id=$3 AND ($4='' OR x.role=$4) AND ($5::uuid IS NULL OR warehouse_id=$5) ORDER BY x.id DESC LIMIT 51`, workspace, role, warehouse)
		case "invoices", "reconciliation":
			where := ""
			if kind == "reconciliation" {
				where = " AND (exception OR (issued_at IS NOT NULL AND outstanding_minor>0 AND due_at<now()))"
			}
			s.privatePage(w, r, "SELECT i.id,"+invoiceSummary+invoiceScope+where+" ORDER BY i.id DESC LIMIT 51", workspace, role, warehouse)
		default:
			var report json.RawMessage
			e = s.rt.Pool.QueryRow(ctx, `WITH balances AS (SELECT *`+invoiceScope+` AND issued_at IS NOT NULL),
 totals AS (SELECT role,currency,source,direction,count(*) documents,sum(amount_minor) gross_minor,sum(credit_minor) credits_minor,
 sum(tax_minor-tax_credit_minor) tax_minor,count(*) FILTER(WHERE tax_minor IS NULL) missing_tax_basis,
 sum(discount_minor) discount_minor,sum(deposit_minor) refundable_deposits_minor,
 sum(verified_minor) verified_minor,sum(cash_minor) cash_recorded_minor,sum(refunded_minor) refunds_minor,sum(fee_minor) fee_minor,
 count(*) FILTER(WHERE fee_minor IS NULL) missing_fee_basis,sum(inventory_cost_minor) production_cost_minor,
 sum(expenses_minor) allocated_expenses_minor,sum(outstanding_minor) FILTER(WHERE NOT exception) outstanding_minor,
 sum(outstanding_minor) FILTER(WHERE NOT exception AND due_at<now()) overdue_minor,count(*) FILTER(WHERE exception) exceptions,
 sum(amount_minor-credit_minor-deposit_minor-coalesce(tax_minor-tax_credit_minor,0)-coalesce(fee_minor,0)-inventory_cost_minor-expenses_minor)
 FILTER(WHERE direction='RECEIVABLE' AND NOT exception AND tax_minor IS NOT NULL AND fee_minor IS NOT NULL) margin_on_recorded_costs_minor
 FROM balances WHERE ($6 OR direction='RECEIVABLE') GROUP BY role,currency,source,direction),
 expenses AS (SELECT x.role,x.currency,sum(x.amount_minor) recorded_minor,coalesce(sum(x.amount_minor) FILTER(WHERE x.invoice_id IS NULL),0) unallocated_minor
 FROM provider_expenses x WHERE x.created_by=$1 AND x.workspace_id=$3 AND ($4='' OR x.role=$4) AND ($5::uuid IS NULL OR x.warehouse_id=$5)
 GROUP BY x.role,x.currency)
 SELECT jsonb_build_object('as_of',now(),'items',coalesce((SELECT jsonb_agg(to_jsonb(t) ORDER BY t.role,t.source) FROM totals t),'[]'::jsonb),
 'expenses',coalesce((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.role) FROM expenses x),'[]'::jsonb))`, domainkit.ActorID(ctx), nil, workspace, role, warehouse, kind == "statements").Scan(&report)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			w.Header().Set("Cache-Control", "private, no-store")
			domainkit.Data(w, 200, report)
		}
	}
}

func (s *svc) overdueInvoices(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `WITH due AS (SELECT i.id FROM provider_commercial_invoices i JOIN provider_invoice_balances b ON b.id=i.id
 WHERE i.issued_at IS NOT NULL AND i.overdue_reported_at IS NULL AND i.due_at<now() AND b.outstanding_minor>0 AND NOT b.exception
 ORDER BY i.due_at LIMIT 50 FOR UPDATE OF i SKIP LOCKED)
 UPDATE provider_commercial_invoices i SET overdue_reported_at=now() FROM due WHERE i.id=due.id RETURNING i.id,i.version`)
		if e != nil {
			return e
		}
		type due struct {
			ID      ids.ID
			Version int64
		}
		reminders, e := pgx.CollectRows(rows, pgx.RowToStructByPos[due])
		if e != nil {
			return e
		}
		for _, d := range reminders {
			if e = s.commercialEvent(ctx, tx, d.ID, d.Version, "OVERDUE"); e != nil {
				return e
			}
		}
		return nil
	})
}
