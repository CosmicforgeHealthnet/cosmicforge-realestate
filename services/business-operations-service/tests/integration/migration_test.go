package integration

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestOutboxMigrationFromEmptyDatabase(t *testing.T) {
	base := os.Getenv("CF_TEST_POSTGRES_URL")
	if base == "" {
		if os.Getenv("CF_REQUIRE_INTEGRATION") == "1" {
			t.Fatal("CF_TEST_POSTGRES_URL is required")
		}
		t.Skip("PostgreSQL integration URL not configured")
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dbname := "bo_migration_" + uuid.NewString()[:8]
	if _, err = admin.ExecContext(ctx, fmt.Sprintf("CREATE DATABASE %s", dbname)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", dbname))
	})
	u.Path = "/" + dbname
	testDB, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer testDB.Close()
	if err := migrate.Up(ctx, testDB, migrations.FS); err != nil {
		t.Fatal(err)
	}
	if err := migrate.Up(ctx, testDB, migrations.FS); err != nil {
		t.Fatalf("second up should be a no-op: %v", err)
	}
	version, err := migrate.Version(ctx, testDB, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	files, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	// Never permit removal of a required migration or an untested gap.
	for i, file := range files {
		if !strings.HasPrefix(file, fmt.Sprintf("%05d_", i+1)) {
			t.Fatalf("missing or duplicate migration before %s", file)
		}
	}
	if len(files) < 54 || version != int64(len(files)) {
		t.Fatalf("version=%d, embedded migrations=%d, require at least 54", version, len(files))
	}
	var applied int
	if err = testDB.QueryRowContext(ctx, "SELECT count(DISTINCT version_id) FROM goose_db_version WHERE is_applied AND version_id>0").Scan(&applied); err != nil || applied != len(files) {
		t.Fatalf("applied=%d, embedded=%d, err=%v", applied, len(files), err)
	}
	for _, query := range []string{
		"SELECT handover, handover_by, handover_at, handover_approval_id FROM business_project_authorizations LIMIT 0",
		"SELECT 1 FROM business_maintenance_collections LIMIT 0",
		"SELECT sync_after, sync_failures FROM property_supply_orders LIMIT 0",
		"SELECT 1 FROM provider_asset_service_records LIMIT 0",
	} {
		if _, err = testDB.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	var guard bool
	if err = testDB.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM pg_constraint WHERE conrelid='public.property_supply_orders'::regclass AND conname='handover_only_for_replacement')").Scan(&guard); err != nil || !guard {
		t.Fatalf("handover constraint missing: %v", err)
	}

	var exists bool
	if err := testDB.QueryRowContext(ctx, "SELECT to_regclass('public.outbox_events') IS NOT NULL").Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		t.Fatal("outbox_events table missing after migration")
	}
}
