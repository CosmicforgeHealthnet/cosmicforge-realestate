package usecases

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type projectBid struct {
	Listing  ids.ID    `json:"listing_id"`
	Revision int64     `json:"listing_version"`
	SKU      ids.ID    `json:"variant_id"`
	Lot      ids.ID    `json:"lot_id"`
	Quantity string    `json:"quantity"`
	Expires  time.Time `json:"expires_at"`
	Terms    string    `json:"terms"`
	Price    int64     `json:"amount_minor"`
}

func (b projectBid) quote(v projectScope) domainkit.CommerceQuote {
	return domainkit.CommerceQuote{Expires: v.Deadline, Lines: []domainkit.QuotedLine{{CommerceLine: domainkit.CommerceLine{Product: b.Listing, Revision: b.Revision, Variant: b.SKU, Unit: v.Item.Unit, Quantity: b.Quantity}}}}
}
func (b projectBid) check(ctx context.Context, tx pgx.Tx, v projectScope, checks saleChecks, request, seller ids.ID) error {
	q := b.quote(v)
	if checks.validUntil.Before(v.Deadline) || !b.Expires.After(time.Now()) || b.Expires.After(v.Deadline) || !validStockQuantity(b.Quantity, v.Item.Unit) || !jobText(b.Terms) {
		return staleProject()
	}
	if e := checks.lockNewSale(ctx, tx, q); e != nil {
		return e
	}
	var ok bool
	e := tx.QueryRow(ctx, `SELECT true FROM project_supply_invites i JOIN provider_workspaces w ON w.id=i.workspace_id
 JOIN vendor_stock_lots l ON l.workspace_id=i.workspace_id AND l.sku_id=$4 AND l.owner_ref='VENDOR' AND l.id=$5
 WHERE i.request_id=$1 AND i.listing_id=$2 AND i.listing_version=$3 AND w.created_by=$6 AND l.unit=$7
 AND (l.expires_at IS NULL OR l.expires_at>$8) AND clock_timestamp()<$9::timestamptz FOR UPDATE OF l`,
		request, b.Listing, b.Revision, b.SKU, b.Lot, seller, v.Item.Unit, v.Deadline, b.Expires).Scan(&ok)
	if e != nil {
		return projectError(e)
	}
	current, e := quoteProduct(ctx, tx, q.Lines[0].CommerceLine, nil)
	if e != nil {
		return e
	}
	if current.Amount != b.Price || b.Price > v.Item.Ceiling {
		return staleProject()
	}
	return nil
}
func (s *svc) submitSiteBid(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var b projectBid
	var v projectScope
	var checks saleChecks
	pre := func(ctx context.Context) error {
		var e error
		v, e = s.projectScope(ctx, id, true)
		if e != nil {
			return e
		}
		checks, e = s.verifySale(ctx, b.quote(v))
		return e
	}
	s.rt.CommandWithPre(w, r, "project.bid", &b, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		if e := b.check(ctx, tx, v, checks, id, actor); e != nil {
			return domainkit.Change{}, e
		}
		bid := ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO project_supply_offers(id,request_id,listing_id,seller,lot_id,terms,amount,qty,expires_at)
 SELECT $1,id,$3,$4,$5,$6,$7,$8::text::numeric,$9 FROM project_supply_requests WHERE id=$2 AND qty-allocated>=$8::text::numeric AND deadline>clock_timestamp() ON CONFLICT DO NOTHING`,
			bid, id, b.Listing, actor, b.Lot, b, b.Price, b.Quantity, b.Expires)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, staleProject()
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": bid}, Audit: &audit.Event{Action: "project.bid", TargetType: "project_offer", TargetID: bid}}, s.supplyEvent(ctx, tx, bid, "bid", 1)
	})
}

func (s *svc) awardSiteOrder(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input domainkit.ProjectAction
	var b projectBid
	var seller ids.ID
	var checks saleChecks
	var v projectScope
	pre := func(ctx context.Context) error {
		var e error
		v, e = s.projectScope(ctx, id, false)
		if e != nil {
			return e
		}
		e = s.rt.Pool.QueryRow(ctx, "SELECT terms,seller FROM project_supply_offers WHERE id=$1 AND request_id=$2 AND amount=$3 AND expires_at>clock_timestamp()", input.Offer, id, input.Amount).Scan(&b, &seller)
		if e != nil {
			return projectError(e)
		}
		checks, e = s.verifySale(ctx, b.quote(v))
		return e
	}
	s.rt.CommandWithPre(w, r, "project.award", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		tag, e := tx.Exec(ctx, `UPDATE project_supply_requests SET version=version+1,committed=committed+$3,allocated=allocated+$4::text::numeric
 WHERE id=$1 AND version=$2 AND qty-allocated>=$4::text::numeric AND ceiling-committed>=$3 AND deadline>clock_timestamp()`, id, input.Version, b.Price, b.Quantity)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, staleProject()
		}
		if e = requireIndependentAward(ctx, tx, "PROJECT_OFFER", input.Offer, &id); e != nil {
			return domainkit.Change{}, e
		}
		if e = b.check(ctx, tx, v, checks, id, seller); e != nil {
			return domainkit.Change{}, e
		}
		hold, order := ids.New(), ids.New()
		tag, e = tx.Exec(ctx, `WITH held AS (INSERT INTO vendor_stock_reservations(id,lot_id,qty,created_by,expires_at,state)
 SELECT $1,id,$3::text::numeric,$4,$5,'HELD' FROM vendor_stock_lots WHERE id=$2 AND $6::timestamptz>clock_timestamp()
 AND on_hand>=$3::text::numeric+(SELECT coalesce(sum(qty),0) FROM vendor_stock_reservations WHERE lot_id=$2 AND state='HELD' AND expires_at>clock_timestamp())
 RETURNING *) INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,actor_id)
 SELECT $7,lot_id,id,'HOLD',qty,created_by FROM held`, hold, b.Lot, b.Quantity, seller, v.Deadline, b.Expires, ids.New())
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, staleProject()
		}
		tag, e = tx.Exec(ctx, "INSERT INTO project_supply_orders(id,offer_id,reservation_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", order, input.Offer, hold)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, staleProject()
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": order, "version": 1, "request_version": input.Version + 1}, Audit: &audit.Event{Action: "project.awarded", TargetType: "project_order", TargetID: order}}, s.supplyEvent(ctx, tx, id, "awarded", input.Version+1)
	})
}

func (s *svc) dispatchSiteOrder(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Order   ids.ID `json:"order_id"`
		Version int64  `json:"version"`
	}
	var b projectBid
	var checks saleChecks
	var v projectScope
	pre := func(ctx context.Context) error {
		var e error
		v, e = s.projectScope(ctx, id, true)
		if e != nil {
			return e
		}
		e = s.rt.Pool.QueryRow(ctx, `SELECT b.terms FROM project_supply_orders o JOIN project_supply_offers b ON b.id=o.offer_id
 WHERE o.id=$1 AND b.seller=$2 AND b.request_id=$3 AND o.dispatched_at IS NULL AND o.expired_at IS NULL`, input.Order, domainkit.ActorID(ctx), id).Scan(&b)
		if e != nil {
			return projectError(e)
		}
		checks, e = s.verifySale(ctx, b.quote(v))
		return e
	}
	s.rt.CommandWithPre(w, r, "project.dispatch", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := checks.lock(ctx, tx, b.quote(v)); e != nil {
			return domainkit.Change{}, e
		}
		var hold ids.ID
		e := tx.QueryRow(ctx, `SELECT h.id FROM vendor_stock_reservations h JOIN project_supply_orders o ON o.reservation_id=h.id WHERE o.id=$1 AND h.state='HELD' AND h.expires_at>clock_timestamp() FOR UPDATE OF h`, input.Order).Scan(&hold)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, staleProject()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		e = tx.QueryRow(ctx, `UPDATE project_supply_orders SET dispatched_at=clock_timestamp(),version=version+1
 WHERE id=$1 AND version=$2 AND dispatched_at IS NULL AND $3::timestamptz>clock_timestamp() RETURNING reservation_id`, input.Order, input.Version, checks.validUntil).Scan(&hold)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, staleProject()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		tag, e := tx.Exec(ctx, `WITH released AS (UPDATE vendor_stock_reservations SET state='RELEASED' WHERE id=$1 AND state='HELD'
 AND expires_at>clock_timestamp() AND created_by=$2 RETURNING *),sent AS (UPDATE vendor_stock_lots l SET on_hand=l.on_hand-h.qty,version=l.version+1 FROM released h
 WHERE l.id=h.lot_id AND l.on_hand>=h.qty RETURNING h.id,h.lot_id,h.qty)
 INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,actor_id) SELECT $3,lot_id,id,'RELEASE',qty,$2 FROM sent`, hold, domainkit.ActorID(ctx), ids.New())
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, staleProject()
		}
		return domainkit.Change{Body: map[string]any{"id": input.Order, "version": input.Version + 1}, Audit: &audit.Event{Action: "project.dispatched", TargetType: "project_order", TargetID: input.Order}}, s.supplyEvent(ctx, tx, input.Order, "dispatched", input.Version+1)
	})
}

// Expiring a batch can affect multiple orders on one request. Sum the
// releases before advancing its version, under the reservation locks.
func (s *svc) expireSiteOrders(ctx context.Context, tx pgx.Tx, due []ids.ID) error {
	rows, e := tx.Query(ctx, `WITH closed AS (
 UPDATE project_supply_orders SET expired_at=clock_timestamp(),version=version+1
 WHERE reservation_id=ANY($1::uuid[]) AND expired_at IS NULL AND dispatched_at IS NULL RETURNING offer_id
 ), totals AS (SELECT request_id,sum(qty) qty,sum(amount) amount FROM project_supply_offers b JOIN closed c ON c.offer_id=b.id GROUP BY request_id)
 UPDATE project_supply_requests p SET allocated=p.allocated-t.qty, committed=p.committed-t.amount,version=p.version+1 FROM totals t
 WHERE p.id=t.request_id RETURNING p.id,p.version`, due)
	if e != nil {
		return e
	}
	type release struct {
		ID      ids.ID
		Version int64
	}
	items, e := pgx.CollectRows(rows, pgx.RowToStructByPos[release])
	if e != nil {
		return e
	}
	for _, item := range items {
		if e = s.supplyEvent(ctx, tx, item.ID, "expired", item.Version); e != nil {
			return e
		}
	}
	return nil
}
