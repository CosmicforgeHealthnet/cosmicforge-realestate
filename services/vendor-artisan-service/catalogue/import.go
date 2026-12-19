package catalogue

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
)

type Plan struct {
	Version   string `json:"version"`
	SHA256    string `json:"sha256"`
	Nodes     int    `json:"nodes"`
	NewNodes  int    `json:"new_nodes"`
	Conflicts int    `json:"conflicts"`
	Applied   bool   `json:"applied"`
}

type importQuery interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (s *Seed) Inspect(ctx context.Context, db importQuery) (Plan, error) {
	plan := Plan{Version: s.Version, SHA256: s.SHA256, Nodes: len(s.Nodes), NewNodes: len(s.Nodes)}
	if db == nil {
		return plan, nil
	}
	var pinned string
	var recorded, persisted int
	err := db.QueryRow(ctx, `SELECT sha256,node_count,(SELECT count(*) FROM provider_taxonomy_nodes n WHERE n.seed_version=i.version)
		FROM provider_taxonomy_seed_imports i WHERE version=$1`, s.Version).Scan(&pinned, &recorded, &persisted)
	if errors.Is(err, pgx.ErrNoRows) {
		keys, ids := make([]string, 0, len(s.Nodes)), make([]string, 0, len(s.Nodes))
		for _, n := range s.Nodes {
			keys, ids = append(keys, n.Key), append(ids, n.ID.String())
		}
		err := db.QueryRow(ctx, `SELECT count(*) FROM unnest($1::text[],$2::text[]) AS planned(key,id)
			WHERE EXISTS (SELECT 1 FROM provider_taxonomy_nodes n WHERE n.key=planned.key OR n.id::text=planned.id)`, keys, ids).Scan(&plan.Conflicts)
		plan.NewNodes -= plan.Conflicts
		return plan, err
	}
	if err != nil {
		return plan, err
	}
	if pinned != s.SHA256 || recorded != len(s.Nodes) || persisted != recorded {
		return plan, fmt.Errorf("catalogue: import manifest or stored node count differs for %s", s.Version)
	}
	if err := s.verifyDraft(ctx, db); err != nil {
		return plan, err
	}
	plan.NewNodes, plan.Applied = 0, true
	return plan, nil
}

// Apply commits precisely one version of the pinned draft. Reapplying that
// version verifies the manifest and leaves existing rows alone.
func (s *Seed) Apply(ctx context.Context, pool *pgxpool.Pool) (Plan, error) {
	var plan Plan
	err := database.WithTx(ctx, pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('provider-taxonomy-import',0))`); err != nil {
			return err
		}
		var err error
		plan, err = s.Inspect(ctx, tx)
		if err != nil || plan.Applied {
			return err
		}
		if plan.Conflicts > 0 {
			return fmt.Errorf("catalogue: %d existing nodes conflict with this draft; reconcile them before applying", plan.Conflicts)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO provider_taxonomy_seed_imports(version,sha256,node_count) VALUES($1,$2,$3)`, s.Version, s.SHA256, len(s.Nodes)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO provider_taxonomy_seed_units(code,seed_version) SELECT code,$1 FROM unnest($2::text[]) AS code`, s.Version, s.Units); err != nil {
			return err
		}
		batch := &pgx.Batch{}
		for _, n := range s.Nodes {
			batch.Queue(`INSERT INTO provider_taxonomy_nodes(id,key,role,level,label,attribute_template,parent_id,canonical_id,seed_version)
				VALUES($1,$2,$3,$4,$5,NULLIF($6,''),$7,$8,$9)`, n.ID, n.Key, n.Role, n.Level, n.Name, n.AttributeTemplate, n.ParentID, n.CanonicalID, s.Version)
			if n.SchemaVersion > 0 {
				batch.Queue(`INSERT INTO provider_taxonomy_schema_drafts(node_id,role,level,version,attributes,publication_policy)
					VALUES($1,$2,$3,$4,$5,$6)`, n.ID, n.Role, n.Level, n.SchemaVersion, n.Attributes, n.PublicationPolicy)
			}
		}
		return tx.SendBatch(ctx, batch).Close()
	})
	if err != nil {
		return Plan{}, err
	}
	plan.Applied = true
	return plan, nil
}
