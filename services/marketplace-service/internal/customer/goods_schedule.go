package customer

import (
	"context"
	"errors"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

const goodsSchedulesPath = "/internal/v1/vendor-artisan/commerce/goods-schedules"

func (s *svc) scheduledGoods(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		rows, e := s.rt.Pool.Query(r.Context(), `SELECT demand||jsonb_build_object('id',id,'created_at',created_at)
 FROM commerce_goods_schedules WHERE account_id=$1 ORDER BY id DESC LIMIT 100`, domainkit.ActorID(r.Context()))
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
		return
	}
	var in domainkit.GoodsScheduleInput
	var out struct{ Data domainkit.GoodsSchedule }
	pre := func(ctx context.Context) error {
		if s.deps.Artisans == nil {
			return apperrors.Unavailable("Goods schedules unavailable.")
		}
		in.Start = in.Start.UTC().Truncate(time.Microsecond)
		actor := domainkit.ActorID(ctx)
		body := domainkit.GoodsScheduleDemand{Buyer: actor, GoodsScheduleInput: in}
		key := security.SHA256Hex([]byte("demand:" + actor.String() + ":" + r.Header.Get("Idempotency-Key")))
		if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: goodsSchedulesPath, Body: body, IdempotencyKey: key}, &out); e != nil {
			return httpx.ToAppError(e)
		}
		v := out.Data
		if v.ID.ValidateV7() != nil || v.State != "REQUESTED" || v.GoodsScheduleInput != in || v.Offer != nil || len(v.Releases) > 0 {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.goods_schedule", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		_, e := tx.Exec(ctx, "INSERT INTO commerce_goods_schedules(id,account_id,demand) VALUES($1,$2,$3)", out.Data.ID, domainkit.ActorID(ctx), in)
		return domainkit.Change{Status: 201, Body: out.Data, Audit: &audit.Event{Action: "commerce.goods_schedule", TargetType: "goods_schedule", TargetID: out.Data.ID}}, e
	})
}

func (s *svc) getSchedule(ctx context.Context, id ids.ID) (domainkit.GoodsSchedule, error) {
	var expected domainkit.GoodsScheduleInput
	var out struct{ Data domainkit.GoodsSchedule }
	if e := s.rt.Pool.QueryRow(ctx, "SELECT demand FROM commerce_goods_schedules WHERE id=$1 AND account_id=$2", id, domainkit.ActorID(ctx)).Scan(&expected); errors.Is(e, pgx.ErrNoRows) {
		return out.Data, apperrors.NotFound("GOODS_SCHEDULE_NOT_FOUND", "There is no such plan of yours.")
	} else if e != nil {
		return out.Data, e
	}
	if s.deps.Artisans == nil {
		return out.Data, apperrors.Unavailable("Goods schedules unavailable.")
	}
	if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "GET", Path: goodsSchedulesPath + "/" + id.String()}, &out); e != nil {
		return out.Data, httpx.ToAppError(e)
	}
	v := out.Data
	v.Start = v.Start.UTC()
	if v.ID != id || v.GoodsScheduleInput != expected || len(v.Releases) != expected.Count || !slices.Contains([]string{"REQUESTED", "OFFERED", "ACCEPTED", "ENDED", "EXPIRED", "CANCELLED"}, v.State) || v.Offer == nil && (v.Terms != "" || v.Substitution || v.State == "OFFERED" || v.State == "ACCEPTED" || v.State == "ENDED") || v.Offer != nil && (v.Offer.Limit < 1 || len(v.Terms) != 64 || v.Substitution != (v.Line != v.Offer.Line) || v.Line.Unit != v.Offer.Line.Unit || v.Line.Quantity != v.Offer.Line.Quantity) {
		return v, checkoutChanged()
	}
	for i, slot := range v.Releases {
		due := expected.Start.Add(time.Duration(i*expected.Interval) * 24 * time.Hour)
		if slot.Sequence != i+1 || !slot.Start.Equal(due) || !slot.End.Equal(due.Add(24*time.Hour)) {
			return v, checkoutChanged()
		}
	}
	return v, nil
}

func (s *svc) goodsScheduleAction(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if r.Method == http.MethodGet {
		v, e := s.getSchedule(r.Context(), id)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		domainkit.Data(w, http.StatusOK, v)
		return
	}
	var in domainkit.GoodsScheduleAction
	var out struct{ Data domainkit.ScheduleRelease }
	pre := func(ctx context.Context) error {
		current, e := s.getSchedule(ctx, id)
		if e != nil {
			return e
		}
		if !slices.Contains([]string{"ACCEPT", "CANCEL", "RELEASE"}, in.Action) || current.Terms != in.Terms ||
			in.Action != "CANCEL" && current.Offer == nil || in.Action == "RELEASE" && (in.Occurrence < 1 || in.Occurrence > current.Count) || in.Action != "RELEASE" && in.Occurrence != 0 {
			return checkoutChanged()
		}
		if in.Action == "RELEASE" {
			slot := current.Releases[in.Occurrence-1]
			if slot.Checkout == nil && (current.State != "ACCEPTED" || slot.State != "AVAILABLE" || s.rt.Now().Before(slot.Start) || !s.rt.Now().Before(slot.End)) {
				return checkoutChanged()
			}
		}
		actor := domainkit.ActorID(ctx)
		body := domainkit.BuyerScheduleAction{Buyer: actor, ID: id, GoodsScheduleAction: in}
		key := security.SHA256Hex([]byte("schedule:" + id.String() + ":" + actor.String() + ":" + r.Header.Get("Idempotency-Key")))
		if e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: goodsSchedulesPath + "/actions", Body: body, IdempotencyKey: key}, &out); e != nil {
			return httpx.ToAppError(e)
		}
		v := out.Data
		if v.ID != id || v.Terms != in.Terms || v.Occurrence != in.Occurrence || v.State != map[string]string{"ACCEPT": "ACCEPTED", "CANCEL": "CANCELLED", "RELEASE": "CHECKOUT_CREATED"}[in.Action] {
			return checkoutChanged()
		}
		if in.Action == "RELEASE" {
			existing := current.Releases[in.Occurrence-1].Checkout
			if v.Checkout == nil || v.Checkout.ValidateV7() != nil || v.Line == nil || *v.Line != current.Offer.Line || existing != nil && *existing != *v.Checkout {
				return checkoutChanged()
			}
		} else if v.Checkout != nil || v.Line != nil {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.goods_schedule_action", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		v := out.Data
		if in.Action == "RELEASE" {
			actor := domainkit.ActorID(ctx)
			lines := []domainkit.CommerceLine{*v.Line}
			tag, e := tx.Exec(ctx, `INSERT INTO commerce_checkouts(id,account_id,lines,state) VALUES($1,$2,$3,'DRAFT') ON CONFLICT DO NOTHING`, v.Checkout, actor, lines)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() == 1 {
				if _, e = tx.Exec(ctx, "INSERT INTO commerce_schedule_checkouts(schedule_id,occurrence,checkout_id,terms_digest) VALUES($1,$2,$3,$4)", id, in.Occurrence, v.Checkout, v.Terms); e != nil {
					return domainkit.Change{}, e
				}
			} else {
				var ok bool
				e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM commerce_schedule_checkouts r JOIN commerce_checkouts c ON c.id=r.checkout_id
 WHERE r.schedule_id=$1 AND r.occurrence=$2 AND r.checkout_id=$3 AND c.account_id=$4 AND c.lines=$5::jsonb AND r.terms_digest=$6)`, id, in.Occurrence, v.Checkout, actor, lines, v.Terms).Scan(&ok)
				if e != nil {
					return domainkit.Change{}, e
				}
				if !ok {
					return domainkit.Change{}, checkoutChanged()
				}
			}
		}
		return domainkit.Change{Body: v, Audit: &audit.Event{Action: "commerce.goods_schedule_action", TargetType: "goods_schedule", TargetID: id, Changes: map[string]any{"action": in.Action, "occurrence": in.Occurrence}}}, nil
	})
}
