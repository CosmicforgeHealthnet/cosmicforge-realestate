package integration

import (
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	ledger "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/legacy"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"github.com/jackc/pgx/v5"
)

// Only the disposable testkit source and a second empty testkit database are
// admissible. Keep credentials and the dump out of process arguments and logs.
func restoreProvider(t *testing.T, k *domaintest.Kit, account ids.ID, snapshot, before string) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	seed, err := catalogue.Open()
	if err != nil {
		t.Fatal(err)
	}
	plan, err := seed.Apply(ctx, k.RT.Pool)
	if err != nil {
		t.Fatal(err)
	}
	request, property := ids.New(), ids.New()
	event := ownerMaintenance(t, "maintenance.request.created.v1", request, maintenancePayload(request, property, "QUOTING", 3, nil, nil))
	if e := k.Deliver(usecases.OwnerConsumer, usecases.OwnerHandler(k.RT), event); e != nil {
		t.Fatal(e)
	}
	target := restoreProviderDatabase(t, ctx, k)
	db, err := migrate.Open(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = migrate.Up(ctx, db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	// Match the domain runtime's UTC timestamp serialization on the same connection.
	conn, err := target.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err = conn.Exec(ctx, "SET TIME ZONE 'UTC'"); err != nil {
		t.Fatal(err)
	}
	var after string
	if err = conn.QueryRow(ctx, snapshot, account).Scan(&after); err != nil || after != before {
		t.Fatalf("restored account or work history differs: %v", err)
	}
	current, err := seed.Apply(ctx, target.Pool)
	if err != nil || current.SHA256 != plan.SHA256 || current.Nodes != plan.Nodes || current.NewNodes != 0 || !current.Applied {
		t.Fatalf("restored catalogue drift: %v", err)
	}
	rt := &domainkit.Runtime{Pool: target.Pool}
	if err = rt.ApplyOnce(ctx, usecases.OwnerConsumer, event, func(context.Context, pgx.Tx, events.Envelope) error {
		return errors.New("restored consumer repeated an effect")
	}); err != nil {
		t.Fatal(err)
	}
	var intact bool
	if err = target.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_legacy_accounts WHERE legacy_id=$1 AND account_id=$1 AND review_state='REVIEW_REQUIRED')
 AND (SELECT count(*) FROM owner_work_requests WHERE owner_request_id=$2)=1`, account, request).Scan(&intact); err != nil || !intact {
		t.Fatalf("identity mapping or consumer projection lost: %v", err)
	}
	original, err := ledger.Verify(ctx, k.RT.Pool)
	if err != nil {
		t.Fatal(err)
	}
	result, err := ledger.Verify(ctx, target.Pool)
	if err != nil || original != result {
		t.Fatalf("restored legacy manifest mismatch: %v", err)
	}
	t.Logf("Restored v4 identity and work, %d catalogue nodes (%s) and one processed Owner event", plan.Nodes, plan.SHA256)
}

// The two restore rehearsals share the exact same dump and restore path.
func restoreProviderDatabase(t *testing.T, ctx context.Context, k *domaintest.Kit) *testkit.Database {
	t.Helper()
	target := testkit.NewDatabase(t, nil)
	// Stream a custom archive through standard I/O so CI can execute the
	// matching clients inside the PostgreSQL service without a host mount.
	archive, err := os.CreateTemp(t.TempDir(), "provider-*.dump")
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	run := func(dsn, tool string, args ...string) {
		t.Helper()
		u, err := url.Parse(dsn)
		if err != nil || !strings.HasPrefix(u.Path, "/cf_test_") {
			t.Fatal("restore requires a disposable database")
		}
		pass, _ := u.User.Password()
		cmd := exec.CommandContext(ctx, tool, append([]string{"--no-password", "--dbname=" + strings.TrimPrefix(u.Path, "/")}, args...)...)
		cmd.Env = append(os.Environ(), "PGHOST="+u.Hostname(), "PGPORT="+u.Port(), "PGUSER="+u.User.Username(), "PGPASSWORD="+pass, "PGSSLMODE="+u.Query().Get("sslmode"))
		if tool == "pg_dump" {
			cmd.Stdout = archive
		} else {
			size, err := archive.Seek(0, io.SeekCurrent)
			if err != nil || size < 5 {
				t.Fatalf("missing backup stream: %v", err)
			}
			if _, err = archive.Seek(0, io.SeekStart); err != nil {
				t.Fatal(err)
			}
			cmd.Stdin = archive
		}
		if err := cmd.Run(); err != nil {
			t.Fatalf("%s failed on disposable database: %v", tool, err)
		}
	}
	run(k.RT.Cfg.DatabaseURL.Reveal(), "pg_dump", "--format=custom", "--no-owner", "--no-privileges")
	run(target.URL, "pg_restore", "--exit-on-error", "--single-transaction", "--no-owner", "--no-privileges")
	return target
}
