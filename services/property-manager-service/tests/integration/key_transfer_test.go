package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestBusinessKeyTransferRequiresCurrentRecipientScope(t *testing.T) {
	k, fake := firmKit(t)
	admin, firm := activeFirm(t, k, fake, "custody@firm.test", "RC9091")
	k.stepUp(admin, "custody@firm.test")
	inv, token := invite(t, k, admin, firm, "inspector@firm.test", roleID(t, k, admin, firm, "FIELD_INSPECTOR"), "invite-custodian")
	inspector := k.accountAs("inspector@firm.test", identity.TypeStaff, map[string]any{"invitation_token": token})
	member := k.Actor(inspector, "POST", "/staff-invitations/"+inv+"/accept", "accept-custody", map[string]any{"token": token}).Data()["membership_id"].(string)
	// The original contact does not have continuing authority just because the
	// source still identifies them as the manager of the firm's appointment.
	seed := func(at time.Time) (ids.ID, ids.ID) {
		id, prop := ids.New(), ids.New()
		_, err := k.RT.Pool.Exec(t.Context(), `INSERT INTO mandates (id,business_assignment_id,organisation_id,property_id,manager_account_id,firm_id,kind,title,state,business_state,business_version,updated_at)
  VALUES ($1,$2,$3,$4,$5,$6,'PROPERTY_MANAGER','Firm mandate','ACTIVE','ACTIVE',1,$7)`, id, ids.New(), ids.New(), prop, inspector, firm, at)
		if err != nil {
			t.Fatal(err)
		}
		return id, prop
	}
	now := time.Now()
	id, _ := seed(now)
	stale, property := seed(now.Add(-48 * time.Hour))
	old := ids.New()
	if _, err := k.RT.Pool.Exec(t.Context(), `INSERT INTO key_references(id,mandate_source,mandate_id,property_id,kind,label,custodian_id,created_by) VALUES($1,'BUSINESS',$2,$3,'ACCESS_CARD','Lobby',$4,$4)`, old, stale, property, admin); err != nil {
		t.Fatal(err)
	}
	receipt := func(mid ids.ID) map[string]any {
		return map[string]any{"mandate_source": "BUSINESS", "mandate_id": mid, "kind": "ACCESS_CARD", "label": "Side door"}
	}
	if r := k.Actor(admin, "POST", "/keys", "stale-receipt", receipt(stale)); r.Status != 409 {
		t.Fatalf("stale receipt %d %s", r.Status, r.Raw)
	}
	transfer := map[string]any{"to_account_id": inspector, "version": 1}
	if r := k.Actor(admin, "POST", "/keys/"+old.String()+"/transfer", "stale-transfer", transfer); r.Status != 409 {
		t.Fatalf("stale transfer %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(admin, "POST", "/keys/"+old.String()+"/return", "safe-return", map[string]any{"version": 1}); r.Status != 200 {
		t.Fatalf("stale safe return %d %s", r.Status, r.Raw)
	}
	key := k.Actor(admin, "POST", "/keys", "card-receipt", receipt(id)).Data()["id"].(string)
	path := "/keys/" + key + "/transfer"
	if r := k.Actor(admin, "POST", path, "no-grant", transfer); r.Status != 422 {
		t.Fatalf("unassigned contact %d %s", r.Status, r.Raw)
	}
	grant := k.Actor(admin, "POST", "/firms/"+firm+"/scope-grants", "card-access", map[string]any{"membership_id": member, "mandate_source": "BUSINESS", "mandate_id": id, "capabilities": []string{"inspection.perform"}})
	if r := grant; r.Status != 201 {
		t.Fatalf("grant %d %s", r.Status, r.Raw)
	}
	transfer["note"] = "Gate code is 1234"
	if r := k.Actor(admin, "POST", path, "secret-note", transfer); r.Status != 400 {
		t.Fatalf("custody note %d", r.Status)
	}
	transfer["note"] = "At reception"
	for range 2 {
		if r := k.Actor(admin, "POST", path, "confirmed-transfer", transfer); r.Status != 200 || r.Data()["custodian_id"] != inspector.String() {
			t.Fatalf("transfer %d %s", r.Status, r.Raw)
		}
	}
	if n := k.scalar(`SELECT count(*) FROM key_custody_events WHERE key_id=$1 AND kind='TRANSFERRED'`, key); n != int64(1) {
		t.Fatalf("expected one transfer, got %v", n)
	}
	if r := k.Actor(inspector, "POST", "/keys/"+key+"/return", "returned-card", map[string]any{"version": 2}); r.Status != 200 || r.Data()["state"] != "RETURNED" {
		t.Fatalf("return %d %s", r.Status, r.Raw)
	}
	history := func() []any { return k.Actor(inspector, "GET", "/keys", "", nil).Items() }
	if rows := history(); len(rows) != 1 || rows[0].(map[string]any)["id"] != key || rows[0].(map[string]any)["state"] != "RETURNED" {
		t.Fatalf("missing personal return receipt: %v", rows)
	}
	if r := k.Actor(admin, "POST", "/scope-grants/"+grant.Data()["id"].(string)+"/revoke", "card-revoke", nil); r.Status != 200 {
		t.Fatalf("revoke %d", r.Status)
	}
	if len(history()) != 0 {
		t.Fatal("key history retained after scope loss")
	}
}
