package market

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Rewards are points and no money. A programme says before what it costs and
// gives. Nothing is given for a review, whatever it says, and no reward
// changes a price or hides a fee.

// Programme is what the platform offers now.
type Programme struct {
	ID        ids.ID    `json:"id"`
	Kind      string    `json:"kind" schema:"enum=REFERRAL|RENEWAL|ON_TIME_PAYMENT|COMPLETED_STAY"`
	Title     string    `json:"title"`
	Terms     string    `json:"terms"`
	Points    int       `json:"points"`
	Newcomer  int       `json:"newcomer_points"`
	Limit     int       `json:"yearly_limit"`
	Benefit   string    `json:"benefit"`
	Costs     int       `json:"benefit_points"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
	State     string    `json:"state" schema:"enum=LIVE|ENDED"`
	CreatedAt time.Time `json:"created_at"`
}

// RewardEntry is one line of the points account.
type RewardEntry struct {
	ID        ids.ID    `json:"id"`
	Points    int       `json:"points"`
	Kind      string    `json:"kind" schema:"enum=EARNED|REVERSED|USED|RETURNED"`
	Programme string    `json:"programme"`
	Note      string    `json:"note"`
	At        time.Time `json:"at"`
}

// RewardUse is a benefit that was asked for.
type RewardUse struct {
	ID        ids.ID    `json:"id"`
	Benefit   string    `json:"benefit"`
	Points    int       `json:"points"`
	State     string    `json:"state" schema:"enum=REQUESTED|GIVEN|REFUSED"`
	Reference string    `json:"reference"`
	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"created_at"`
}

// Referral is a person who came with my code. They are not named.
type Referral struct {
	ID        ids.ID    `json:"id"`
	State     string    `json:"state" schema:"enum=JOINED|REWARDED|REFUSED|REVERSED"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Rewards is everything about my points.
type Rewards struct {
	Balance    int64         `json:"balance"`
	Programmes []Programme   `json:"programmes"`
	Entries    []RewardEntry `json:"entries"`
	Uses       []RewardUse   `json:"uses"`
	Code       string        `json:"referral_code"`
	Referrals  []Referral    `json:"referrals"`
	Notice     string        `json:"notice"`
}

const programmeFields = `id,kind,title,terms,points,newcomer_points,yearly_limit,benefit,benefit_points,starts_at,ends_at,state,created_at`

func rowsOf[T any](ctx context.Context, q database.Querier, sql string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[T])
	if out == nil {
		out = []T{}
	}
	return out, err
}

func (s *Service) rewards(ctx context.Context, q database.Querier, account ids.ID) (Rewards, error) {
	out := Rewards{Notice: "Points are no money. No reward is given for a review, and none changes a price."}
	err := q.QueryRow(ctx, `SELECT coalesce(sum(points),0),coalesce((SELECT code FROM market_referral_codes WHERE account_id=$1),'') FROM market_reward_entries WHERE account_id=$1`, account).Scan(&out.Balance, &out.Code)
	if err != nil {
		return out, err
	}
	if out.Programmes, err = rowsOf[Programme](ctx, q, `SELECT `+programmeFields+` FROM market_reward_programmes WHERE state='LIVE' AND starts_at<=$1 AND ends_at>$1 ORDER BY kind`, s.RT.Now()); err != nil {
		return out, err
	}
	if out.Entries, err = rowsOf[RewardEntry](ctx, q, `SELECT e.id,e.points,e.kind,p.title,e.note,e.created_at FROM market_reward_entries e JOIN market_reward_programmes p ON p.id=e.programme_id WHERE e.account_id=$1 ORDER BY e.id DESC LIMIT 100`, account); err != nil {
		return out, err
	}
	if out.Uses, err = rowsOf[RewardUse](ctx, q, `SELECT id,benefit,points,state,reference,version,created_at FROM market_reward_uses WHERE account_id=$1 ORDER BY id DESC LIMIT 50`, account); err != nil {
		return out, err
	}
	out.Referrals, err = rowsOf[Referral](ctx, q, `SELECT id,state,reason,created_at,updated_at FROM market_referrals WHERE referrer_id=$1 ORDER BY id DESC LIMIT 100`, account)
	return out, err
}

func (s *Service) myRewards(ctx context.Context, c *Call) (Rewards, error) {
	return s.rewards(ctx, s.RT.Pool, c.Account)
}

func (s *Service) rewarded(ctx context.Context, tx pgx.Tx, c *Call, action string, id ids.ID, err error) (Done[Rewards], error) {
	if err != nil {
		return Done[Rewards]{}, err
	}
	out, err := s.rewards(ctx, tx, c.Account)
	if err != nil {
		return Done[Rewards]{}, err
	}
	return done(out, "market.reward."+action, "reward", id, nil)
}

const codeLetters = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func (s *Service) makeCode(ctx context.Context, tx pgx.Tx, c *Call, _ None) (Done[Rewards], error) {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		return Done[Rewards]{}, err
	}
	for i := range raw {
		raw[i] = codeLetters[int(raw[i])%len(codeLetters)]
	}
	_, err := tx.Exec(ctx, `INSERT INTO market_referral_codes(account_id,code) VALUES($1,$2) ON CONFLICT (account_id) DO NOTHING`, c.Account, string(raw))
	return s.rewarded(ctx, tx, c, "code_made", c.Account, err)
}

// JoinInput names the code of who invited me.
type JoinInput struct {
	Code string `json:"code" schema:"required,min=8,max=8"`
}

// joinBy keeps who invited a new account. The answer to a wrong, an own or a
// closed code is the same: it tells nothing about another account.
func (s *Service) joinBy(ctx context.Context, tx pgx.Tx, c *Call, in JoinInput) (Done[Rewards], error) {
	refuse := func() (Done[Rewards], error) {
		return Done[Rewards]{}, apperrors.Conflict("REFERRAL_NOT_POSSIBLE", "This code cannot be used by this account.")
	}
	var referrer ids.ID
	var same, fresh bool
	// An address with a +suffix or, at one large provider, with other dots
	// reaches the same person.
	const plain = `regexp_replace(CASE WHEN split_part(%[1]s.email,'@',2) IN ('gmail.com','googlemail.com') THEN replace(split_part(split_part(%[1]s.email,'@',1),'+',1),'.','')||'@gmail.com' ELSE split_part(split_part(%[1]s.email,'@',1),'+',1)||'@'||split_part(%[1]s.email,'@',2) END,'^@','')`
	err := tx.QueryRow(ctx, `SELECT r.id,r.id=n.id OR `+strings.ReplaceAll(plain, "%[1]s", "r")+`=`+strings.ReplaceAll(plain, "%[1]s", "n")+` OR r.phone=n.phone AND r.phone IS NOT NULL
  OR EXISTS (SELECT FROM ownesto_profiles x JOIN ownesto_profiles y ON y.ownesto_id=x.ownesto_id WHERE x.account_id=r.id AND y.account_id=n.id)
  OR EXISTS (SELECT FROM market_referrals b WHERE b.newcomer_id=r.id AND b.referrer_id=n.id),
 n.created_at>$3::timestamptz-interval '30 days' AND NOT EXISTS (SELECT FROM market_records m WHERE m.account_id=n.id)
 FROM market_referral_codes k JOIN domain_accounts r ON r.id=k.account_id AND r.status='ACTIVE' CROSS JOIN domain_accounts n WHERE k.code=$1 AND n.id=$2`, strings.ToUpper(in.Code), c.Account, s.RT.Now()).Scan(&referrer, &same, &fresh)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (same || !fresh) {
		return refuse()
	}
	if err != nil {
		return Done[Rewards]{}, err
	}
	id := ids.New()
	tag, err := tx.Exec(ctx, `INSERT INTO market_referrals(id,referrer_id,newcomer_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, id, referrer, c.Account)
	if err == nil && tag.RowsAffected() == 0 {
		return refuse()
	}
	return s.rewarded(ctx, tx, c, "joined", id, err)
}

// UseInput spends points on the benefit of one programme.
type UseInput struct {
	Programme ids.ID `json:"programme_id" schema:"required"`
}

func (s *Service) useReward(ctx context.Context, tx pgx.Tx, c *Call, in UseInput) (Done[Rewards], error) {
	if _, err := tx.Exec(ctx, `SELECT FROM domain_accounts WHERE id=$1 FOR UPDATE`, c.Account); err != nil {
		return Done[Rewards]{}, err
	}
	var benefit string
	var cost int
	var balance int64
	err := tx.QueryRow(ctx, `SELECT benefit,benefit_points,(SELECT coalesce(sum(points),0) FROM market_reward_entries WHERE account_id=$2) FROM market_reward_programmes WHERE id=$1`, in.Programme, c.Account).Scan(&benefit, &cost, &balance)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("PROGRAMME_NOT_FOUND", "There is no such programme.")
	}
	if err == nil && balance < int64(cost) {
		err = apperrors.Conflict("NOT_ENOUGH_POINTS", "There are not enough points for this.")
	}
	id := ids.New()
	if err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO market_reward_uses(id,account_id,programme_id,benefit,points) VALUES($1,$2,$3,$4,$5)`, id, c.Account, in.Programme, benefit, cost)
	}
	if err == nil {
		err = rewardEntry(ctx, tx, c.Account, in.Programme, -cost, "USED", id, benefit)
	}
	return s.rewarded(ctx, tx, c, "used", id, err)
}

func rewardEntry(ctx context.Context, tx pgx.Tx, account, programme ids.ID, points int, kind string, source ids.ID, note string) error {
	_, err := tx.Exec(ctx, `INSERT INTO market_reward_entries(id,account_id,programme_id,points,kind,source_id,note) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (account_id,kind,source_id) DO NOTHING`, ids.New(), account, programme, points, kind, source, note)
	return err
}

// earned are the events that a programme rewards. Each is a record that the
// other side confirmed, so nobody can claim one.
const earned = `SELECT p.id,p.points,r.account_id,r.id FROM market_reward_programmes p JOIN market_records r ON r.changed_at>=p.starts_at AND r.changed_at<p.ends_at AND (
  p.kind='RENEWAL' AND r.family='RENEWAL' AND r.state IN ('ACCEPTED','AGREED','COMPLETED','RENEWED') OR p.kind='COMPLETED_STAY' AND r.family='STAY' AND r.state IN ('CHECKED_OUT','COMPLETED')
  OR p.kind='ON_TIME_PAYMENT' AND r.family='RENT' AND r.state IN ('PAID','SETTLED') AND r.changed_at<r.respond_by+interval '1 day')
 WHERE p.state='LIVE' AND p.kind<>'REFERRAL' AND NOT EXISTS (SELECT FROM market_reward_entries e WHERE e.account_id=r.account_id AND e.kind='EARNED' AND e.source_id=r.id)
 AND (SELECT count(*) FROM market_reward_entries e WHERE e.account_id=r.account_id AND e.programme_id=p.id AND e.kind='EARNED' AND e.created_at>$1::timestamptz-interval '1 year')<p.yearly_limit ORDER BY r.changed_at,r.id LIMIT 1`

// SweepRewards books what was earned: one entry for one event, and for a
// referral only after the newcomer completed a first deal.
func (s *Service) SweepRewards(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.RT.Pool, func(tx pgx.Tx) error {
		var alone bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtext('market-rewards'))`).Scan(&alone); err != nil || !alone {
			return err
		}
		now := s.RT.Now()
		for range 200 {
			var programme, account, source ids.ID
			var points int
			err := tx.QueryRow(ctx, earned, now).Scan(&programme, &points, &account, &source)
			if errors.Is(err, pgx.ErrNoRows) {
				break
			}
			if err == nil {
				err = rewardEntry(ctx, tx, account, programme, points, "EARNED", source, "")
			}
			if err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `SELECT f.id,f.referrer_id,f.newcomer_id,d.id,p.id,p.points,p.newcomer_points,(SELECT count(*) FROM market_reward_entries e JOIN market_referrals o ON o.id=e.source_id WHERE e.account_id=f.referrer_id AND o.referrer_id=f.referrer_id AND e.kind='EARNED' AND e.created_at>$1::timestamptz-interval '1 year')>=p.yearly_limit
 FROM market_referrals f JOIN market_reward_programmes p ON p.kind='REFERRAL' AND p.state='LIVE' AND f.created_at>=p.starts_at AND f.created_at<p.ends_at
 JOIN LATERAL (SELECT r.id FROM market_records r WHERE r.account_id=f.newcomer_id AND (r.family='STAY' AND r.state IN ('CHECKED_OUT','COMPLETED') OR r.family='TENANCY' AND r.state IN ('ACTIVE','ENDED') OR r.family='PURCHASE' AND r.state IN ('COMPLETED','CLOSED')) ORDER BY r.changed_at LIMIT 1) d ON true
 WHERE f.state='JOINED' ORDER BY f.id LIMIT 100 FOR UPDATE OF f`, now)
		if err != nil {
			return err
		}
		type due struct {
			ID, Referrer, Newcomer, Record, Programme ids.ID
			Points, Welcome                           int
			Full                                      bool
		}
		list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[due])
		if err != nil {
			return err
		}
		booked := map[ids.ID]bool{}
		for _, d := range list {
			if booked[d.Referrer] {
				continue // the yearly limit is counted again in the next round
			}
			booked[d.Referrer] = true
			state, reason := "REWARDED", ""
			if d.Full {
				state, reason = "REFUSED", "YEARLY_LIMIT"
			} else if err = rewardEntry(ctx, tx, d.Referrer, d.Programme, d.Points, "EARNED", d.ID, "Referral"); err != nil {
				return err
			}
			if d.Welcome > 0 {
				if err = rewardEntry(ctx, tx, d.Newcomer, d.Programme, d.Welcome, "EARNED", d.ID, "Welcome"); err != nil {
					return err
				}
			}
			if _, err = tx.Exec(ctx, `UPDATE market_referrals SET state=$2,reason=$3,record_id=$4,updated_at=$5 WHERE id=$1`, d.ID, state, reason, d.Record, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// ---------------------------------------------------------------- staff

// ProgrammeInput starts a programme. It ends the one of the same kind.
type ProgrammeInput struct {
	Kind     string    `json:"kind" schema:"required,enum=REFERRAL|RENEWAL|ON_TIME_PAYMENT|COMPLETED_STAY"`
	Title    string    `json:"title" schema:"required,min=3,max=200"`
	Terms    string    `json:"terms" schema:"required,min=20,max=4000"`
	Points   int       `json:"points" schema:"required,min=1,max=1000000"`
	Newcomer int       `json:"newcomer_points" schema:"min=0,max=1000000"`
	Limit    int       `json:"yearly_limit" schema:"required,min=1,max=1000"`
	Benefit  string    `json:"benefit" schema:"required,min=3,max=300"`
	Costs    int       `json:"benefit_points" schema:"required,min=1"`
	StartsAt time.Time `json:"starts_at" schema:"required"`
	EndsAt   time.Time `json:"ends_at" schema:"required"`
}

func (s *Service) startProgramme(ctx context.Context, tx pgx.Tx, c *Call, in ProgrammeInput) (Done[Programme], error) {
	if err := staffOnly(c); err != nil {
		return Done[Programme]{}, err
	}
	if !in.EndsAt.After(in.StartsAt) || !in.EndsAt.After(s.RT.Now()) || in.Newcomer > 0 && in.Kind != "REFERRAL" {
		return Done[Programme]{}, apperrors.InvalidRequest("State a period that is not over. Only a referral has points for the newcomer.")
	}
	if _, err := tx.Exec(ctx, `UPDATE market_reward_programmes SET state='ENDED' WHERE kind=$1 AND state='LIVE'`, in.Kind); err != nil {
		return Done[Programme]{}, err
	}
	id := ids.New()
	list, err := rowsOf[Programme](ctx, tx, `INSERT INTO market_reward_programmes(id,kind,title,terms,points,newcomer_points,yearly_limit,benefit,benefit_points,starts_at,ends_at,recorded_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING `+programmeFields, id, in.Kind, in.Title, in.Terms, in.Points, in.Newcomer, in.Limit, in.Benefit, in.Costs, in.StartsAt, in.EndsAt, c.Account)
	if err != nil {
		return Done[Programme]{}, err
	}
	return done(list[0], "market.reward_programme.started", "reward_programme", id, map[string]any{"kind": in.Kind, "points": in.Points})
}

// ReferralRow is a referral as staff examine it.
type ReferralRow struct {
	ID       ids.ID    `json:"id"`
	Referrer ids.ID    `json:"referrer_id"`
	Newcomer ids.ID    `json:"newcomer_id"`
	State    string    `json:"state"`
	Reason   string    `json:"reason"`
	Record   *ids.ID   `json:"record_id"`
	Created  time.Time `json:"created_at"`
}

const referralFields = `id,referrer_id,newcomer_id,state,reason,record_id,created_at`

func (s *Service) reverseReferral(ctx context.Context, tx pgx.Tx, c *Call, in ReasonInput) (Done[ReferralRow], error) {
	id, err := c.ID("id")
	if err == nil {
		err = staffOnly(c)
	}
	if err != nil {
		return Done[ReferralRow]{}, err
	}
	list, err := rowsOf[ReferralRow](ctx, tx, `UPDATE market_referrals SET state='REVERSED',reason=$2,updated_at=$3 WHERE id=$1 AND state<>'REVERSED' RETURNING `+referralFields, id, in.Reason, s.RT.Now())
	if err == nil && len(list) == 0 {
		err = apperrors.NotFound("REFERRAL_NOT_FOUND", "There is no such referral to reverse.")
	}
	if err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO market_reward_entries(id,account_id,programme_id,points,kind,source_id,note) SELECT gen_random_uuid(),account_id,programme_id,-points,'REVERSED',source_id,$2 FROM market_reward_entries WHERE source_id=$1 AND kind='EARNED' ON CONFLICT DO NOTHING`, id, in.Reason)
	}
	if err != nil {
		return Done[ReferralRow]{}, err
	}
	return done(list[0], "market.referral.reversed", "referral", id, map[string]any{"reason": in.Reason})
}

// UseDecision gives or refuses a benefit. Refusing returns the points.
type UseDecision struct {
	Version   int64  `json:"version" schema:"required"`
	Decision  string `json:"decision" schema:"required,enum=GIVEN|REFUSED"`
	Reference string `json:"reference" schema:"required,min=3,max=300"`
}

func (s *Service) decideUse(ctx context.Context, tx pgx.Tx, c *Call, in UseDecision) (Done[RewardUse], error) {
	id, err := c.ID("id")
	if err == nil {
		err = staffOnly(c)
	}
	if err != nil {
		return Done[RewardUse]{}, err
	}
	list, err := rowsOf[RewardUse](ctx, tx, `UPDATE market_reward_uses SET state=$3,reference=$4,decided_by=$5,updated_at=$6,version=version+1 WHERE id=$1 AND version=$2 AND state='REQUESTED' RETURNING id,benefit,points,state,reference,version,created_at`, id, in.Version, in.Decision, in.Reference, c.Account, s.RT.Now())
	if err == nil && len(list) == 0 {
		err = apperrors.Conflict("USE_CHANGED", "Read the request again.")
	}
	if err == nil && in.Decision == "REFUSED" {
		_, err = tx.Exec(ctx, `INSERT INTO market_reward_entries(id,account_id,programme_id,points,kind,source_id,note) SELECT $2,account_id,programme_id,points,'RETURNED',id,$3 FROM market_reward_uses WHERE id=$1`, id, ids.New(), in.Reference)
	}
	if err != nil {
		return Done[RewardUse]{}, err
	}
	return done(list[0], "market.reward_use.decided", "reward_use", id, map[string]any{"decision": in.Decision})
}

func (s *Service) rewardRoutes() []Route {
	const tag = "Rewards"
	return []Route{
		get("/rewards", tag, "My points, what is offered, my referral code and who came with it. Reviews earn nothing", s.myRewards),
		command(s, "POST", "/rewards/referral-code", tag, "Make my referral code, once", s.makeCode),
		command(s, "POST", "/rewards/referrals", tag, "Say who invited me. Only a new account without deals can", s.joinBy, created),
		command(s, "POST", "/rewards/uses", tag, "Spend points on the benefit of a programme", s.useReward, created),
		get("/marketplace/rewards/referrals", tag, "Referrals, newest first, to find abuse", func(ctx context.Context, _ *Call) (Page[ReferralRow], error) {
			list, err := rowsOf[ReferralRow](ctx, s.RT.Pool, `SELECT `+referralFields+` FROM market_referrals ORDER BY id DESC LIMIT 200`)
			return pageOf(list), err
		}, internal),
		get("/marketplace/rewards/uses", tag, "Benefits that wait for a decision", func(ctx context.Context, _ *Call) (Page[RewardUse], error) {
			list, err := rowsOf[RewardUse](ctx, s.RT.Pool, `SELECT id,benefit,points,state,reference,version,created_at FROM market_reward_uses WHERE state='REQUESTED' ORDER BY created_at LIMIT 200`)
			return pageOf(list), err
		}, internal),
		command(s, "POST", "/marketplace/rewards/programmes", tag, "Start a programme. The running one of the same kind ends", s.startProgramme, internal, created),
		command(s, "POST", "/marketplace/rewards/referrals/{id}/reverse", tag, "Take a fraudulent referral back with everything it earned", s.reverseReferral, internal),
		command(s, "POST", "/marketplace/rewards/uses/{id}/decision", tag, "Give a benefit, or refuse it and return the points", s.decideUse, internal),
	}
}
