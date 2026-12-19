package usecases

import (
	"context"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type productConnection struct {
	Kind    string `json:"kind"`
	ID      ids.ID `json:"id"`
	Version int64  `json:"version"`
}

type connections struct {
	Version  int64               `json:"product_version"`
	Revision int64               `json:"revision"`
	Links    []productConnection `json:"links"`
}

func linkChanged() error {
	return apperrors.Conflict("PRODUCT_LINK_CHANGED", "Check the published product, related listings and revision.")
}

// Read both endpoints through the live publication rules. A link is a
// suggestion only. The buyer must separately select and pay for each item.
const liveLinkTitles = `WITH selection AS (
 SELECT x.kind,x.id,x.version,j.pos FROM jsonb_array_elements($1::jsonb) WITH ORDINALITY AS j(item,pos) CROSS JOIN LATERAL jsonb_to_record(j.item) AS x(kind text,id uuid,version bigint)
)
SELECT x.kind,x.id,x.version,CASE WHEN x.kind='INSTALLATION' THEN
 (SELECT n.label ` + publishedServiceAccess + ` AND s.id=x.id AND s.version=x.version AND s.workspace_id=$2 AND v.payload->>'mode' IS DISTINCT FROM 'EMERGENCY' LIMIT 1)
 ELSE (SELECT v.payload->>'title' ` + publicProductSource + ` AND p.id=x.id AND p.version=x.version AND p.workspace_id=$2 LIMIT 1) END
 FROM selection x ORDER BY x.pos`

func liveProductLinks(ctx context.Context, tx pgx.Tx, workspace ids.ID, links []productConnection) ([]map[string]any, error) {
	items := make([]map[string]any, 0, len(links))
	if len(links) == 0 {
		return items, nil
	}
	rows, err := tx.Query(ctx, liveLinkTitles, links, workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var link productConnection
		var title *string
		if err = rows.Scan(&link.Kind, &link.ID, &link.Version, &title); err != nil {
			return nil, err
		}
		if title != nil {
			items = append(items, map[string]any{"kind": link.Kind, "id": link.ID, "version": link.Version, "title": *title})
		}
	}
	return items, rows.Err()
}

const linkRevision = `SELECT p.workspace_id,p.version,coalesce(l.revision,0),coalesce(l.connections,'[]'::jsonb)
 FROM vendor_products p LEFT JOIN LATERAL (
 SELECT revision,connections FROM vendor_product_connections WHERE product_id=p.id AND product_version=p.version
 ORDER BY revision DESC LIMIT 1) l ON true WHERE p.id=$1`

func (s *svc) setProductLinks(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in connections
	s.rt.Command(w, r, "product.links", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.Links == nil || len(in.Links) > 12 {
			return domainkit.Change{}, apperrors.InvalidRequest("Supply up to twelve related listings.")
		}
		seen := map[ids.ID]bool{id: true}
		for _, link := range in.Links {
			if seen[link.ID] || link.Version < 1 || link.ID.ValidateV7() != nil ||
				(link.Kind != "ACCESSORY" && link.Kind != "COMPATIBLE" && link.Kind != "INSTALLATION" && link.Kind != "ALTERNATIVE") {
				return domainkit.Change{}, apperrors.InvalidRequest("Choose distinct published accessories, compatible items, alternatives or installation services.")
			}
			seen[link.ID] = true
		}
		actor := domainkit.ActorID(ctx)
		var workspace ids.ID
		e := tx.QueryRow(ctx, `SELECT p.workspace_id FROM vendor_products p JOIN provider_workspace_memberships m ON m.workspace_id=p.workspace_id
 WHERE p.id=$1 AND p.version=$2 AND m.account_id=$3 AND m.membership='OWNER' FOR UPDATE OF p`, id, in.Version, actor).Scan(&workspace)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, linkChanged()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		var current int64
		if e = tx.QueryRow(ctx, `SELECT coalesce(max(revision),0) FROM vendor_product_connections WHERE product_id=$1 AND product_version=$2`, id, in.Version).Scan(&current); e != nil {
			return domainkit.Change{}, e
		}
		if current != in.Revision {
			return domainkit.Change{}, linkChanged()
		}
		if len(in.Links) > 0 {
			check := append([]productConnection{{ID: id, Version: in.Version, Kind: "SOURCE"}}, in.Links...)
			available, e := liveProductLinks(ctx, tx, workspace, check)
			if e != nil {
				return domainkit.Change{}, e
			}
			if len(available) != len(check) {
				return domainkit.Change{}, linkChanged()
			}
		}
		in.Revision++
		_, e = tx.Exec(ctx, `INSERT INTO vendor_product_connections(product_id,product_version,revision,connections,created_by) VALUES($1,$2,$3,$4,$5)`, id, in.Version, in.Revision, in.Links, actor)
		return domainkit.Change{Body: in, Audit: &audit.Event{Action: "product.links.updated", TargetType: "product", TargetID: id}}, e
	})
}

func (s *svc) productLinks(public bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		ctx := r.Context()
		var result any
		err = pgx.BeginTxFunc(ctx, s.rt.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
			var data connections
			var workspace ids.ID
			sql := linkRevision
			args := []any{id}
			if public {
				sql += ` AND EXISTS(SELECT 1 ` + publicProductSource + ` AND p.id=$1)`
			} else {
				sql += ` AND EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=p.workspace_id AND m.account_id=$2 AND m.membership='OWNER')`
				args = append(args, domainkit.ActorID(ctx))
			}
			e := tx.QueryRow(ctx, sql, args...).Scan(&workspace, &data.Version, &data.Revision, &data.Links)
			if errors.Is(e, pgx.ErrNoRows) {
				return apperrors.NotFound("PRODUCT_NOT_FOUND", "Product not found.")
			}
			if e != nil {
				return e
			}
			if !public {
				result = data
				return nil
			}
			items, e := liveProductLinks(ctx, tx, workspace, data.Links)
			result = map[string]any{"product_id": id, "product_version": data.Version, "items": items}
			return e
		})
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		domainkit.Data(w, http.StatusOK, result)
	}
}
