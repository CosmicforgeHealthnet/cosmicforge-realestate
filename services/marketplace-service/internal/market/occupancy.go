package market

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// OccupancyChange is a change of who lives in a rented place: somebody leaves,
// joins, or takes the place of somebody else. The holder decides; who joins
// agrees to the words of addendum. The tenancy stays with whoever signed it.
type OccupancyChange struct {
	ID          ids.ID     `json:"id"`
	Source      string     `json:"source_domain"`
	Tenancy     ids.ID     `json:"tenancy_id"`
	Property    ids.ID     `json:"property_id"`
	Unit        *ids.ID    `json:"unit_id"`
	Title       string     `json:"title"`
	Leaving     string     `json:"leaving_name"`
	JoiningName string     `json:"joining_name"`
	JoiningRole string     `json:"joining_role"`
	TakesOver   string     `json:"takes_over"`
	EffectiveOn string     `json:"effective_on"`
	Reason      string     `json:"reason"`
	State       string     `json:"state" schema:"enum=REQUESTED|APPROVED|REFUSED|WITHDRAWN|DECLINED|AGREED"`
	Conditions  string     `json:"conditions"`
	Releases    bool       `json:"releases_leaving"`
	AnsweredAt  *time.Time `json:"answered_at"`
	Addendum    string     `json:"addendum"`
	Digest      string     `json:"addendum_digest"`
	AgreedAt    *time.Time `json:"agreed_at"`
	Version     int64      `json:"version"`
	CreatedAt   time.Time  `json:"created_at"`
}

// OccupancyInput asks the holder. A joining person is an active member of a
// group of the tenant, so they accepted an invitation themselves.
type OccupancyInput struct {
	Tenancy     ids.ID  `json:"tenancy_id" schema:"required"`
	Leaving     string  `json:"leaving_name" schema:"max=200"`
	Joining     *ids.ID `json:"joining_member_id"`
	TakesOver   string  `json:"takes_over" schema:"max=1000"`
	EffectiveOn string  `json:"effective_on" schema:"required,format=date"`
	Reason      string  `json:"reason" schema:"required,min=3,max=1000"`
}

// OccupancyAgreement is the answer of who joins. addendum_digest is that of the
// addendum they read.
type OccupancyAgreement struct {
	Version  int64  `json:"version" schema:"required,min=1"`
	Decision string `json:"decision" schema:"required,enum=AGREE|DECLINE"`
	Digest   string `json:"addendum_digest" schema:"max=64"`
}

const occupancyPath = deskPrefix + "/occupancy-changes"

func (s *Service) occupancyChanges(ctx context.Context, c *Call) (Page[OccupancyChange], error) {
	var out Page[OccupancyChange]
	err := s.call(ctx, c.Account, ids.Nil, http.MethodGet, occupancyPath, "", nil, &out)
	return pageOf(out.Items), err
}

func (s *Service) askOccupancy(ctx context.Context, c *Call, in OccupancyInput, key string) (OccupancyChange, error) {
	var out OccupancyChange
	source, err := s.ownTenancy(ctx, c.Account, in.Tenancy)
	if err != nil {
		return out, err
	}
	body := map[string]any{"tenancy_id": source, "leaving_name": in.Leaving, "takes_over": in.TakesOver, "effective_on": in.EffectiveOn, "reason": in.Reason}
	if in.Joining != nil {
		var account ids.ID
		var name, role string
		err = s.RT.Pool.QueryRow(ctx, `SELECT m.account_id,m.invited_name,m.role FROM market_circle_members m JOIN market_circle_members me ON me.circle_id=m.circle_id AND me.account_id=$2 AND me.state='ACTIVE'
 WHERE m.id=$1 AND m.state='ACTIVE' AND m.account_id<>$2 AND m.role IN ('ROOMMATE','CO_TENANT','OCCUPANT')`, *in.Joining, c.Account).Scan(&account, &name, &role)
		if errors.Is(err, pgx.ErrNoRows) {
			return out, apperrors.NotFound("MEMBER_NOT_FOUND", "Nobody in your groups joined with this number as roommate, co-tenant or occupant.")
		}
		if err != nil {
			return out, err
		}
		body["joining_id"], body["joining_name"], body["joining_role"] = account, name, role
	}
	err = s.call(ctx, c.Account, ids.Nil, http.MethodPost, occupancyPath, key, body, &out)
	return out, err
}

// ownTenancy is the number at the holder of a tenancy that the customer knows
// by its record here.
func (s *Service) ownTenancy(ctx context.Context, account, record ids.ID) (ids.ID, error) {
	var source ids.ID
	err := s.RT.Pool.QueryRow(ctx, `SELECT source_id FROM market_records WHERE id=$1 AND account_id=$2 AND family='TENANCY'`, record, account).Scan(&source)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("TENANCY_NOT_FOUND", "There is no such tenancy in your records.")
	}
	return source, err
}

func occupancyStep[In any](s *Service, step string) func(context.Context, *Call, In, string) (OccupancyChange, error) {
	return func(ctx context.Context, c *Call, in In, key string) (OccupancyChange, error) {
		var out OccupancyChange
		id, err := c.ID("id")
		if err == nil {
			err = s.call(ctx, c.Account, ids.Nil, http.MethodPost, occupancyPath+"/"+id.String()+step, key, in, &out)
		}
		return out, err
	}
}

func changedOccupancy[In any](action string) func(context.Context, pgx.Tx, *Call, In, OccupancyChange) (Done[OccupancyChange], error) {
	return func(ctx context.Context, tx pgx.Tx, c *Call, _ In, o OccupancyChange) (Done[OccupancyChange], error) {
		if err := markRecords(ctx, tx, c.Account); err != nil {
			return Done[OccupancyChange]{}, err
		}
		return done(o, "market.occupancy_change."+action, "occupancy_change", o.ID, map[string]any{"state": o.State})
	}
}

func (s *Service) occupancyRoutes() []Route {
	const tag = "Who lives in a rented place"
	return []Route{
		get("/occupancy-changes", tag, "Changes that I asked for, and approved ones where I am to join", s.occupancyChanges),
		remote(s, "POST", "/occupancy-changes", tag, "Ask the owner that somebody leaves, joins or replaces a roommate. tenancy_id is my own tenancy record", s.askOccupancy, changedOccupancy[OccupancyInput]("asked"), created),
		remote(s, "POST", "/occupancy-changes/{id}/withdraw", tag, "Take back a request that is not finished", occupancyStep[ProjectVersion](s, "/withdraw"), changedOccupancy[ProjectVersion]("withdrawn")),
		remote(s, "POST", "/occupancy-changes/{id}/agree", tag, "Join on the terms of the addendum, or decline", occupancyStep[OccupancyAgreement](s, "/agree"), changedOccupancy[OccupancyAgreement]("answered"), stepUp),
	}
}
