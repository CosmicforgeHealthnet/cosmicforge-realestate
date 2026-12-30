package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/projects"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/repositories/db"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// RecordBuilt enters what a finished project put on this property. A building
// or unit that the owner already entered under the same name is that one, not
// a second. Land that now carries a building stops being bare land; its
// parcels stay.
func (s *Service) RecordBuilt(ctx context.Context, property ids.ID, b projects.Built) (map[ids.ID]ids.ID, error) {
	tx, now := mustTx(ctx), s.now()
	p, err := s.q.GetPropertyForUpdate(ctx, tx, property)
	if err != nil {
		return nil, err
	}
	if p.Status == "ARCHIVED" {
		return nil, conflict("PROPERTY_ARCHIVED", "The property record is closed.")
	}
	if p.Category == "LAND" {
		category := "MIXED_USE"
		for _, u := range b.Units {
			if u.Bedrooms != nil && *u.Bedrooms > 0 {
				category = "RESIDENTIAL"
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE properties SET category=$2,property_type='BUILDING',year_built=$3,version=version+1,updated_at=$4 WHERE id=$1`, property, category, b.At.UTC().Year(), now); err != nil {
			return nil, err
		}
	}
	made := map[ids.ID]ids.ID{}
	for _, u := range b.Units {
		var parent *ids.ID
		if u.Parent != nil {
			if id, ok := made[*u.Parent]; ok {
				parent = &id
			}
		}
		label := clipTo(u.Name, 80)
		var id ids.ID
		err = tx.QueryRow(ctx, `SELECT id FROM property_units WHERE property_id=$1 AND parent_unit_id IS NOT DISTINCT FROM $2 AND lower(label)=lower($3) AND status='ACTIVE'`, property, parent, label).Scan(&id)
		if isNoRows(err) {
			var unit db.PropertyUnit
			unit, err = s.q.InsertUnit(ctx, tx, db.InsertUnitParams{ID: ids.New(), PropertyID: property, ParentUnitID: parent, UnitType: u.Kind, Label: label,
				FloorNumber: u.Floor, Bedrooms: u.Bedrooms, Bathrooms: u.Bathrooms, FloorAreaSqm: u.Area, CreatedAt: now})
			id = unit.ID
		}
		if err != nil {
			return nil, err
		}
		made[u.ID] = id
	}
	if err = s.propertyHistory(ctx, property, "CONSTRUCTION_COMPLETED", b.Title, "customer_project", b.Project); err != nil {
		return nil, err
	}
	if p, err = s.q.GetProperty(ctx, tx, property); err != nil {
		return nil, err
	}
	return made, s.emitProperty(ctx, "property.updated.v1", p, []string{"units"})
}
