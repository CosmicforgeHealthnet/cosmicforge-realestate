package catalogue

import (
	"context"
	"fmt"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Match persisted values as JSONB. Comparing a row count and an import
// digest alone would miss a relabelled node or edited attribute schema.
func (s *Seed) verifyDraft(ctx context.Context, q importQuery) error {
	var valid bool
	err := q.QueryRow(ctx, `WITH expected AS (
 SELECT * FROM jsonb_to_recordset($1::jsonb) AS e(id uuid,key text,role text,level text,name text,parent_id uuid,canonical_id uuid,
 attribute_template text,schema_version integer,attributes jsonb,publication_policy jsonb))
 SELECT NOT EXISTS(
 SELECT FROM expected e LEFT JOIN provider_taxonomy_nodes n ON n.id=e.id AND n.seed_version=$2
 LEFT JOIN provider_taxonomy_schema_drafts d ON d.node_id=n.id AND d.version=e.schema_version
 WHERE n.id IS NULL OR (n.key,n.role,n.level,n.label,n.parent_id,n.canonical_id,n.attribute_template)
 IS DISTINCT FROM (e.key,e.role,e.level,e.name,e.parent_id,e.canonical_id,nullif(e.attribute_template,''))
 OR (e.schema_version>0 AND (d.node_id IS NULL OR d.attributes IS DISTINCT FROM e.attributes OR d.publication_policy IS DISTINCT FROM e.publication_policy)))
 AND (SELECT array_agg(code ORDER BY code) FROM provider_taxonomy_seed_units WHERE seed_version=$2)
 =ARRAY(SELECT unnest($3::text[]) ORDER BY 1)`, s.Nodes, s.Version, s.Units).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return fmt.Errorf("catalogue: persisted draft differs from pinned input %s", s.Version)
	}
	return nil
}

// RollbackDraft applies only before business use. Keep every foreign key
// enabled and never cascade. A referenced object aborts the transaction.
func (s *Seed) RollbackDraft(ctx context.Context, pool *pgxpool.Pool, digest string) (Plan, error) {
	if digest != s.SHA256 || digest == "" {
		return Plan{}, fmt.Errorf("catalogue: specify the exact embedded draft SHA-256")
	}
	var plan Plan
	err := database.WithTx(ctx, pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('provider-taxonomy-import',0))`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `LOCK TABLE provider_taxonomy_seed_imports,provider_taxonomy_nodes,provider_taxonomy_schema_drafts,
 provider_taxonomy_seed_units,provider_role_applications,vendor_products,provider_publication_policies IN SHARE ROW EXCLUSIVE MODE NOWAIT`); err != nil {
			return err
		}
		before, err := s.Inspect(ctx, tx)
		if err != nil {
			return err
		}
		if !before.Applied {
			return fmt.Errorf("catalogue: draft is not installed")
		}
		var used bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_role_applications) OR EXISTS(SELECT FROM vendor_products)
 OR EXISTS(SELECT FROM provider_publication_policies) OR EXISTS(SELECT FROM provider_taxonomy_seed_imports WHERE version<>$1)
 OR (SELECT count(*) FROM provider_taxonomy_schema_drafts)<>$2`, s.Version, s.Counts["VENDOR_types"]+s.Counts["ARTISAN_types"]).Scan(&used)
		if err != nil {
			return err
		}
		if used {
			return fmt.Errorf("catalogue: retain draft with applications, policy, listings or subsequent revisions")
		}
		for _, statement := range []string{
			`DELETE FROM provider_taxonomy_schema_drafts d USING provider_taxonomy_nodes n WHERE d.node_id=n.id AND n.seed_version=$1`,
			`DELETE FROM provider_taxonomy_nodes WHERE seed_version=$1`,
			`DELETE FROM provider_taxonomy_seed_units WHERE seed_version=$1`,
			`DELETE FROM provider_taxonomy_seed_imports WHERE version=$1`,
		} {
			if _, err = tx.Exec(ctx, statement, s.Version); err != nil {
				return err
			}
		}
		plan, err = s.Inspect(ctx, tx)
		return err
	})
	if err != nil {
		return Plan{}, err
	}
	return plan, nil
}
