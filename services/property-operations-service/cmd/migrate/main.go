package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/migrations"
	business "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/migrations"
	owner "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/migrations"
	sharedcfg "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	loader := sharedcfg.New()
	url := loader.Secret("DATABASE_URL", true).Reveal()
	if err := loader.Err(); err != nil {
		return err
	}
	cfg, err := pgx.ParseConfig(url)
	if err != nil || cfg.Database != platform.PropertyOperationsDatabase {
		return fmt.Errorf("migration requires the Property Operations database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cfg.RuntimeParams["search_path"] = "public"
	guard, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("connect Property Operations migration database")
	}
	defer guard.Close(context.Background())
	var name string
	if err = guard.QueryRow(ctx, "SELECT current_database()").Scan(&name); err != nil || name != cfg.Database {
		return fmt.Errorf("migration database ownership could not be verified")
	}
	var locked bool
	if err = guard.QueryRow(ctx, "SELECT pg_try_advisory_lock(hashtextextended('property_operations_migrations',0))").Scan(&locked); err != nil || !locked {
		return fmt.Errorf("property Operations migration lock unavailable")
	}
	args := os.Args[1:]
	db := stdlib.OpenDB(*cfg)
	defer db.Close()
	cmd := "up"
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "preflight":
		if err = migrate.Preflight(ctx, db, owner.RequiredExtensions); err != nil {
			return err
		}
		fmt.Fprintln(os.Stdout, "preflight ok")
		return nil
	case "up":
		if err = migrate.Preflight(ctx, db, owner.RequiredExtensions); err != nil {
			return err
		}
		if _, err = guard.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS po_owner; CREATE SCHEMA IF NOT EXISTS po_business; REVOKE ALL ON SCHEMA po_owner,po_business FROM PUBLIC"); err != nil {
			return fmt.Errorf("initialize private origin schemas: %w", err)
		}
		ownerDB := cfg.Copy()
		ownerDB.RuntimeParams["search_path"] = "po_owner"
		personal := stdlib.OpenDB(*ownerDB)
		defer personal.Close()
		if err = migrate.Up(ctx, personal, owner.FS); err != nil {
			return fmt.Errorf("owner migration: %w", err)
		}
		businessDB := cfg.Copy()
		businessDB.RuntimeParams["search_path"] = "po_business"
		enterprise := stdlib.OpenDB(*businessDB)
		defer enterprise.Close()
		if err = migrate.Up(ctx, enterprise, business.FS); err != nil {
			return fmt.Errorf("business migration: %w", err)
		}
		return migrate.Up(ctx, db, migrations.FS)
	case "status":
		return migrate.Status(ctx, db, migrations.FS, os.Stdout)
	case "version":
		version, err := migrate.Version(ctx, db, migrations.FS)
		if err == nil {
			fmt.Fprintln(os.Stdout, version)
		}
		return err
	default:
		return fmt.Errorf("supported commands: up, preflight, status, version")
	}
}
