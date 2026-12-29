package e2e

import (
	"bytes"
	"context"
	"database/sql"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// backup is one database of the platform as it was when everything stopped.
type backup struct {
	name, dsn, archive, schema string
	rows                       map[string]string
}

// postgres runs a PostgreSQL client on a database of this test. The password
// stays out of the arguments; archives travel through standard streams so that
// the client may run inside the database's own container.
func postgres(t *testing.T, dsn, tool string, in *os.File, args ...string) []byte {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := strings.TrimPrefix(u.Path, "/")
	if !strings.HasPrefix(name, "cf_test_") && name != platform.PropertyOperationsDatabase {
		t.Fatal("a recovery rehearsal uses the databases of its own test")
	}
	password, _ := u.User.Password()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, tool, append([]string{"--no-password", "--dbname=" + name}, args...)...)
	cmd.Env = append(os.Environ(), "PGHOST="+u.Hostname(), "PGPORT="+u.Port(), "PGUSER="+u.User.Username(), "PGPASSWORD="+password, "PGSSLMODE="+u.Query().Get("sslmode"))
	var out, problem bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &problem
	if in != nil {
		cmd.Stdin = in
	}
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s %s: %v %s", tool, name, err, problem.String())
	}
	return out.Bytes()
}

var dumpToken = regexp.MustCompile(`(?m)^\\(un)?restrict .*$`)

// brackets are left out of a schema comparison: a restore stores "(a AND b) AND
// c" as "a AND b AND c". Every object, word and operator is still compared.
var brackets = strings.NewReplacer("(", "", ")", "")

// contents is a digest of the rows of every table, and the whole definition
// of the schema: tables, constraints, triggers, functions and grants.
func contents(t *testing.T, dsn string) (rows map[string]string, schema string) {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.ExecContext(t.Context(), "SET TIME ZONE 'UTC'"); err != nil {
		t.Fatal(err)
	}
	found, err := db.QueryContext(t.Context(), `SELECT format('%I.%I',schemaname,tablename) FROM pg_tables WHERE schemaname NOT IN ('pg_catalog','information_schema')`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for found.Next() {
		var name string
		if err = found.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if err = found.Err(); err != nil || len(tables) == 0 {
		t.Fatalf("%d tables: %v", len(tables), err)
	}
	rows = map[string]string{}
	for _, name := range tables {
		var digest string
		if err = db.QueryRowContext(t.Context(), `SELECT count(*)||' '||coalesce(md5(string_agg(md5(x::text),'' ORDER BY md5(x::text))),'') FROM `+name+` x`).Scan(&digest); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		rows[name] = digest
	}
	return rows, brackets.Replace(dumpToken.ReplaceAllString(string(postgres(t, dsn, "pg_dump", nil, "--schema-only")), ""))
}

// loseEveryDatabase crashes every service at once, backs its database up,
// destroys it, restores the backup and starts the services again on what came
// back. Only the gateway, the broker and the file store survive.
func (p *crossEnv) loseEveryDatabase(t *testing.T) {
	t.Helper()
	var services []platform.Service
	for _, s := range slices.Sorted(maps.Keys(p.env)) {
		p.stopAPI(s)
		p.killWorker(s)
		services = append(services, s)
	}
	if len(services) != 10 {
		t.Fatalf("%d database owners", len(services))
	}
	admin, err := sql.Open("pgx", testkit.PostgresAdminURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	var saved []backup
	for _, s := range services {
		u, err := url.Parse(p.dbs[s])
		if err != nil {
			t.Fatal(err)
		}
		b := backup{name: strings.TrimPrefix(u.Path, "/"), dsn: p.dbs[s], archive: filepath.Join(t.TempDir(), string(s)+".dump")}
		b.rows, b.schema = contents(t, b.dsn)
		if err = os.WriteFile(b.archive, postgres(t, b.dsn, "pg_dump", nil, "--format=custom"), 0o600); err != nil {
			t.Fatal(err)
		}
		saved = append(saved, b)
	}
	for _, b := range saved {
		if _, err = admin.ExecContext(t.Context(), `DROP DATABASE `+b.name+` WITH (FORCE)`); err != nil {
			t.Fatal(err)
		}
	}
	began, total := time.Now(), 0
	for _, b := range saved {
		if _, err = admin.ExecContext(t.Context(), `CREATE DATABASE `+b.name); err != nil {
			t.Fatal(err)
		}
		archive, err := os.Open(b.archive)
		if err != nil {
			t.Fatal(err)
		}
		postgres(t, b.dsn, "pg_restore", archive, "--exit-on-error", "--single-transaction")
		archive.Close()
		rows, schema := contents(t, b.dsn)
		if schema != b.schema {
			t.Fatalf("%s came back with another schema", b.name)
		}
		for name, want := range b.rows {
			if rows[name] != want {
				t.Errorf("%s of %s: %s, was %s", name, b.name, rows[name], want)
			}
		}
		if len(rows) != len(b.rows) || t.Failed() {
			t.Fatalf("%s did not come back whole", b.name)
		}
		total += len(rows)
	}
	for _, s := range services {
		p.startAPI(s)
		p.restartWorker(s)
	}
	t.Logf("%d databases with %d tables restored, compared and served again in %s", len(saved), total, time.Since(began).Round(time.Second))
}
