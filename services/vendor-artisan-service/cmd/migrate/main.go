// Command migrate applies artisan_db Goose migrations:
//
//	migrate [up | down-to <version> | status | version | legacy --verify]
//
// DATABASE_URL (or DATABASE_URL_FILE) must point at artisan_db.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/legacy"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
)

func main() {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		if p := os.Getenv("DATABASE_URL_FILE"); p != "" {
			if b, err := os.ReadFile(p); err == nil {
				url = strings.TrimSpace(string(b))
			}
		}
	}
	args := os.Args[1:]
	ctx := context.Background()
	var err error
	if len(args) > 0 && args[0] == "catalogue" {
		err = runCatalogue(ctx, args[1:], url)
	} else if len(args) > 0 && args[0] == "legacy" {
		err = verifyLegacy(ctx, args[1:], url)
	} else {
		err = migrate.Run(ctx, args, url, migrations.FS, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runCatalogue(ctx context.Context, args []string, databaseURL string) error {
	rollback := len(args) == 2 && args[0] == "--rollback-draft"
	if !rollback && (len(args) != 1 || args[0] != "--dry-run" && args[0] != "--apply") {
		return fmt.Errorf("usage: migrate catalogue --dry-run|--apply|--rollback-draft <sha256>")
	}
	seed, err := catalogue.Open()
	if err != nil {
		return err
	}
	var plan catalogue.Plan
	if databaseURL == "" {
		if args[0] != "--dry-run" {
			return fmt.Errorf("catalogue change requires the Provider DATABASE_URL")
		}
		plan, err = seed.Inspect(ctx, nil)
	} else {
		pool, openErr := pgxpool.New(ctx, databaseURL)
		if openErr != nil {
			return fmt.Errorf("open Provider database: %w", openErr)
		}
		defer pool.Close()
		if rollback {
			plan, err = seed.RollbackDraft(ctx, pool, args[1])
		} else if args[0] == "--apply" {
			plan, err = seed.Apply(ctx, pool)
		} else {
			plan, err = seed.Inspect(ctx, pool)
		}
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(plan)
}

func verifyLegacy(ctx context.Context, args []string, url string) error {
	if len(args) != 1 || args[0] != "--verify" || url == "" {
		return fmt.Errorf("usage: migrate legacy --verify with a configured Provider database")
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return fmt.Errorf("invalid Provider database configuration")
	}
	defer pool.Close()
	report, err := legacy.Verify(ctx, pool)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(report)
}
