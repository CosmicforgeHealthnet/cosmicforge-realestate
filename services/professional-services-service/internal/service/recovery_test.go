package service

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
)

// Somebody who lost the address and the second factor gets the account back
// after an identity check, with its records and without the lost factor.
func TestAccountRecoveryReplacesTheSecondFactor(t *testing.T) {
	w := newWorld(t)
	p := w.signUp("Remi")
	codes := p.enrol()
	pending := w.signIn(p).Data()
	if pending["mfa_required"] != true {
		t.Fatalf("no second factor: %v", pending)
	}
	domaintest.NewRecovery(w.Kit).Complete(p.email, "remi.new@pro.test")

	want(t, p.do("GET", "/auth/sessions", nil), 401, "")
	// Neither the unfinished sign-in nor the old codes finish anything.
	if r := w.public("POST", "/auth/mfa/verify", map[string]any{"mfa_token": pending["mfa_token"], "recovery_code": codes[0]}); r.Status < 400 {
		t.Fatalf("an earlier sign-in was finished: %d %s", r.Status, r.Raw)
	}
	q := &person{w: w, email: "remi.new@pro.test"}
	res := w.signIn(q)
	if res.Data()["mfa_required"] == true || res.Data()["account_id"] != p.id.String() {
		t.Fatalf("sign in after recovery: %s", res.Raw)
	}
	var kept, active int
	if err := w.RT.Pool.QueryRow(t.Context(), `SELECT count(*),count(*) FILTER (WHERE state<>'REMOVED') FROM auth_factors WHERE account_id=$1`, p.id).Scan(&kept, &active); err != nil || kept != 1 || active != 0 {
		t.Fatalf("%d factors, %d active, %v", kept, active, err)
	}
}
