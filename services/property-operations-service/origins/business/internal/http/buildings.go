package businesshttp

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/projects"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/portfolio"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/outbox"
)

// RecordBuilt enters what a finished project put on this property. A node
// that the company already entered with the same name is that one, not a
// second. New nodes are drafts; activation keeps its ordinary checks.
func RecordBuilt(ctx context.Context, tx pgx.Tx, store *outbox.Store, property ids.ID, b projects.Built) (map[ids.ID]ids.ID, error) {
	var org, actor ids.ID
	if err := tx.QueryRow(ctx, `SELECT n.organisation_id,o.representative_account_id FROM inventory_nodes n JOIN organisations o ON o.id=n.organisation_id WHERE n.id=$1 AND n.kind='PROPERTY' AND n.state NOT IN ('RETIRED','ARCHIVED') AND o.state='ACTIVE' FOR UPDATE OF n`, property).Scan(&org, &actor); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = apperrors.Conflict("PROPERTY_ARCHIVED", "The property record is closed.")
		}
		return nil, err
	}
	root, err := portfolio.Get(ctx, tx, org, property)
	if err != nil {
		return nil, err
	}
	made := map[ids.ID]ids.ID{}
	for _, u := range b.Units {
		parent := property
		if u.Parent != nil {
			if id, ok := made[*u.Parent]; ok {
				parent = id
			}
		}
		var id ids.ID
		err = tx.QueryRow(ctx, `SELECT n.id FROM inventory_edges e JOIN inventory_nodes n ON n.id=e.child_id WHERE e.organisation_id=$1 AND e.parent_id=$2 AND e.relation='CONTAINS' AND n.kind=$3 AND lower(n.name)=lower($4) AND n.state NOT IN ('RETIRED','ARCHIVED') ORDER BY n.id LIMIT 1`, org, parent, u.Kind, u.Name).Scan(&id)
		if err == nil {
			made[u.ID] = id
			continue
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		id = ids.New()
		n := portfolio.Node{ID: id, OrganisationID: org, BranchID: root.BranchID, DepartmentID: root.DepartmentID, TeamID: root.TeamID, Kind: portfolio.Kind(u.Kind), Code: nodeCode(u.Code, id), Name: u.Name, State: "DRAFT",
			Timezone: root.Timezone, Currency: root.Currency, PolicyCode: root.PolicyCode, PolicyVersion: root.PolicyVersion}
		if u.Floor != nil {
			f := int(*u.Floor)
			n.Attributes.FloorNumber = &f
		}
		if u.Bedrooms != nil && *u.Bedrooms > 0 {
			beds := int(*u.Bedrooms)
			n.Attributes.Beds = &beds
		}
		if u.Area != nil {
			n.Attributes.AreaSquareMetres = strconv.Itoa(int(*u.Area))
		}
		if err = portfolio.Create(ctx, tx, n, nil, parent, actor); err != nil {
			return nil, err
		}
		if err = (portfolio.Repository{Outbox: store}).Commit(ctx, tx, org, id, actor, "CREATED", nil); err != nil {
			return nil, err
		}
		made[u.ID] = id
	}
	return made, audit(ctx, tx, tenant{Organisation: org, Account: actor}, "CONSTRUCTION_COMPLETED", "inventory_node", property, map[string]any{"project_id": b.Project, "units": len(made)})
}

// nodeCode keeps the customer's own code readable and unique in the company.
func nodeCode(code string, id ids.ID) string {
	out := []byte(code)
	for i, c := range out {
		if c == ' ' || c == '/' {
			out[i] = '-'
		}
	}
	return string(out) + "-" + id.String()[28:]
}
