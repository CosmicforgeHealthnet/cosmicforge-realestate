package usecases

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

const preferenceOrder = ` FROM vendor_seller_orders o JOIN vendor_checkout_holds h ON h.id=o.hold_id
 JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 WHERE o.id=$1 AND q.buyer_ref=$2 AND q.checkout_ref=$3 AND q.id=$4 AND q.digest=$5`

func (s *svc) customerPreference(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	order, e := pathID(r)
	buyer := domainkit.ActorID(r.Context())
	if e != nil || !signedBuyer(r.Context(), buyer) {
		domainkit.Fail(w, r, missingOrder())
		return
	}
	if r.Method == http.MethodGet {
		q := r.URL.Query()
		checkout, _ := ids.ParseV7(q.Get("checkout_ref"))
		quote, _ := ids.ParseV7(q.Get("quote_id"))
		status := domainkit.CustomerPreferenceStatus{Order: order}
		e = s.rt.Pool.QueryRow(r.Context(), `SELECT coalesce(p.version,0),coalesce(p.state,'UNSET'),coalesce(p.channel,''),p.expires_at FROM (SELECT o.id`+preferenceOrder+`) owned LEFT JOIN vendor_order_preferences p ON p.order_id=owned.id`,
			order, buyer, checkout, quote, q.Get("quote_digest")).Scan(&status.Version, &status.State, &status.Channel, &status.Expires)
		if errors.Is(e, pgx.ErrNoRows) {
			e = missingOrder()
		}
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		if status.Expires != nil && !status.Expires.After(s.rt.Now()) {
			status.State, status.Channel, status.Expires = "EXPIRED", "", nil
		}
		domainkit.Data(w, http.StatusOK, status)
		return
	}
	var in domainkit.BuyerPreferenceCommand
	s.rt.Command(w, r, "order.preference", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.Buyer != buyer || in.Order != order {
			return domainkit.Change{}, missingOrder()
		}
		if !in.Valid(s.rt.Now()) {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose a valid order preference and expiry.")
		}
		var workspace ids.ID
		var eligible bool
		err := tx.QueryRow(ctx, `SELECT o.workspace_id,h.state='PAID' AND o.state IN ('PAID','PARTIAL','COLLECTED','EXCEPTION')`+preferenceOrder+" FOR UPDATE OF o",
			order, buyer, in.Checkout, in.Quote, in.Digest).Scan(&workspace, &eligible)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, missingOrder()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		// Acquire a common lock before reading either preference, so two requests
		// to link the same pair in opposite directions cannot lock each other.
		if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,168))", workspace.String()+"/"+buyer.String()); err != nil {
			return domainkit.Change{}, err
		}
		var old domainkit.CustomerPreferenceStatus
		err = tx.QueryRow(ctx, "SELECT version,state,expires_at FROM vendor_order_preferences WHERE order_id=$1 FOR UPDATE", order).Scan(&old.Version, &old.State, &old.Expires)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, err
		}
		if old.Version != in.Version {
			return domainkit.Change{}, crmConflict()
		}
		v := domainkit.CustomerPreferenceStatus{Order: order, Version: old.Version + 1, State: "REVOKED"}
		var alias *ids.ID
		if in.Decision == "GRANT" {
			if !eligible {
				return domainkit.Change{}, crmConflict()
			}
			ref := ids.New()
			if in.Previous != nil {
				// Explicit linkage is possible only across the caller's own paid orders
				// at this same seller. A plain grant never searches for matching people.
				err = tx.QueryRow(ctx, `SELECT p.relationship_ref FROM vendor_order_preferences p
 JOIN vendor_seller_orders o ON o.id=p.order_id AND o.workspace_id=$2
 JOIN vendor_checkout_holds h ON h.id=o.hold_id AND h.state='PAID'
 JOIN vendor_commerce_quotes q ON q.id=h.quote_id AND q.buyer_ref=$3
 WHERE p.order_id=$1 AND p.state='ACTIVE' AND p.expires_at>clock_timestamp()
 AND o.state IN ('PAID','PARTIAL','COLLECTED','EXCEPTION') FOR SHARE OF p`, *in.Previous, workspace, buyer).Scan(&ref)
				if errors.Is(err, pgx.ErrNoRows) {
					return domainkit.Change{}, missingOrder()
				}
				if err != nil {
					return domainkit.Change{}, err
				}
			}
			alias = &ref
			until := in.Expires.UTC().Truncate(time.Microsecond)
			if !until.After(s.rt.Now()) {
				return domainkit.Change{}, crmConflict()
			}
			v.State, v.Channel, v.Expires = "ACTIVE", in.Channel, &until
		} else if old.State != "ACTIVE" {
			return domainkit.Change{}, crmConflict()
		}
		_, err = tx.Exec(ctx, `INSERT INTO vendor_order_preferences(order_id,relationship_ref,version,state,channel,expires_at)
 VALUES($1,$2,$3,$4,nullif($5,''),$6)
 ON CONFLICT(order_id) DO UPDATE SET relationship_ref=excluded.relationship_ref,version=excluded.version,
 state=excluded.state,channel=excluded.channel,expires_at=excluded.expires_at,updated_at=clock_timestamp()`,
			order, alias, v.Version, v.State, v.Channel, v.Expires)
		if err != nil {
			return domainkit.Change{}, err
		}
		return s.preferenceChange(ctx, tx, v, in.Decision, in.Previous != nil)
	})
}

func (s *svc) preferenceChange(ctx context.Context, tx pgx.Tx, v domainkit.CustomerPreferenceStatus, decision string, linked bool) (domainkit.Change, error) {
	_, err := tx.Exec(ctx, `INSERT INTO vendor_order_preference_history(order_id,version,decision,channel,expires_at,linked)
 VALUES($1,$2,$3,nullif($4,''),$5,$6)`, v.Order, v.Version, decision, v.Channel, v.Expires, linked)
	if err != nil {
		return domainkit.Change{}, err
	}
	err = s.emit(ctx, tx, "artisan.customer_preference.changed.v1", "seller_order", v.Order, map[string]any{"order_id": v.Order, "version": v.Version, "state": v.State})
	return domainkit.Change{Body: v, Audit: &audit.Event{Action: "crm.preference", TargetType: "seller_order", TargetID: v.Order, Changes: map[string]any{"version": v.Version, "state": v.State}}}, err
}

func (s *svc) expireOrderPreferences(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `WITH due AS (SELECT order_id FROM vendor_order_preferences WHERE state='ACTIVE' AND expires_at<=clock_timestamp()
 ORDER BY expires_at,order_id LIMIT 100 FOR UPDATE SKIP LOCKED)
 UPDATE vendor_order_preferences p SET version=version+1,state='EXPIRED',channel=NULL,relationship_ref=NULL,expires_at=NULL,updated_at=clock_timestamp()
 FROM due WHERE p.order_id=due.order_id RETURNING p.order_id,p.version`)
	if err != nil {
		return err
	}
	updates, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domainkit.CustomerPreferenceStatus, error) {
		v := domainkit.CustomerPreferenceStatus{State: "EXPIRED"}
		e := row.Scan(&v.Order, &v.Version)
		return v, e
	})
	if err != nil {
		return err
	}
	for _, u := range updates {
		ch, e := s.preferenceChange(ctx, tx, u, "EXPIRE", false)
		if e != nil {
			return e
		}
		if e = s.rt.Commit(ctx, tx, ch); e != nil {
			return e
		}
	}
	return nil
}
