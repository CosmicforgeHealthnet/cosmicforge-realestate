// Package originfixture provides private origin database fixtures to retained
// integration tests. No production service imports this package.
package originfixture

import (
	"io/fs"
	"net/url"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"github.com/jackc/pgx/v5"
)

// New uses a different testkit database for every test. The migrated schema
// and Goose history have exactly the search path used by the hosted origin.
func New(t *testing.T, schema string, chain fs.FS) *testkit.Database {
	t.Helper()
	if schema != "po_business" && schema != "po_owner" {
		t.Fatal("unsupported origin")
	}
	db := testkit.NewDatabase(t, nil)
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := db.Pool.Exec(t.Context(), "CREATE SCHEMA "+quoted+"; REVOKE ALL ON SCHEMA "+quoted+" FROM PUBLIC"); err != nil {
		t.Fatal(err)
	}
	db.Pool.Close()
	target, err := url.Parse(db.URL)
	if err != nil {
		t.Fatal("invalid fixture database URL")
	}
	q := target.Query()
	q.Set("search_path", schema)
	target.RawQuery = q.Encode()
	db.URL = target.String()
	migrator, err := migrate.Open(db.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer migrator.Close()
	if err := migrate.Up(t.Context(), migrator, chain); err != nil {
		t.Fatal(err)
	}
	cfg := database.Config{URL: security.NewSecret(db.URL), SearchPath: schema}
	if schema == "po_owner" {
		// Owner's retained test configuration allows nested unit-of-work
		// readbacks during a request. Keep its tested pool capacity on 1 CPU.
		cfg.MaxConns = 20
	}
	db.Pool, err = database.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Pool.Close)
	var isolated bool
	err = db.Pool.QueryRow(t.Context(), `SELECT current_database()=$1 AND current_schema()=$2
		AND current_setting('search_path')=$2 AND to_regclass('goose_db_version') IS NOT NULL
		AND to_regclass('public.goose_db_version') IS NULL`, db.Name, schema).Scan(&isolated)
	if err != nil || !isolated {
		t.Fatalf("incorrect %s migration namespace: %v", schema, err)
	}
	return db
}
