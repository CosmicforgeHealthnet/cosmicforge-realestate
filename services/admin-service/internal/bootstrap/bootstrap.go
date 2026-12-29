// Package bootstrap appoints the first administrator. Everybody after that is
// appointed by a person through the Admin API.
package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// roles manage staff and hold every permission: nobody can hand out a
// permission that they do not have.
var roles = []string{"PLATFORM_ADMIN", "SUPERVISOR"}

// FirstSupervisor gives them to an account that registered through the Admin
// API and confirmed its email address. It refuses as soon as somebody active
// manages staff.
func FirstSupervisor(ctx context.Context, databaseURL, email string) (ids.ID, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return ids.Nil, errors.New("cannot connect to admin_db")
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		return ids.Nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no effect after commit
	// The lock that every change of staff takes.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('admin-staff'))`); err != nil {
		return ids.Nil, err
	}
	var taken bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM domain_accounts WHERE status='ACTIVE' AND roles && $1)`, roles).Scan(&taken); err != nil {
		return ids.Nil, err
	}
	if taken {
		return ids.Nil, errors.New("somebody already manages staff; they appoint others through the Admin API")
	}
	var id ids.ID
	var status string
	var verified bool
	err = tx.QueryRow(ctx, `SELECT id,status,email_verified_at IS NOT NULL FROM domain_accounts WHERE email=$1 FOR UPDATE`, email).Scan(&id, &status, &verified)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !verified {
		return ids.Nil, errors.New("no account with this confirmed email address; register and sign in at /api/v1/admin/auth first")
	}
	if err != nil {
		return ids.Nil, err
	}
	if status != "ACTIVE" {
		return ids.Nil, fmt.Errorf("the account is %s", status)
	}
	if _, err = tx.Exec(ctx, `UPDATE domain_accounts SET roles=$2,version=version+1,updated_at=now() WHERE id=$1`, id, roles); err != nil {
		return ids.Nil, err
	}
	if _, err = audit.NewRecorder(string(platform.AdminService)).Record(ctx, tx, audit.Event{
		Action: "account.first_supervisor", ActorType: audit.ActorSystem, TargetType: "account", TargetID: id,
		Result: audit.ResultSuccess, Changes: map[string]any{"roles": roles},
	}); err != nil {
		return ids.Nil, err
	}
	return id, tx.Commit(ctx)
}
