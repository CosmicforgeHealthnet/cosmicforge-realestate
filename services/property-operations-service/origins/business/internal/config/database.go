package config

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
)

const DatabaseName = "property_operations_db"
const Schema = "po_business"

var ErrDatabaseBoundary = errors.New("Business origin requires the Property Operations database and a dedicated po_business pool")

func pinned(database, path string) bool { return database == DatabaseName && path == Schema }

// ValidatePool checks both the startup settings for every new connection and
// the effective SQL namespace. A missing schema or missing USAGE privilege
// would otherwise permit a silent fallback to another property origin.
func ValidatePool(ctx context.Context, pool *pgxpool.Pool) error {
	if pool == nil {
		return ErrDatabaseBoundary
	}
	c := pool.Config().ConnConfig
	if !pinned(c.Database, c.RuntimeParams["search_path"]) {
		return ErrDatabaseBoundary
	}
	var database, path, schema string
	if err := pool.QueryRow(ctx, `SELECT current_database(),current_setting('search_path'),current_schema()`).Scan(&database, &path, &schema); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrDatabaseBoundary
	}
	if !pinned(database, path) || schema != Schema {
		return ErrDatabaseBoundary
	}
	return nil
}
