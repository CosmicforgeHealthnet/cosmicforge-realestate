package domaintest

import (
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// PlatformSuspension proves that administration can suspend an account of the
// service, that nobody else can end that, and that everything is recorded.
// register makes an active account and me opens its own view.
func (k *Kit) PlatformSuspension(register func(email string) ids.ID, me func(account ids.ID) Response) {
	k.T.Helper()
	id, other := register("held@accounts.test"), register("other@accounts.test")
	admin := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	decide := func(caller platform.Service, d serviceauth.Delegation, account ids.ID, decision, reference string, status int) Response {
		k.T.Helper()
		r := k.ServiceAs(caller, d, "POST", "/account-administration/"+account.String()+"/decisions", ids.New().String(), map[string]any{"decision": decision, "reason": "Reported for fraud", "reference": reference})
		if r.Status != status {
			k.T.Fatalf("%s by %s: %d, want %d: %s", decision, caller, r.Status, status, r.Raw)
		}
		return r
	}
	standing := func(want string, held bool) {
		k.T.Helper()
		var status string
		var hold bool
		if err := k.RT.Pool.QueryRow(k.T.Context(), "SELECT status,held_status IS NOT NULL FROM domain_accounts WHERE id=$1", id).Scan(&status, &hold); err != nil || status != want || hold != held {
			k.T.Fatalf("account is %s (held %t), want %s (%t): %v", status, hold, want, held, err)
		}
	}
	sees := func(status int) {
		k.T.Helper()
		if r := me(id); r.Status != status {
			k.T.Fatalf("own view: %d, want %d: %s", r.Status, status, r.Raw)
		}
	}
	sees(200)
	decide(platform.AdminService, serviceauth.Delegation{}, id, "SUSPEND", "case-1", 403)
	decide(platform.AdminService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}, id, "SUSPEND", "case-1", 403)
	decide(platform.BusinessOperationsService, admin, id, "SUSPEND", "case-1", 403)
	decide(platform.AdminService, admin, id, "CLOSE", "case-1", 400)
	decide(platform.AdminService, admin, id, "REINSTATE", "case-1", 409)
	decide(platform.AdminService, admin, ids.New(), "SUSPEND", "case-1", 404)
	standing("ACTIVE", false)

	if _, err := k.RT.Pool.Exec(k.T.Context(), "INSERT INTO auth_sessions(id,account_id,created_at,expires_at,last_refreshed_at,user_agent) VALUES($1,$2,now(),now()+interval '1 day',now(),'test')", ids.New(), id); err != nil {
		k.T.Fatal(err)
	}
	decide(platform.AdminService, admin, id, "SUSPEND", "case-1", 200)
	standing("SUSPENDED", true)
	if r := me(id); r.Status < 400 {
		k.T.Fatalf("a suspended account still works: %s", r.Raw)
	}
	var open int
	if err := k.RT.Pool.QueryRow(k.T.Context(), "SELECT count(*) FROM auth_sessions WHERE account_id=$1 AND revoked_at IS NULL", id).Scan(&open); err != nil || open != 0 {
		k.T.Fatal("sessions of a suspended account stay open", open, err)
	}
	decide(platform.AdminService, admin, id, "SUSPEND", "case-1", 200) // the same decision again
	decide(platform.AdminService, admin, id, "REINSTATE", "case-1", 409)
	decide(platform.AdminService, admin, id, "SUSPEND", "case-2", 409)

	// Another authority lifting its own restriction does not end the hold.
	set := func(status string) {
		k.T.Helper()
		tx, err := k.RT.Pool.Begin(k.T.Context())
		if err != nil {
			k.T.Fatal(err)
		}
		if err = k.RT.Accounts.SetStatus(k.T.Context(), tx, id, status); err != nil {
			k.T.Fatal(err)
		}
		if err = tx.Commit(k.T.Context()); err != nil {
			k.T.Fatal(err)
		}
	}
	set("SUSPENDED")
	set("ACTIVE")
	standing("SUSPENDED", true)
	if _, err := k.RT.Pool.Exec(k.T.Context(), "UPDATE domain_accounts SET status='ACTIVE' WHERE id=$1", id); err == nil {
		k.T.Fatal("the database let a held account act")
	}
	if r := me(other); r.Status != 200 {
		k.T.Fatalf("another account was affected: %d %s", r.Status, r.Raw)
	}
	decide(platform.AdminService, admin, id, "REINSTATE", "case-3", 200)
	standing("ACTIVE", false)
	sees(200)
	// A restriction made during a hold remains after it.
	decide(platform.AdminService, admin, id, "SUSPEND", "case-4", 200)
	set("SUSPENDED")
	decide(platform.AdminService, admin, id, "REINSTATE", "case-5", 200)
	standing("SUSPENDED", false)

	if _, err := k.RT.Pool.Exec(k.T.Context(), "DELETE FROM account_platform_decisions"); err == nil || !strings.Contains(err.Error(), "append-only") {
		k.T.Fatal("the history of decisions can be erased", err)
	}
	var decisions, trail int
	if err := k.RT.Pool.QueryRow(k.T.Context(), "SELECT (SELECT count(*) FROM account_platform_decisions WHERE decided_by=$1),(SELECT count(*) FROM audit_events WHERE action='account.platform_decision' AND actor_id=$1)", admin.ActorID).Scan(&decisions, &trail); err != nil || decisions != 4 || trail < 4 {
		k.T.Fatal("decisions", decisions, "audited", trail, err)
	}
}
