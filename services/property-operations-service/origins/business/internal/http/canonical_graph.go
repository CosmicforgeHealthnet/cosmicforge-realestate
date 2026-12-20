package businesshttp

import (
	"context"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/portfolio"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/workforce"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/permissions"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// These are the only fields needed to connect visible source identities.
// Do not expose unrestricted parents, credentials, attributes or audit actors.
type graphItem struct {
	ID       ids.ID         `json:"id"`
	Kind     portfolio.Kind `json:"kind"`
	Name     string         `json:"name"`
	State    string         `json:"state"`
	Version  int64          `json:"version"`
	Parent   *ids.ID        `json:"parent_id,omitempty"`
	RoomType *ids.ID        `json:"room_type_id,omitempty"`
}

func (h *Handler) canonicalInventoryGraph(w http.ResponseWriter, r *http.Request, summary bool) bool {
	if !auth.GatewayBinding(r.Context()) {
		return false
	}
	root, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		reply(w, r, 0, nil, apperrors.InvalidRequest("Invalid property identifier."))
		return true
	}
	limit, offset, err := pagination(r)
	if err != nil {
		reply(w, r, 0, nil, err)
		return true
	}
	ctx := r.Context()
	var result any
	err = pgx.BeginTxFunc(ctx, h.Auth.Service.Pool, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		// Use the source read path. Passing the mutation transaction interface
		// would acquire write locks on the organisation and membership.
		q := struct{ database.Querier }{tx}
		t, err := h.load(ctx, q)
		if err != nil {
			return err
		}
		if _, acting := managerActingFrom(ctx); acting {
			return apperrors.PermissionDenied("Direct Business membership is required.")
		}
		items, err := graphItems(ctx, q, t, root, h.Auth.Service.Now().UTC())
		if err != nil {
			return err
		}
		result = graphResponse(root, items, summary, limit, offset)
		return nil
	})
	reply(w, r, http.StatusOK, result, err)
	return true
}

// Read only physical descendants and direct portfolio memberships. A portfolio
// is a leaf of this view, never a starting point for discovering siblings.
const graphQuery = `WITH RECURSIVE physical(id) AS (
 SELECT $2::uuid
 UNION
 SELECT e.child_id FROM physical p JOIN inventory_edges e ON e.parent_id=p.id
 WHERE e.organisation_id=$1 AND e.relation='CONTAINS'
), scope(id) AS (
 SELECT id FROM physical
 UNION ALL
 SELECT parent_id FROM inventory_edges WHERE organisation_id=$1 AND child_id=$2 AND relation='MEMBERSHIP'
)
SELECT n.id,n.kind,n.name,n.state,n.version,
 CASE WHEN n.id<>$2 AND n.kind<>'PORTFOLIO' THEN parent.parent_id END,n.room_type_id
 FROM scope s JOIN inventory_nodes n ON n.organisation_id=$1 AND n.id=s.id
 LEFT JOIN inventory_edges parent ON parent.organisation_id=n.organisation_id AND parent.child_id=n.id AND parent.relation='CONTAINS'
 ORDER BY n.id LIMIT 10001`

func graphItems(ctx context.Context, q database.Querier, t tenant, root ids.ID, now time.Time) ([]graphItem, error) {
	rootNode, err := portfolio.Get(ctx, q, t.Organisation, root)
	if err != nil {
		return nil, err
	}
	if rootNode.Kind != portfolio.Property {
		return nil, apperrors.NotFound("INVENTORY_NOT_FOUND", "Property not found.")
	}
	// A caller can have a role on a branch and explicit denials on a department,
	// team or child. Resolve the real source ancestry for each permission check.
	allowed := func(kind portfolio.Kind, id ids.ID) (bool, error) {
		target, err := portfolio.Resolve(ctx, q, t.Organisation, string(kind), id)
		if err != nil {
			return false, err
		}
		return graphAllowed(t, target, kind, now), nil
	}
	ok, err := allowed(portfolio.Property, root)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperrors.PermissionDenied("Property and structure permissions are required.")
	}
	rows, err := q.Query(ctx, graphQuery, t.Organisation, root)
	if err != nil {
		return nil, err
	}
	candidates, err := pgx.CollectRows(rows, pgx.RowToStructByPos[graphItem])
	if err != nil {
		return nil, err
	}
	if len(candidates) > 10000 {
		return nil, apperrors.InvalidRequest("Inventory graph exceeds the interactive limit.")
	}
	items := make([]graphItem, 0, len(candidates))
	visible := make(map[ids.ID]portfolio.Kind, len(candidates))
	for _, node := range candidates {
		if node.ID != root {
			ok, err = allowed(node.Kind, node.ID)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		visible[node.ID] = node.Kind
		items = append(items, node)
	}
	// Prune references only after checking both endpoints. A child may have a
	// different department than its parent or its room type.
	for i := range items {
		n := &items[i]
		if n.Parent != nil && visible[*n.Parent] == "" {
			n.Parent = nil
		}
		if n.RoomType != nil && visible[*n.RoomType] != portfolio.RoomType {
			n.RoomType = nil
		}
	}
	return items, nil
}

func graphAllowed(t tenant, target workforce.Target, kind portfolio.Kind, now time.Time) bool {
	if target.Scope.Organisation != t.Organisation || target.Scope.Kind != string(kind) || !kind.Valid() {
		return false
	}
	// Temporary and emergency elevation never confer access to this view.
	for _, capability := range []string{"structure:read", portfolio.Capability(kind, false)} {
		in := workforce.DecisionInput{AccountID: t.Account, Target: target, Capability: permissions.Permission(capability), Now: now, MFAAt: t.MFAAt, StepUpWindow: 5 * time.Minute}
		if workforce.Authorize(t.Direct, in) != nil || workforce.Authorize(t.Membership, in) != nil {
			return false
		}
	}
	return true
}

func graphResponse(root ids.ID, items []graphItem, summary bool, limit, offset int) any {
	if !summary {
		items = items[min(offset, len(items)):min(offset+limit, len(items))]
	}
	counts, active, states := map[portfolio.Kind]int{}, map[portfolio.Kind]int{}, map[string]int{}
	for _, node := range items {
		counts[node.Kind]++
		states[node.State]++
		if node.State == "ACTIVE" {
			active[node.Kind]++
		}
	}
	if summary {
		return map[string]any{"root_id": root, "visible_count": len(items), "counts_by_kind": counts, "active_counts_by_kind": active, "counts_by_state": states}
	}
	return map[string]any{"root_id": root, "items": items, "active_counts_on_page": active, "limit": limit, "offset": offset}
}
