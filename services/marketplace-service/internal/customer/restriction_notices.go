package customer

import (
	"context"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

type suspension struct {
	Event, Category ids.ID
	Version         int64
	After           *ids.ID
}

func queueRestriction(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
	var in struct {
		ID      ids.ID `json:"id"`
		State   string
		Version int64
	}
	if e.AggregateType != "category_case" || e.AggregateID.ValidateV7() != nil || e.EventID.ValidateV7() != nil || e.OccurredAt.IsZero() || e.DecodePayload(&in) != nil || in.ID != e.AggregateID || in.Version < 1 {
		return events.Permanent(errors.New("invalid restriction hint"))
	}
	if in.State != "SUSPENDED" {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO customer_restriction_sources(event_id,category_case_id,grant_version,expires_at)
 SELECT $1,$2,$3,least(now(),$4::timestamptz)+interval '24 hours' WHERE $4::timestamptz>now()-interval '24 hours'
 AND $4::timestamptz<now()+interval '1 minute' ON CONFLICT(event_id) DO NOTHING`, e.EventID, in.ID, in.Version, e.OccurredAt)
	return err
}

// A suspension hint never nominates a customer. Read small signed pages from
// Provider, then ask for the exact customer again before a push attempt.
func (s *svc) restrictionProof(ctx context.Context, h suspension, target *ids.ID) (domainkit.RestrictionRecipients, bool) {
	var out struct {
		Data domainkit.RestrictionRecipients
	}
	req := httpx.Request{Method: "POST", Path: "/internal/v1/vendor-artisan/restriction-notices/" + h.Event.String(), Body: domainkit.RestrictionLookup{After: h.After, Target: target}}
	if err := s.deps.Artisans.Do(requestcontext.WithRequestID(ctx, ids.New().String()), req, &out); err != nil {
		var remote *httpx.RemoteError
		if target != nil && errors.As(err, &remote) && remote.Status == 404 && remote.Code == "RELATIONSHIP_NOT_FOUND" {
			return domainkit.RestrictionRecipients{}, true
		}
		return out.Data, false
	}
	d := out.Data
	if d.Event != h.Event || d.Category != h.Category || d.Version != h.Version || !d.Until.After(s.rt.Now()) || d.Until.After(s.rt.Now().Add(24*time.Hour)) || d.Buyers == nil || len(d.Buyers) > 50 {
		return d, false
	}
	prev := h.After
	for _, buyer := range d.Buyers {
		if buyer.ValidateV7() != nil || prev != nil && buyer.String() <= prev.String() || target != nil && buyer != *target {
			return d, false
		}
		prev = &buyer
	}
	return d, true
}

func (s *svc) sweepRestrictions(ctx context.Context) error {
	if s.deps.Artisans == nil {
		return nil
	}
	rows, err := s.rt.Pool.Query(ctx, `WITH due AS (SELECT event_id FROM customer_restriction_sources WHERE next_attempt<=now() AND expires_at>now() ORDER BY next_attempt,event_id LIMIT 5 FOR UPDATE SKIP LOCKED)
 UPDATE customer_restriction_sources r SET next_attempt=now()+interval '2 minutes' FROM due
 WHERE r.event_id=due.event_id RETURNING r.event_id,category_case_id,grant_version,after_buyer`)
	if err != nil {
		return err
	}
	hints, err := pgx.CollectRows(rows, pgx.RowToStructByPos[suspension])
	if err != nil {
		return err
	}
	for _, h := range hints {
		d, ok := s.restrictionProof(ctx, h, nil)
		if !ok {
			continue
		}
		if err = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			var next *ids.ID
			if len(d.Buyers) == 50 {
				next = &d.Buyers[49]
			}
			tag, e := tx.Exec(ctx, `UPDATE customer_restriction_sources SET after_buyer=$3,next_attempt=now()+CASE WHEN $3::uuid IS NULL THEN interval '1 hour' ELSE interval '30 seconds' END
 WHERE event_id=$1 AND after_buyer IS NOT DISTINCT FROM $2::uuid AND expires_at>now()`, d.Event, h.After, next)
			if e != nil || tag.RowsAffected() != 1 {
				return e
			}
			for _, buyer := range d.Buyers {
				_, e = tx.Exec(ctx, `INSERT INTO customer_restriction_notices(id,event_id,buyer_id,expires_at)
 SELECT $1,r.event_id,a.id,least(r.expires_at,$4) FROM domain_accounts a,customer_restriction_sources r
 WHERE a.status='ACTIVE' AND a.id=$3 AND r.event_id=$2 ON CONFLICT(event_id,buyer_id) DO NOTHING`, ids.New(), d.Event, buyer, d.Until)
				if e != nil {
					return e
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return s.sendRestrictions(ctx)
}

type restrictionTask struct {
	ID, Event, Category, Buyer ids.ID
	Version                    int64
	State                      string
	Attempts, Polls            int
	Notification               *ids.ID
}

func (s *svc) sendRestrictions(ctx context.Context) error {
	if _, err := s.rt.Pool.Exec(ctx, `UPDATE customer_restriction_notices SET next_attempt=NULL,
 state=CASE WHEN state='ACCEPTED' THEN 'UNKNOWN' WHEN expires_at<=now() THEN 'EXPIRED' ELSE 'EXHAUSTED' END
 WHERE next_attempt<=now() AND ((state='PENDING' AND (expires_at<=now() OR attempts>=6))
 OR (state='ACCEPTED' AND (expires_at+interval '1 day'<=now() OR polls>=30)))`); err != nil {
		return err
	}
	if s.deps.Notifications == nil {
		return nil
	}
	rows, err := s.rt.Pool.Query(ctx, `WITH due AS (SELECT id FROM customer_restriction_notices WHERE next_attempt<=now() ORDER BY next_attempt,id LIMIT 10 FOR UPDATE SKIP LOCKED)
 UPDATE customer_restriction_notices n SET attempts=attempts+(state='PENDING')::int,polls=polls+(state='ACCEPTED')::int,
 next_attempt=now()+CASE WHEN state='ACCEPTED' THEN interval '60 seconds' ELSE interval '1 minute'*power(2,attempts) END
 FROM due,customer_restriction_sources r WHERE n.id=due.id AND r.event_id=n.event_id
 RETURNING n.id,n.event_id,r.category_case_id,n.buyer_id,r.grant_version,n.state,n.attempts,n.polls,n.notification_id`)
	if err != nil {
		return err
	}
	tasks, err := pgx.CollectRows(rows, pgx.RowToStructByPos[restrictionTask])
	if err != nil {
		return err
	}
	for _, t := range tasks {
		state := ""
		var notice *ids.ID
		if t.State == "PENDING" {
			d, ok := s.restrictionProof(ctx, suspension{Event: t.Event, Category: t.Category, Version: t.Version}, &t.Buyer)
			if !ok {
				continue
			}
			var active bool
			if err = s.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM domain_accounts a JOIN customer_restriction_notices n ON n.buyer_id=a.id WHERE a.id=$1 AND a.status='ACTIVE' AND n.id=$2 AND n.expires_at>now())`, t.Buyer, t.ID).Scan(&active); err != nil {
				return err
			}
			if !active || len(d.Buyers) != 1 {
				state = "INACTIVE"
			}
		}
		if state == "" {
			state, notice = domainkit.PushReceipt(requestcontext.WithRequestID(ctx, ids.New().String()), s.deps.Notifications, platform.MarketplaceService, t.Buyer, "restriction:"+t.ID.String(), "marketplace.provider_restriction", "TRANSACTIONAL", t.Notification)
		}
		if state == "" {
			continue
		}
		_, err = s.rt.Pool.Exec(ctx, `UPDATE customer_restriction_notices SET state=$5,notification_id=$6,
 next_attempt=CASE WHEN $5='ACCEPTED' AND state='PENDING' THEN now() WHEN $5='ACCEPTED' THEN next_attempt END
 WHERE id=$1 AND state=$2 AND attempts=$3 AND polls=$4`, t.ID, t.State, t.Attempts, t.Polls, state, notice)
		if err != nil {
			return err
		}
	}
	return nil
}
