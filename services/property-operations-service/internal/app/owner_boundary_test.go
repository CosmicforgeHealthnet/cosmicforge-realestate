package app

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The owners' part opens its own schema of the Property Operations database
// and nothing else.
func TestOwnerOriginRefusesAnotherDatabase(t *testing.T) {
	db := testkit.NewDatabase(t, nil, "CREATE SCHEMA po_owner; CREATE SCHEMA po_business")
	for _, path := range []string{owner.Schema, "po_business", "po_owner,public"} {
		cfg, err := pgxpool.ParseConfig(db.URL)
		if err != nil {
			t.Fatal(err)
		}
		cfg.ConnConfig.Database = "property_operations_db"
		cfg.ConnConfig.RuntimeParams["search_path"] = path
		cfg.BeforeConnect = func(_ context.Context, c *pgx.ConnConfig) error { c.Database = db.Name; return nil }
		pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		if err = pool.Ping(t.Context()); err != nil {
			t.Fatal("the refusal must not come from a lost connection", err)
		}
		if _, err = owner.NewAPI(t.Context(), pool, config.FromMap(nil), slog.Default()); err == nil || !strings.Contains(err.Error(), "requires the Property Operations database") {
			t.Fatal("opened", path, err)
		}
	}
}
