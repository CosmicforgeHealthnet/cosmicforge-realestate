package projects

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// PermissionInput asks the holder to allow works in a rented place.
type PermissionInput struct {
	Tenancy  ids.ID   `json:"tenancy_id"`
	Works    string   `json:"works"`
	Evidence []ids.ID `json:"evidence"`
}

// Permission is the holder's answer. It ends with the tenancy.
type Permission struct {
	ID         ids.ID     `json:"id"`
	Source     string     `json:"source_domain"`
	Tenancy    ids.ID     `json:"tenancy_id"`
	Property   ids.ID     `json:"property_id"`
	Unit       *ids.ID    `json:"unit_id"`
	Title      string     `json:"title"`
	Works      string     `json:"works"`
	State      string     `json:"state"`
	Conditions string     `json:"conditions"`
	Until      *time.Time `json:"until"`
	AnsweredAt *time.Time `json:"answered_at"`
	Files      int        `json:"files"`
	Version    int64      `json:"version"`
	CreatedAt  time.Time  `json:"created_at"`
}

const permissionFields = `id,source_domain,tenancy_id,property_id,unit_id,title,works,state,conditions,until,answered_at,cardinality(evidence),version,created_at`

func permission(ctx context.Context, q database.Querier, id ids.ID) (Permission, error) {
	list, err := all[Permission](ctx, q, `SELECT `+permissionFields+` FROM property_operations.works_permissions WHERE id=$1`, id)
	if err != nil {
		return Permission{}, err
	}
	if len(list) == 0 {
		return Permission{}, errNoPermission
	}
	return list[0], nil
}

var errNoPermission = apperrors.NotFound("WORKS_PERMISSION_NOT_FOUND", "There is no such request for works.")

// AskPermission is the tenant's question.
func AskPermission(ctx context.Context, tx pgx.Tx, who ids.ID, in PermissionInput, now time.Time) (Permission, error) {
	in.Works = strings.TrimSpace(in.Works)
	if len(in.Works) < 10 || len(in.Works) > 2000 || len(in.Evidence) > 20 {
		return Permission{}, apperrors.InvalidRequest("Describe the works in 10 to 2000 characters and add up to 20 files.")
	}
	var source, title string
	var property ids.ID
	var unit *ids.ID
	err := tx.QueryRow(ctx, `SELECT source_domain,property_id,unit_id,coalesce(nullif(title,''),'Rented place') FROM property_operations.origin_customer_records($1) WHERE kind='tenancy' AND id=$2 AND property_id IS NOT NULL AND state NOT IN ('DRAFT','PENDING_SIGNATURE','ENDED','TERMINATED','CANCELLED','EXPIRED','CLOSED')`, who, in.Tenancy).Scan(&source, &property, &unit, &title)
	if errors.Is(err, pgx.ErrNoRows) {
		return Permission{}, apperrors.NotFound("TENANCY_NOT_FOUND", "There is no current tenancy of yours with this number.")
	}
	if err != nil {
		return Permission{}, err
	}
	id := ids.New()
	_, err = tx.Exec(ctx, `INSERT INTO property_operations.works_permissions(id,customer_id,source_domain,tenancy_id,property_id,unit_id,title,works,evidence,state,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'REQUESTED',$10,$10)`,
		id, who, source, in.Tenancy, property, unit, title, in.Works, append([]ids.ID{}, in.Evidence...), now)
	if unique(err) {
		return Permission{}, apperrors.Conflict("WORKS_ALREADY_ASKED", "Your holder has not answered your last request yet.")
	}
	if err != nil {
		return Permission{}, err
	}
	return permission(ctx, tx, id)
}

// Permissions are the requests of one tenant.
func Permissions(ctx context.Context, q database.Querier, who ids.ID) ([]Permission, error) {
	return all[Permission](ctx, q, `SELECT `+permissionFields+` FROM property_operations.works_permissions WHERE customer_id=$1 ORDER BY id DESC LIMIT 200`, who)
}

// WithdrawPermission ends the tenant's own request or permission.
func WithdrawPermission(ctx context.Context, tx pgx.Tx, id, who ids.ID, in VersionInput, now time.Time) (Permission, error) {
	tag, err := tx.Exec(ctx, `UPDATE property_operations.works_permissions SET state='WITHDRAWN',version=version+1,updated_at=$4 WHERE id=$1 AND customer_id=$2 AND version=$3 AND state IN ('REQUESTED','GRANTED')`, id, who, in.Version, now)
	if err == nil && tag.RowsAffected() == 0 {
		err = errNoPermission
	}
	if err != nil {
		return Permission{}, err
	}
	return permission(ctx, tx, id)
}

// Holder is the owner or the company whose place it is.
type Holder struct{ Account, Org ids.ID }

const held = `EXISTS (SELECT FROM property_operations.place_holder(w.source_domain,w.property_id) h WHERE h.account_id=$1 OR h.organisation_id=$2)`

// HolderPermissions are the requests about places the caller holds now. The
// tenant's account is not shown; the tenancy names them there.
func HolderPermissions(ctx context.Context, q database.Querier, h Holder) ([]Permission, error) {
	return all[Permission](ctx, q, `SELECT `+permissionFields+` FROM property_operations.works_permissions w WHERE `+held+` ORDER BY state='REQUESTED' DESC,id DESC LIMIT 200`, h.Account, h.Org)
}

// PermissionAnswer grants, refuses or takes back.
type PermissionAnswer struct {
	Version    int64  `json:"version"`
	Decision   string `json:"decision"`
	Conditions string `json:"conditions"`
	Until      string `json:"until"`
}

// AnswerPermission is the holder's decision. Taking it back stops contracts
// and payments that rely on it at once.
func AnswerPermission(ctx context.Context, tx pgx.Tx, id, by ids.ID, h Holder, in PermissionAnswer, now time.Time) (Permission, error) {
	move := map[string][2]string{"GRANT": {"REQUESTED", "GRANTED"}, "REFUSE": {"REQUESTED", "REFUSED"}, "REVOKE": {"GRANTED", "REVOKED"}}[in.Decision]
	if move[0] == "" || len(in.Conditions) > 2000 || in.Decision != "GRANT" && len(strings.TrimSpace(in.Conditions)) < 3 {
		return Permission{}, apperrors.InvalidRequest("Decide GRANT, REFUSE or REVOKE, and give the reason in conditions unless you grant.")
	}
	var until *time.Time
	if in.Decision == "GRANT" {
		t, err := day(in.Until)
		if err != nil {
			return Permission{}, err
		}
		if !t.After(now) || t.After(now.AddDate(5, 0, 0)) {
			return Permission{}, apperrors.InvalidRequest("Allow the works until a day within the next five years.")
		}
		until = &t
	}
	tag, err := tx.Exec(ctx, `UPDATE property_operations.works_permissions w SET state=$3,conditions=$4,until=coalesce($5,until),answered_by=$6,answered_at=$7,version=version+1,updated_at=$7 WHERE w.id=$8 AND w.version=$9 AND w.state=$10 AND `+held, h.Account, h.Org, move[1], in.Conditions, until, by, now, id, in.Version, move[0])
	if err == nil && tag.RowsAffected() == 0 {
		err = errNoPermission
	}
	if err != nil {
		return Permission{}, err
	}
	return permission(ctx, tx, id)
}

// PermissionFiles are what the tenant showed the holder.
func PermissionFiles(ctx context.Context, q database.Querier, id ids.ID, h Holder, n int) (ids.ID, error) {
	var files []ids.ID
	err := q.QueryRow(ctx, `SELECT evidence FROM property_operations.works_permissions w WHERE w.id=$3 AND `+held, h.Account, h.Org, id).Scan(&files)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (n < 0 || n >= len(files)) {
		return ids.Nil, errNoPermission
	}
	if err != nil {
		return ids.Nil, err
	}
	return slices.Clone(files)[n], nil
}
