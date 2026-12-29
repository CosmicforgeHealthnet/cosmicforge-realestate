package integration

import (
	"io/fs"
	"testing"
	"testing/fstest"

	businessauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
)

// Companies, memberships, sessions and history outlive the company passwords,
// and an earlier account is never handed to somebody who only knows its address.
func TestBusinessPasswordlessMigrationKeepsEveryCompany(t *testing.T) {
	previous := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() >= "00059" {
			continue
		}
		raw, err := fs.ReadFile(migrations.FS, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		if entry.Name()[:5] == "00058" {
			raw = lendPerson(raw)
		}
		previous[entry.Name()] = &fstest.MapFile{Data: raw}
	}
	h := newBusinessHTTP(t, nil, previous)
	owner, colleague := h.user(), h.user()
	h.returnPerson()
	kept := func() (out string) {
		t.Helper()
		if err := h.db.Pool.QueryRow(t.Context(), `SELECT jsonb_build_object(
			'accounts',(SELECT jsonb_agg(jsonb_build_object('id',id,'email',email,'status',status) ORDER BY id) FROM business_accounts),
			'companies',(SELECT jsonb_agg(jsonb_build_object('id',id,'by',representative_account_id,'name',name) ORDER BY id) FROM organisations),
			'members',(SELECT jsonb_agg(to_jsonb(m) ORDER BY id) FROM staff_memberships m),
			'sessions',(SELECT jsonb_agg(jsonb_build_object('id',id,'account',account_id,'revoked',revoked_at) ORDER BY id) FROM business_sessions),
			'audit',(SELECT jsonb_agg(to_jsonb(a) ORDER BY id) FROM audit_events a))::text`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := kept()
	migrator, err := migrate.Open(h.db.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer migrator.Close()
	if err := migrate.Up(t.Context(), migrator, migrations.FS); err != nil {
		t.Fatal(err)
	}
	if after := kept(); after != before {
		t.Fatalf("the change altered company records\nbefore %s\nafter  %s", before, after)
	}
	var passwords bool
	if err := h.db.Pool.QueryRow(t.Context(), `SELECT to_regclass('business_credentials') IS NOT NULL OR EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema='po_business' AND column_name LIKE 'password%')`).Scan(&passwords); err != nil || passwords {
		t.Fatalf("password material remains: %v", err)
	}
	if status, raw := h.call(owner, "GET", "/branches", nil, nil); status != 200 {
		t.Fatalf("the company's own session ended: %d %s", status, raw)
	}
	stranger := businessauth.Person{ID: ids.New(), Email: colleague.email, DisplayName: "Somebody else"}
	if _, err := h.service.CreateCompany(t.Context(), stranger, "Taken over", "take-over-key"); err == nil {
		t.Fatal("an earlier account was handed over by its address")
	}
	if err := migrate.DownTo(t.Context(), migrator, migrations.FS, 58); err == nil {
		t.Fatal("companies were returned to a schema that needs passwords")
	}
}
