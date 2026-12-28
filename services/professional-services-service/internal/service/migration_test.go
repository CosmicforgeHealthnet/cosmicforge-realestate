package service

import (
	"database/sql"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// before is the set of migrations that production already applied.
func before(t *testing.T) fs.FS {
	t.Helper()
	out := fstest.MapFS{}
	names, err := fs.Glob(migrations.FS, "0000*.sql")
	if err != nil || len(names) != 9 {
		t.Fatalf("applied migrations: %v %v", names, err)
	}
	for _, n := range names {
		b, err := fs.ReadFile(migrations.FS, n)
		if err != nil {
			t.Fatal(err)
		}
		out[n] = &fstest.MapFile{Data: b}
	}
	return out
}

// PS-MIG: a populated version 9 database upgrades with every account able to
// sign in, every profile mirrored once, duplicates quarantined rather than
// merged, and no company verified by assumption.
func TestPSMigrationPopulatedUpgrade(t *testing.T) {
	d := testkit.NewDatabase(t, before(t))
	db, err := migrate.Open(d.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	is := func(want int, q string, args ...any) {
		t.Helper()
		var n int
		if err := db.QueryRowContext(t.Context(), q, args...).Scan(&n); err != nil || n != want {
			t.Errorf("%s: %d %v, want %d", q, n, err, want)
		}
	}
	states := []string{"UNVERIFIED", "PENDING", "VERIFIED", "REJECTED", "EXPIRED", "VERIFIED"}
	accounts := make([]ids.ID, len(states))
	for i, state := range states {
		accounts[i] = ids.New()
		exec(`INSERT INTO domain_accounts(id,email,password_hash,display_name) VALUES($1,$2,'hash','Legacy person')`, accounts[i], accounts[i].String()+"@old.test")
		licence := "LIC-" + state
		if state == "UNVERIFIED" {
			exec(`INSERT INTO professional_profiles(account_id,id,profession,license_number,state) VALUES($1,$2,'LAWYER',$3,$4)`, accounts[i], ids.New(), licence, state)
			continue
		}
		exec(`INSERT INTO professional_profiles(account_id,id,profession,license_number,state,verification_id,verified_at,expires_at,created_at) VALUES($1,$2,'LAWYER',$3,$4,$5,now(),now()+interval '90 days',now()+$6*interval '1 second')`, accounts[i], ids.New(), licence, state, ids.New(), i)
	}
	exec(`INSERT INTO auth_sessions(id,account_id,created_at,expires_at,last_refreshed_at) VALUES($1,$2,now(),now()+interval '1 day',now())`, ids.New(), accounts[2])
	exec(`INSERT INTO professional_contractor_companies(id,principal,registered_name,dossier_digest) VALUES($1,$2,'Draft Builders',$3)`, ids.New(), accounts[2], digest("a"))
	exec(`INSERT INTO professional_contractor_companies(id,principal,registered_name,dossier_digest,verification_id,submitted_at) VALUES($1,$2,'Submitted Builders',$3,$4,now())`, ids.New(), accounts[2], digest("b"), ids.New())

	checkUpgrade := func(db *sql.DB) {
		t.Helper()
		if err := migrate.Up(t.Context(), db, migrations.FS); err != nil {
			t.Fatal(err)
		}
		is(len(states), `SELECT count(*) FROM domain_accounts WHERE status='ACTIVE' AND password_hash='hash'`)
		is(len(states), `SELECT count(*) FROM workspaces WHERE kind='PERSONAL'`)
		is(len(states), `SELECT count(*) FROM credentials c JOIN professional_profiles p ON p.id=c.id AND p.account_id=c.account_id AND p.license_number=c.licence_number AND p.verification_id IS NOT DISTINCT FROM c.verification_id AND p.expires_at IS NOT DISTINCT FROM c.expires_at WHERE c.legacy`)
		is(1, `SELECT count(*) FROM credentials WHERE quarantined`)
		is(1, `SELECT count(*) FROM credential_conflicts x JOIN credentials n ON n.id=x.credential_id JOIN credentials o ON o.id=x.other_credential_id WHERE n.account_id=$1 AND o.account_id=$2 AND x.state='OPEN'`, accounts[5], accounts[2])
		is(1, `SELECT count(*) FROM firms WHERE state='UNVERIFIED'`)
		is(1, `SELECT count(*) FROM firms WHERE state='UNDER_REVIEW' AND verification_reference LIKE 'principal-company:%'`)
		is(0, `SELECT count(*) FROM firms WHERE state='VERIFIED'`)
		is(2, `SELECT count(*) FROM workspace_memberships m JOIN workspaces w ON w.id=m.workspace_id WHERE w.kind='FIRM' AND m.account_id=$1 AND m.roles='{PROPRIETOR}'`, accounts[2])
		is(1, `SELECT count(*) FROM auth_sessions WHERE revoked_at IS NULL`)
	}
	checkUpgrade(db)
	// Nothing new was recorded, so the upgrade can still be undone and redone.
	if err := migrate.DownTo(t.Context(), db, migrations.FS, 9); err != nil {
		t.Fatal(err)
	}
	is(len(states), `SELECT count(*) FROM professional_profiles`)
	is(2, `SELECT count(*) FROM professional_contractor_companies`)
	checkUpgrade(db)
	// Once the new model holds facts of its own, going back would lose them.
	exec(`INSERT INTO credentials(id,account_id,profession,licence_number,state) VALUES($1,$2,'VALUER','NEW-1','DRAFT')`, ids.New(), accounts[0])
	if err := migrate.DownTo(t.Context(), db, migrations.FS, 9); err == nil {
		t.Fatal("rollback discarded a credential")
	}
	is(1, `SELECT count(*) FROM credentials WHERE licence_number='NEW-1'`)
}

func digest(c string) string {
	out := ""
	for len(out) < 64 {
		out += c
	}
	return out
}
