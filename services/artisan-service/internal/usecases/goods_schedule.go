package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func scheduledProduct(ctx context.Context, tx pgx.Tx, line domainkit.CommerceLine) (domainkit.PublicProduct, ids.ID, error) {
	var empty domainkit.PublicProduct
	var workspace ids.ID
	if line.Product.ValidateV7() != nil || line.Variant.ValidateV7() != nil || line.Revision < 1 || line.RequestedUnit != "" || line.RequestedQuantity != "" || !validStockQuantity(line.Quantity, line.Unit) {
		return empty, workspace, staleSale()
	}
	rows, e := tx.Query(ctx, publicProductsSQL, line.Product, nil, "", "", "", "", "", false, nil, 1)
	if e != nil {
		return empty, workspace, e
	}
	p, e := pgx.CollectOneRow(rows, pgx.RowTo[domainkit.PublicProduct])
	if errors.Is(e, pgx.ErrNoRows) {
		return empty, workspace, staleSale()
	}
	if e != nil {
		return empty, workspace, e
	}
	if p.Version != line.Revision || p.Unit != line.Unit || p.Currency != "NGN" || !slices.ContainsFunc(p.Variants, func(v domainkit.PublicVariant) bool { return v.ID == line.Variant }) {
		return empty, workspace, staleSale()
	}
	e = tx.QueryRow(ctx, "SELECT workspace_id FROM vendor_products WHERE id=$1 AND version=$2 FOR SHARE", p.ID, p.Version).Scan(&workspace)
	if errors.Is(e, pgx.ErrNoRows) {
		return empty, workspace, staleSale()
	}
	return p, workspace, e
}

func (s *svc) requestGoodsSchedule(w http.ResponseWriter, r *http.Request) {
	var in domainkit.GoodsScheduleDemand
	s.rt.Command(w, r, "goods_schedule.request", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !signedBuyer(ctx, in.Buyer) {
			return domainkit.Change{}, commitmentMissing()
		}
		now := s.rt.Now()
		if in.Start.Before(now.Add(-5*time.Minute)) || in.Start.After(now.AddDate(1, 0, 0)) || !slices.Contains([]string{"PREORDER", "BACKORDER", "RECURRING"}, in.Model) {
			return domainkit.Change{}, staleSale()
		}
		if in.Model == "RECURRING" {
			if in.Interval < 1 || in.Interval > 365 || in.Count < 2 || in.Count > 52 || (in.Count-1)*in.Interval > 365 {
				return domainkit.Change{}, staleSale()
			}
		} else if in.Count != 1 || in.Interval != 0 {
			return domainkit.Change{}, staleSale()
		}
		p, seller, e := scheduledProduct(ctx, tx, in.Line)
		if e != nil {
			return domainkit.Change{}, e
		}
		if in.Model == "PREORDER" {
			if !slices.Contains(p.Modes, "PREORDER") || p.Supply == nil || p.Supply.LeadDays < 1 || in.Start.Before(now.AddDate(0, 0, p.Supply.LeadDays)) {
				return domainkit.Change{}, staleSale()
			}
		} else if in.Model == "BACKORDER" {
			if !slices.Contains(p.Modes, "RFQ") || p.Supply == nil || p.Supply.Backorder != "REQUEST_QUOTE" || p.Supply.LeadDays < 1 || in.Start.Before(now.AddDate(0, 0, p.Supply.LeadDays)) {
				return domainkit.Change{}, staleSale()
			}
			var enough bool
			e = tx.QueryRow(ctx, `SELECT coalesce(sum(l.on_hand-x.held),0)>=$3::text::numeric FROM vendor_stock_lots l
 CROSS JOIN LATERAL (SELECT coalesce(sum(qty),0) held FROM vendor_stock_reservations
 WHERE lot_id=l.id AND state='HELD' AND expires_at>clock_timestamp()) x
 WHERE l.sku_id=$1 AND l.workspace_id=$2 AND l.owner_ref='VENDOR' AND l.unit=$4 AND (l.expires_at IS NULL OR l.expires_at>clock_timestamp())`, in.Line.Variant, seller, in.Line.Quantity, in.Line.Unit).Scan(&enough)
			if e != nil {
				return domainkit.Change{}, e
			}
			if enough {
				return domainkit.Change{}, staleSale()
			}
		} else if !slices.Contains(p.Modes, "READY_STOCK") {
			return domainkit.Change{}, staleSale()
		}
		id := ids.New()
		_, e = tx.Exec(ctx, `INSERT INTO vendor_goods_schedules(id,buyer_ref,workspace_id,model,requested,starts_at,interval_days,occurrences)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, in.Buyer, seller, in.Model, in.Line, in.Start, in.Interval, in.Count)
		return domainkit.Change{Status: 201, Body: domainkit.GoodsSchedule{ID: id, State: "REQUESTED", GoodsScheduleInput: in.GoodsScheduleInput}, Audit: &audit.Event{Action: "goods_schedule.request", TargetType: "goods_schedule", TargetID: id}}, e
	})
}

func (s *svc) proposeGoodsSchedule(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in domainkit.GoodsProposal
	s.rt.Command(w, r, "goods_schedule.offer", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var seller, category ids.ID
		var line domainkit.CommerceLine
		var model string
		var start time.Time
		actor := domainkit.ActorID(ctx)
		if in.Limit < 1 || !in.Expires.After(s.rt.Now()) || in.Expires.After(s.rt.Now().Add(14*24*time.Hour)) {
			return domainkit.Change{}, staleSale()
		}
		e := tx.QueryRow(ctx, `SELECT s.workspace_id,s.model,s.requested,s.starts_at,p.category_type_id
 FROM vendor_goods_schedules s JOIN provider_workspaces w ON w.id=s.workspace_id AND w.closed_at IS NULL
 JOIN vendor_products p ON p.id=(s.requested->>'product_id')::uuid
 WHERE s.id=$1 AND w.created_by=$2 FOR UPDATE OF s`, id, actor).Scan(&seller, &model, &line, &start, &category)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, commitmentMissing()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		if in.Line.Unit != line.Unit || in.Line.Quantity != line.Quantity || in.Expires.After(start.Add(24*time.Hour)) {
			return domainkit.Change{}, staleSale()
		}
		p, source, e := scheduledProduct(ctx, tx, in.Line)
		if e != nil {
			return domainkit.Change{}, e
		}
		if seller != source || category != p.Type || !slices.Contains(p.Modes, "READY_STOCK") && (model != "PREORDER" || !slices.Contains(p.Modes, "PREORDER")) {
			return domainkit.Change{}, staleSale()
		}
		var digest string
		e = tx.QueryRow(ctx, `INSERT INTO vendor_goods_proposals(schedule_id,proposed,ceiling_minor,expires_at,terms_digest,offered_by)
 SELECT id,$2,$3,$4,encode(sha256(convert_to(jsonb_build_array(id,buyer_ref,workspace_id,requested,model,extract(epoch FROM starts_at),interval_days,occurrences,
 $2::jsonb,$3::bigint,extract(epoch FROM $4::timestamptz))::text,'UTF8')),'hex'),$5
 FROM vendor_goods_schedule_status WHERE id=$1 AND state='REQUESTED' AND $4::timestamptz>clock_timestamp() ON CONFLICT DO NOTHING RETURNING terms_digest`, id, in.Line, in.Limit, in.Expires, actor).Scan(&digest)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, staleSale()
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": id, "terms_digest": digest, "state": "OFFERED", "substitution": line != in.Line}, Audit: &audit.Event{Action: "goods_schedule.offer", TargetType: "goods_schedule", TargetID: id}}, e
	})
}

func (s *svc) readGoodsSchedule(buyer bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		actor := domainkit.ActorID(ctx)
		if buyer && !signedBuyer(ctx, actor) {
			domainkit.Fail(w, r, commitmentMissing())
			return
		}
		var out json.RawMessage
		e = s.rt.Pool.QueryRow(ctx, `SELECT jsonb_strip_nulls(jsonb_build_object('id',s.id,'state',s.state,'line',s.requested,'model',s.model,'starts_at',s.starts_at,
 'interval_days',s.interval_days,'occurrences',s.occurrences,'terms_digest',s.terms_digest,'substitution',coalesce(s.proposed<>s.requested,false),
 'offer',CASE WHEN s.proposed IS NOT NULL THEN jsonb_build_object('line',s.proposed,'goods_ceiling_minor',s.ceiling_minor,'expires_at',s.expires_at) END,
 'releases',(SELECT jsonb_agg(jsonb_build_object('occurrence',n,'checkout_id',CASE WHEN $3 THEN rel.checkout_id END,
 'starts_at',d.due,'ends_at',d.due+interval '24 hours','state',CASE
 WHEN rel.checkout_id IS NOT NULL THEN coalesce(h.state,'CHECKOUT_CREATED') WHEN s.state='CANCELLED' THEN 'CANCELLED'
 WHEN d.due+interval '24 hours'<=clock_timestamp() THEN 'LAPSED' WHEN d.due>clock_timestamp() OR s.state<>'ACCEPTED' THEN 'WAITING'
 ELSE 'AVAILABLE' END) ORDER BY n)
 FROM generate_series(1,s.occurrences)n CROSS JOIN LATERAL (SELECT s.starts_at+(n-1)*s.interval_days*interval '24 hours' due) d
 LEFT JOIN vendor_goods_releases rel ON rel.schedule_id=s.id AND rel.occurrence=n
 LEFT JOIN vendor_commerce_quotes q ON q.checkout_ref=rel.checkout_id LEFT JOIN vendor_checkout_holds h ON h.quote_id=q.id)))
 FROM vendor_goods_schedule_status s JOIN provider_workspaces w ON w.id=s.workspace_id
 WHERE s.id=$1 AND (CASE WHEN $3 THEN s.buyer_ref ELSE w.created_by END)=$2`, id, actor, buyer).Scan(&out)
		if errors.Is(e, pgx.ErrNoRows) {
			e = commitmentMissing()
		}
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		domainkit.Data(w, http.StatusOK, out)
	}
}
func (s *svc) sellerGoodsSchedules(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	workspace, e := ids.ParseV7(r.URL.Query().Get("workspace_id"))
	if e != nil {
		domainkit.Fail(w, r, commitmentMissing())
		return
	}
	rows, e := s.rt.Pool.Query(ctx, `SELECT jsonb_build_object('id',s.id,'state',s.state,'model',s.model,'starts_at',s.starts_at,
 'line',s.requested,'occurrences',s.occurrences,'interval_days',s.interval_days)
 FROM vendor_goods_schedule_status s JOIN provider_workspaces w ON w.id=s.workspace_id
 WHERE s.workspace_id=$1 AND w.created_by=$2 ORDER BY s.id DESC LIMIT 100`, workspace, domainkit.ActorID(ctx))
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	list, e := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": list})
}
