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

func (s *svc) actGoodsSchedule(w http.ResponseWriter, r *http.Request) {
	var in domainkit.BuyerScheduleAction
	s.rt.Command(w, r, "goods_schedule.action", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !signedBuyer(ctx, in.Buyer) || in.ID.ValidateV7() != nil {
			return domainkit.Change{}, commitmentMissing()
		}
		var seller ids.ID
		e := tx.QueryRow(ctx, `SELECT workspace_id FROM vendor_goods_schedules WHERE id=$1 AND buyer_ref=$2 FOR UPDATE`, in.ID, in.Buyer).Scan(&seller)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, commitmentMissing()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		var state, terms string
		var proposed *domainkit.CommerceLine
		var start time.Time
		var count, interval int
		e = tx.QueryRow(ctx, `SELECT state,coalesce(terms_digest,''),proposed,occurrences,interval_days,starts_at FROM vendor_goods_schedule_status WHERE id=$1`, in.ID).Scan(&state, &terms, &proposed, &count, &interval, &start)
		if e != nil {
			return domainkit.Change{}, e
		}
		if terms != in.Terms {
			return domainkit.Change{}, staleSale()
		}
		out := domainkit.ScheduleRelease{ID: in.ID, Terms: terms}
		if in.Action == "RELEASE" && proposed != nil && in.Occurrence >= 1 && in.Occurrence <= count {
			out.Occurrence = in.Occurrence
			out.Line = proposed
			out.State = "CHECKOUT_CREATED"
			var checkout ids.ID
			e = tx.QueryRow(ctx, `SELECT checkout_id FROM vendor_goods_releases WHERE schedule_id=$1 AND occurrence=$2`, in.ID, in.Occurrence).Scan(&checkout)
			if errors.Is(e, pgx.ErrNoRows) {
				due := start.Add(time.Duration((in.Occurrence-1)*interval) * 24 * time.Hour)
				now := s.rt.Now()
				if state != "ACCEPTED" || now.Before(due) || !now.Before(due.Add(24*time.Hour)) {
					return domainkit.Change{}, staleSale()
				}
				checkout = ids.New()
				_, e = tx.Exec(ctx, `INSERT INTO vendor_goods_releases(schedule_id,occurrence,checkout_id) VALUES($1,$2,$3)`, in.ID, in.Occurrence, checkout)
			}
			out.Checkout = &checkout
		} else if in.Occurrence == 0 && (in.Action == "ACCEPT" && state == "OFFERED" || in.Action == "CANCEL" && (state == "REQUESTED" || state == "OFFERED" || state == "ACCEPTED")) {
			out.State = "CANCELLED"
			if in.Action == "ACCEPT" {
				if proposed == nil {
					return domainkit.Change{}, staleSale()
				}
				_, workspace, err := scheduledProduct(ctx, tx, *proposed)
				if err != nil {
					return domainkit.Change{}, err
				}
				if workspace != seller {
					return domainkit.Change{}, staleSale()
				}
				out.State = "ACCEPTED"
			}
			tag, err := tx.Exec(ctx, `INSERT INTO vendor_goods_schedule_decisions(schedule_id,action,actor_ref)
 SELECT id,$2,$3 FROM vendor_goods_schedule_status WHERE id=$1 AND state=$4 ON CONFLICT DO NOTHING`, in.ID, in.Action, in.Buyer, state)
			if err != nil {
				return domainkit.Change{}, err
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, staleSale()
			}
		} else {
			return domainkit.Change{}, staleSale()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		return domainkit.Change{Body: out, Audit: &audit.Event{Action: "goods_schedule.action", TargetType: "goods_schedule", TargetID: in.ID, Changes: map[string]any{"action": in.Action, "occurrence": in.Occurrence}}}, nil
	})
}

// The buyer owns every released checkout. Ending future occurrences never
// cancels this quote or a paid child order. Validate exact line and price
// ceiling on the initial quote and each later stock and pricing recheck.
func bindScheduledPrice(ctx context.Context, tx pgx.Tx, scope pricingContext, line domainkit.CommerceLine) (string, int64, error) {
	if scope.Checkout == nil || scope.Buyer == nil {
		return "", 0, nil
	}
	var model string
	var limit int64
	var owner ids.ID
	var approved domainkit.CommerceLine
	var due time.Time
	e := tx.QueryRow(ctx, `SELECT s.model,s.ceiling_minor,s.buyer_ref,s.proposed,
 s.starts_at+(r.occurrence-1)*s.interval_days*interval '24 hours'
 FROM vendor_goods_releases r JOIN vendor_goods_schedule_status s ON s.id=r.schedule_id
 WHERE r.checkout_id=$1`, *scope.Checkout).Scan(&model, &limit, &owner, &approved, &due)
	if errors.Is(e, pgx.ErrNoRows) {
		return "", 0, nil
	}
	if e != nil {
		return "", 0, e
	}
	if approved != line || owner != *scope.Buyer || scope.Through.After(due.Add(24*time.Hour)) {
		return "", 0, staleSale()
	}
	return model, limit, nil
}
