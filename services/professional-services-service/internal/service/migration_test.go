package service

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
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

// PS-J02: a populated version 9 database upgrades with every account able to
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
		is(len(states), `SELECT count(*) FROM domain_accounts WHERE status='ACTIVE'`)
		is(0, `SELECT count(*) FROM information_schema.columns WHERE table_name='domain_accounts' AND column_name='password_hash'`)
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

// fingerprint digests every row of every table, as far as the given columns.
func fingerprint(t *testing.T, db *sql.DB, columns map[string]string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for table, list := range columns {
		var n int
		var sum string
		if err := db.QueryRowContext(t.Context(), `SELECT count(*),md5(coalesce(string_agg(x,'' ORDER BY x),'')) FROM (SELECT md5(ROW(`+list+`)::text) x FROM "`+table+`") y`).Scan(&n, &sum); err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		out[table] = fmt.Sprintf("%d rows %s", n, sum)
	}
	return out
}

func columnsOf(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT c.table_name,string_agg(quote_ident(c.column_name),',' ORDER BY c.column_name) FROM information_schema.columns c JOIN information_schema.tables b USING(table_schema,table_name) WHERE c.table_schema='public' AND b.table_type='BASE TABLE' AND c.table_name<>'goose_db_version' GROUP BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var table, list string
		if err = rows.Scan(&table, &list); err != nil {
			t.Fatal(err)
		}
		out[table] = list
	}
	if err = rows.Err(); err != nil || len(out) == 0 {
		t.Fatalf("columns: %v", err)
	}
	return out
}

func sameRows(t *testing.T, when string, before, after map[string]string) {
	t.Helper()
	for table, want := range before {
		if after[table] != want {
			t.Errorf("%s changed %s: %s, was %s", when, table, after[table], want)
		}
	}
}

// PS-J57: the upgrade of a database full of old work is interrupted, resumed,
// backed up and restored. Every old row, digest and pending event survives,
// and nobody becomes verified on the way.
func TestPSMigrationInterruptionAndRestore(t *testing.T) {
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
	var people [3]ids.ID
	for i, state := range []string{"VERIFIED", "VERIFIED", "UNVERIFIED"} {
		people[i] = ids.New()
		exec(`INSERT INTO domain_accounts(id,email,password_hash,display_name) VALUES($1,$2,'hash','Legacy person')`, people[i], people[i].String()+"@old.test")
		var verification any
		if state == "VERIFIED" {
			verification = ids.New()
		}
		exec(`INSERT INTO professional_profiles(account_id,id,profession,license_number,state,verification_id,verified_at) VALUES($1,$2,$3,$4,$5,$6,CASE WHEN $5='VERIFIED' THEN now() END)`, people[i], ids.New(), []string{"PRINCIPAL_CONTRACTOR", "INSPECTOR", "VALUER"}[i], "LIC-"+people[i].String(), state, verification)
	}
	suspended := ids.New()
	exec(`INSERT INTO domain_accounts(id,email,password_hash,display_name,status) VALUES($1,$2,'hash','Suspended person','SUSPENDED')`, suspended, suspended.String()+"@old.test")
	appointment, engagement, contract := ids.New(), ids.New(), ids.New()
	exec(`INSERT INTO appointments(id,business_appointment_id,organisation_id,property_id,professional_account_id,kind,title,state,business_state) VALUES($1,$2,$3,$4,$5,'INSPECTION','Old inspection','IN_PROGRESS','ACCEPTED')`, appointment, ids.New(), ids.New(), ids.New(), people[1])
	exec(`INSERT INTO findings(id,appointment_id,business_finding_id,kind,title,evidence_refs,created_by) VALUES($1,$2,$3,'DEFECT','Old finding',$4::uuid[],$5)`, ids.New(), appointment, ids.New(), "{"+ids.New().String()+"}", people[1])
	exec(`INSERT INTO owner_engagements(id,owner_appointment_id,professional_account_id,professional_ref,property_id,purpose,status,owner_version) VALUES($1,$2,$3,$4,$5,'Old engagement','APPOINTED',4)`, engagement, ids.New(), people[1], ids.New(), ids.New())
	exec(`INSERT INTO owner_engagement_updates(id,engagement_id,update_type,body,created_by) VALUES($1,$2,'QUOTE','{"amount_minor":5000}',$3)`, ids.New(), engagement, people[1])
	exec(`INSERT INTO professional_supply_contracts(id,source_domain,grant_id,project_id,property_id,contractor,inspector,grant_terms,grant_digest,expires_at,state,boq_version) VALUES($1,'individual-owner',$2,$3,$4,$5,$6,'{"ceiling_minor":900}',$7,now()+interval '90 days','APPROVED',1)`, contract, ids.New(), ids.New(), ids.New(), people[0], people[1], digest("c"))
	exec(`INSERT INTO professional_supply_boq(contract_id,revision,schedule,digest) VALUES($1,1,'{"lines":[]}',$2)`, contract, digest("d"))
	for _, published := range []string{"NULL", "now()"} {
		exec(`INSERT INTO outbox_events(event_id,event_type,producer,aggregate_type,aggregate_id,subject,payload,occurred_at,published_at) VALUES($1,'professional.project_progress.changed.v1','professional-services-service','project_progress',$2,'realestate.professional.project_progress.changed.v1','{}',now(),`+published+`)`, ids.New(), contract)
	}
	columns := columnsOf(t, db)
	// Password hashes are the one thing the upgrade removes on purpose.
	kept := strings.Replace(columns["domain_accounts"], "password_hash,", "", 1)
	if kept == columns["domain_accounts"] {
		t.Fatal("the old schema had no password hashes")
	}
	columns["domain_accounts"] = kept
	was := fingerprint(t, db, columns)

	// The deployment dies inside a migration, after some of its statements.
	broken := fstest.MapFS{}
	names, _ := fs.Glob(migrations.FS, "*.sql")
	for _, n := range names {
		b, err := fs.ReadFile(migrations.FS, n)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(n, "00014") {
			b = []byte(strings.Replace(string(b), "-- +goose Down", "SELECT 1/0;\n-- +goose Down", 1))
		}
		broken[n] = &fstest.MapFile{Data: b}
	}
	if err = migrate.Up(t.Context(), db, broken); err == nil {
		t.Fatal("the interruption did not happen")
	}
	if v, err := migrate.Version(t.Context(), db, migrations.FS); err != nil || v != 13 {
		t.Fatalf("version %d %v after the interruption", v, err)
	}
	sameRows(t, "the interrupted upgrade", was, fingerprint(t, db, columns))
	for range 2 { // the second run finds nothing to do
		if err = migrate.Up(t.Context(), db, migrations.FS); err != nil {
			t.Fatal(err)
		}
	}
	sameRows(t, "the upgrade", was, fingerprint(t, db, columns))
	var elevated, pending int
	if err = db.QueryRowContext(t.Context(), `SELECT (SELECT count(*) FROM credentials c JOIN professional_profiles p ON p.id=c.id WHERE c.state='VERIFIED' AND p.state<>'VERIFIED')+(SELECT count(*) FROM firms WHERE state='VERIFIED'),(SELECT count(*) FROM outbox_events WHERE published_at IS NULL AND dead_at IS NULL)`).Scan(&elevated, &pending); err != nil || elevated != 0 || pending != 1 {
		t.Fatalf("%d elevated, %d pending, %v", elevated, pending, err)
	}

	// A process of the version before still writes its own way for a while:
	// the new model follows, and trusts it no further than it did before.
	late := ids.New()
	exec(`INSERT INTO domain_accounts(id,email,display_name) VALUES($1,$2,'Late person')`, late, late.String()+"@old.test")
	exec(`INSERT INTO professional_profiles(account_id,id,profession,license_number,state) VALUES($1,$2,'LAWYER','LIC-LATE','UNVERIFIED')`, late, ids.New())
	exec(`UPDATE professional_profiles SET state='PENDING',verification_id=$2,version=version+1 WHERE account_id=$1`, late, ids.New())
	var mirrored string
	if err = db.QueryRowContext(t.Context(), `SELECT c.state||' '||(SELECT count(*) FROM workspaces w WHERE w.account_id=c.account_id AND w.kind='PERSONAL')||' '||(SELECT status FROM domain_accounts WHERE id=$2) FROM credentials c WHERE c.account_id=$1`, late, suspended).Scan(&mirrored); err != nil || mirrored != "UNDER_REVIEW 1 SUSPENDED" {
		t.Fatalf("a write of the version before became %q %v", mirrored, err)
	}

	// The backup holds all of it, and the restored copy needs no migration.
	target := testkit.NewDatabase(t, nil)
	archive, err := os.Create(filepath.Join(t.TempDir(), "professional.dump"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	run := func(dsn, tool string, args ...string) {
		t.Helper()
		u, err := url.Parse(dsn)
		if err != nil || !strings.HasPrefix(u.Path, "/cf_test_") {
			t.Fatal("a rehearsal uses disposable databases only")
		}
		pass, _ := u.User.Password()
		cmd := osexec.CommandContext(t.Context(), tool, append([]string{"--no-password", "--dbname=" + strings.TrimPrefix(u.Path, "/"), "--no-owner", "--no-privileges"}, args...)...)
		cmd.Env = append(os.Environ(), "PGHOST="+u.Hostname(), "PGPORT="+u.Port(), "PGUSER="+u.User.Username(), "PGPASSWORD="+pass, "PGSSLMODE="+u.Query().Get("sslmode"))
		if tool == "pg_dump" {
			cmd.Stdout = archive
		} else if _, err = archive.Seek(0, io.SeekStart); err == nil {
			cmd.Stdin = archive
		}
		if err = errors.Join(err, cmd.Run()); err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
	}
	run(d.URL, "pg_dump", "--format=custom")
	run(target.URL, "pg_restore", "--exit-on-error", "--single-transaction")
	restored, err := migrate.Open(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if err = migrate.Up(t.Context(), restored, migrations.FS); err != nil {
		t.Fatal(err)
	}
	all := columnsOf(t, db)
	if got := columnsOf(t, restored); !maps.Equal(all, got) {
		t.Fatal("the restored schema differs")
	}
	sameRows(t, "the restore", fingerprint(t, db, all), fingerprint(t, restored, all))
	// Guards came back too: a fact cannot be rewritten in the restored copy.
	if _, err = restored.ExecContext(t.Context(), `UPDATE credentials SET state='VERIFIED' WHERE state<>'VERIFIED'`); err == nil {
		t.Fatal("the restored database lost its guards")
	}
}

func digest(c string) string {
	out := ""
	for len(out) < 64 {
		out += c
	}
	return out
}
