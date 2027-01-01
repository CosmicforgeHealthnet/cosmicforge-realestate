package projects

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// OccupancyInput asks the holder for a change of who lives in a rented place.
// Marketplace names the joining person, who accepted an invitation there.
type OccupancyInput struct {
	Tenancy     ids.ID  `json:"tenancy_id"`
	Leaving     string  `json:"leaving_name"`
	Joining     *ids.ID `json:"joining_id"`
	JoiningName string  `json:"joining_name"`
	JoiningRole string  `json:"joining_role"`
	TakesOver   string  `json:"takes_over"`
	EffectiveOn string  `json:"effective_on"`
	Reason      string  `json:"reason"`
}

// Occupancy is one change with its addendum. No account is shown in it.
type Occupancy struct {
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
	State       string     `json:"state"`
	Conditions  string     `json:"conditions"`
	Releases    bool       `json:"releases_leaving"`
	AnsweredAt  *time.Time `json:"answered_at"`
	Addendum    string     `json:"addendum"`
	Digest      string     `json:"addendum_digest"`
	AgreedAt    *time.Time `json:"agreed_at"`
	Version     int64      `json:"version"`
	CreatedAt   time.Time  `json:"created_at"`
}

const occupancyFields = `id,source_domain,tenancy_id,property_id,unit_id,title,leaving_name,joining_name,joining_role,takes_over,to_char(effective_on,'YYYY-MM-DD'),reason,state,conditions,releases_leaving,answered_at,addendum,addendum_digest,agreed_at,version,created_at`

const liveTenancy = ` FROM property_operations.origin_customer_records($1) WHERE kind='tenancy' AND id=$2 AND property_id IS NOT NULL AND state NOT IN ('DRAFT','PENDING_SIGNATURE','ENDED','TERMINATED','CANCELLED','EXPIRED','CLOSED')`

var errNoOccupancy = apperrors.NotFound("OCCUPANCY_CHANGE_NOT_FOUND", "There is no such request, or it changed since you read it.")

func occupancy(ctx context.Context, q database.Querier, id ids.ID) (Occupancy, error) {
	list, err := all[Occupancy](ctx, q, `SELECT `+occupancyFields+` FROM property_operations.occupancy_changes WHERE id=$1`, id)
	if err == nil && len(list) == 0 {
		err = errNoOccupancy
	}
	if err != nil {
		return Occupancy{}, err
	}
	return list[0], nil
}

// AskOccupancy is the question of the tenant who signed.
func AskOccupancy(ctx context.Context, tx pgx.Tx, who ids.ID, in OccupancyInput, now time.Time) (Occupancy, error) {
	in.Leaving, in.Reason, in.TakesOver = strings.TrimSpace(in.Leaving), strings.TrimSpace(in.Reason), strings.TrimSpace(in.TakesOver)
	joins := in.Joining != nil
	switch {
	case in.Leaving == "" && !joins:
		return Occupancy{}, apperrors.InvalidRequest("Say who leaves, who joins, or both.")
	case joins && (in.Joining.ValidateV7() != nil || *in.Joining == who || in.JoiningName == "" || !slices.Contains([]string{"ROOMMATE", "CO_TENANT", "OCCUPANT"}, in.JoiningRole) || in.TakesOver == ""):
		return Occupancy{}, apperrors.InvalidRequest("Name another person who joins, their role and what they take over.")
	case !joins && (in.JoiningName != "" || in.JoiningRole != "" || in.TakesOver != ""):
		return Occupancy{}, apperrors.InvalidRequest("Nobody takes anything over when nobody joins.")
	case len(in.Reason) < 3 || len(in.Reason) > 1000 || len(in.TakesOver) > 1000 || len(in.Leaving) > 200 || len(in.JoiningName) > 200:
		return Occupancy{}, apperrors.InvalidRequest("Give a reason. Names take 200 characters, the texts 1000.")
	}
	from, err := day(in.EffectiveOn)
	if err != nil {
		return Occupancy{}, err
	}
	if from.Before(now.AddDate(0, 0, -1)) || from.After(now.AddDate(1, 0, 0)) {
		return Occupancy{}, apperrors.InvalidRequest("The change begins within the next year.")
	}
	var source, title string
	var property ids.ID
	var unit *ids.ID
	err = tx.QueryRow(ctx, `SELECT source_domain,property_id,unit_id,coalesce(nullif(title,''),'Rented place')`+liveTenancy, who, in.Tenancy).Scan(&source, &property, &unit, &title)
	if errors.Is(err, pgx.ErrNoRows) {
		return Occupancy{}, apperrors.NotFound("TENANCY_NOT_FOUND", "There is no current tenancy of yours with this number.")
	}
	if err != nil {
		return Occupancy{}, err
	}
	id := ids.New()
	_, err = tx.Exec(ctx, `INSERT INTO property_operations.occupancy_changes(id,customer_id,source_domain,tenancy_id,property_id,unit_id,title,leaving_name,joining_id,joining_name,joining_role,takes_over,effective_on,reason,state,created_at,updated_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,'REQUESTED',$15,$15)`, id, who, source, in.Tenancy, property, unit, title, in.Leaving, in.Joining, in.JoiningName, in.JoiningRole, in.TakesOver, from, in.Reason, now)
	if unique(err) {
		return Occupancy{}, apperrors.Conflict("OCCUPANCY_CHANGE_OPEN", "Another change of this tenancy is not finished yet.")
	}
	if err != nil {
		return Occupancy{}, err
	}
	return occupancy(ctx, tx, id)
}

// Occupancies are what one customer asked, and what they were asked to agree to.
// A joining person reads a change only after the holder approved it.
func Occupancies(ctx context.Context, q database.Querier, who ids.ID) ([]Occupancy, error) {
	return all[Occupancy](ctx, q, `SELECT `+occupancyFields+` FROM property_operations.occupancy_changes WHERE customer_id=$1 OR joining_id=$1 AND state IN ('APPROVED','DECLINED','AGREED') ORDER BY id DESC LIMIT 200`, who)
}

// WithdrawOccupancy ends the tenant's own request before everybody agreed.
func WithdrawOccupancy(ctx context.Context, tx pgx.Tx, id, who ids.ID, in VersionInput, now time.Time) (Occupancy, error) {
	tag, err := tx.Exec(ctx, `UPDATE property_operations.occupancy_changes SET state='WITHDRAWN',version=version+1,updated_at=$4 WHERE id=$1 AND customer_id=$2 AND version=$3 AND state IN ('REQUESTED','APPROVED')`, id, who, in.Version, now)
	if err == nil && tag.RowsAffected() == 0 {
		err = errNoOccupancy
	}
	if err != nil {
		return Occupancy{}, err
	}
	return occupancy(ctx, tx, id)
}

// HolderOccupancies are the changes in places the caller holds now.
func HolderOccupancies(ctx context.Context, q database.Querier, h Holder) ([]Occupancy, error) {
	return all[Occupancy](ctx, q, `SELECT `+occupancyFields+` FROM property_operations.occupancy_changes w WHERE `+held+` ORDER BY state='REQUESTED' DESC,id DESC LIMIT 200`, h.Account, h.Org)
}

// OccupancyAnswer is the holder's decision. ReleasesLeaving says that who
// leaves owes nothing that arises after the day of the change.
type OccupancyAnswer struct {
	Version    int64  `json:"version"`
	Decision   string `json:"decision"`
	Conditions string `json:"conditions"`
	Releases   bool   `json:"releases_leaving"`
}

// AnswerOccupancy approves or refuses. An approval writes the addendum; when
// somebody joins it takes effect only after that person agreed.
func AnswerOccupancy(ctx context.Context, tx pgx.Tx, id, by ids.ID, h Holder, in OccupancyAnswer, now time.Time) (Occupancy, error) {
	approve := in.Decision == "APPROVE"
	in.Conditions = strings.TrimSpace(in.Conditions)
	if !approve && in.Decision != "REFUSE" || len(in.Conditions) > 2000 || !approve && (len(in.Conditions) < 3 || in.Releases) {
		return Occupancy{}, apperrors.InvalidRequest("Decide APPROVE or REFUSE, and give the reason in conditions when you refuse.")
	}
	var customer ids.ID
	err := tx.QueryRow(ctx, `SELECT customer_id FROM property_operations.occupancy_changes w WHERE w.id=$3 AND w.version=$4 AND w.state='REQUESTED' AND `+held+` FOR UPDATE`, h.Account, h.Org, id, in.Version).Scan(&customer)
	if errors.Is(err, pgx.ErrNoRows) {
		return Occupancy{}, errNoOccupancy
	}
	if err != nil {
		return Occupancy{}, err
	}
	c, err := occupancy(ctx, tx, id)
	if err != nil {
		return Occupancy{}, err
	}
	state, text, digest := "REFUSED", "", ""
	var agreed *time.Time
	if approve {
		if in.Releases && c.Leaving == "" {
			return Occupancy{}, apperrors.InvalidRequest("Nobody leaves who could be released.")
		}
		if err = tenancyLives(ctx, tx, customer, c.Tenancy); err != nil {
			return Occupancy{}, err
		}
		c.Conditions, c.Releases = in.Conditions, in.Releases
		text = addendum(c, now)
		sum := sha256.Sum256([]byte(text))
		digest, state = hex.EncodeToString(sum[:]), "APPROVED"
		if c.JoiningName == "" {
			state, agreed = "AGREED", &now
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.occupancy_changes SET state=$2,conditions=$3,releases_leaving=$4,answered_by=$5,answered_at=$6,addendum=$7,addendum_digest=$8,agreed_at=$9,version=version+1,updated_at=$6 WHERE id=$1`,
		id, state, in.Conditions, in.Releases, by, now, text, digest, agreed); err != nil {
		return Occupancy{}, err
	}
	return occupancy(ctx, tx, id)
}

func tenancyLives(ctx context.Context, tx pgx.Tx, customer, tenancy ids.ID) error {
	var lives bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1`+liveTenancy+`)`, customer, tenancy).Scan(&lives)
	if err == nil && !lives {
		err = apperrors.Conflict("TENANCY_ENDED", "The tenancy is over; nobody can move in on it.")
	}
	return err
}

// addendum says in words what was approved. Who joins agrees to exactly them.
func addendum(c Occupancy, now time.Time) string {
	lines := []string{
		fmt.Sprintf("Addendum to the tenancy %s of %s.", c.Tenancy, c.Title),
		fmt.Sprintf("Approved by the holder of the place on %s. Effective from %s.", now.UTC().Format(time.DateOnly), c.EffectiveOn),
	}
	if c.Leaving != "" {
		lines = append(lines, c.Leaving+" stops living there on that day.")
		if c.Releases {
			lines = append(lines, c.Leaving+" owes the holder nothing that arises after that day.")
		} else {
			lines = append(lines, c.Leaving+" is not released from what was agreed before.")
		}
	}
	if c.JoiningName != "" {
		lines = append(lines, fmt.Sprintf("%s lives there from that day as %s and takes over: %s", c.JoiningName, strings.ToLower(strings.ReplaceAll(c.JoiningRole, "_", "-")), c.TakesOver))
	}
	if c.Conditions != "" {
		lines = append(lines, "Conditions: "+c.Conditions)
	}
	return strings.Join(append(lines, "The tenancy, its rent and its deposit stay with whoever signed it. Nothing else changes."), "\n")
}

// OccupancyAgreement is the answer of the person who joins.
type OccupancyAgreement struct {
	Version  int64  `json:"version"`
	Decision string `json:"decision"`
	Digest   string `json:"addendum_digest"`
}

// AgreeOccupancy binds who joins to the addendum they read, or ends the change.
func AgreeOccupancy(ctx context.Context, tx pgx.Tx, id, who ids.ID, in OccupancyAgreement, now time.Time) (Occupancy, error) {
	state := map[string]string{"AGREE": "AGREED", "DECLINE": "DECLINED"}[in.Decision]
	if state == "" {
		return Occupancy{}, apperrors.InvalidRequest("Decide AGREE or DECLINE.")
	}
	var customer, tenancy ids.ID
	var digest string
	err := tx.QueryRow(ctx, `SELECT customer_id,tenancy_id,addendum_digest FROM property_operations.occupancy_changes WHERE id=$1 AND joining_id=$2 AND version=$3 AND state='APPROVED' FOR UPDATE`, id, who, in.Version).Scan(&customer, &tenancy, &digest)
	if errors.Is(err, pgx.ErrNoRows) {
		return Occupancy{}, errNoOccupancy
	}
	var agreed *time.Time
	if err == nil && state == "AGREED" {
		if in.Digest != digest {
			return Occupancy{}, apperrors.Conflict("ADDENDUM_CHANGED", "Read the addendum again and agree to that text.")
		}
		agreed, err = &now, tenancyLives(ctx, tx, customer, tenancy)
	}
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE property_operations.occupancy_changes SET state=$2,agreed_at=$3,version=version+1,updated_at=$4 WHERE id=$1`, id, state, agreed, now)
	}
	if err != nil {
		return Occupancy{}, err
	}
	return occupancy(ctx, tx, id)
}
