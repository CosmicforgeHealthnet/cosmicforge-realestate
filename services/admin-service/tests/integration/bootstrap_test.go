package integration

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/bootstrap"
)

func TestFirstSupervisorIsAppointedOnce(t *testing.T) {
	o := newOffice(t)
	url := o.RT.Pool.Config().ConnString()
	first, second := o.person("first@admin.test"), o.person("second@admin.test")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := o.RT.Pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	refused := func(email string) {
		t.Helper()
		if _, err := bootstrap.FirstSupervisor(t.Context(), url, email); err == nil {
			t.Fatal(email + " was appointed")
		}
	}
	refused("nobody@admin.test")
	exec(`UPDATE domain_accounts SET email_verified_at=NULL WHERE id=$1`, first)
	refused("first@admin.test")
	exec(`UPDATE domain_accounts SET email_verified_at=now(),status='SUSPENDED' WHERE id=$1`, first)
	refused("first@admin.test")
	exec(`UPDATE domain_accounts SET status='ACTIVE' WHERE id=$1`, first)
	o.do(first, "GET", "/staff", nil, 403)
	if id, err := bootstrap.FirstSupervisor(t.Context(), url, " First@Admin.test "); err != nil || id != first {
		t.Fatal(id, err)
	}
	refused("first@admin.test")
	refused("second@admin.test")
	// The first person can now appoint the others, for any work.
	o.do(first, "POST", "/accounts/"+second.String()+"/roles", map[string]any{"roles": []string{"SUPPORT", "FINANCE_POLICY_APPROVER"}, "reason": "Joined the support team"}, 200)
	o.do(second, "GET", "/staff", nil, 403)
	var n int
	if err := o.RT.Pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_events WHERE action='account.first_supervisor' AND target_id=$1`, first).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}
