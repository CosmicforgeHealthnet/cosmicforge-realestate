package usecases

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func procurementMissing() error {
	return apperrors.NotFound("PROCUREMENT_NOT_FOUND", "No matching procurement record.")
}
func procurementStale() error {
	return apperrors.Conflict("PROCUREMENT_CHANGED", "Refresh the request, seller terms, approval, remaining quantities and budget.")
}
func procurementInput() error {
	return apperrors.InvalidRequest("Check the material, quantities, terms, delivery dates and approval details.")
}
func procurementErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return procurementStale()
	}
	return err
}

func procurementChange(action, kind string, id ids.ID, status int, data map[string]any) domainkit.Change {
	data["id"] = id
	return domainkit.Change{Status: status, Body: data, Audit: &audit.Event{Action: "procurement." + action, TargetType: kind, TargetID: id}}
}
func procurementOwner(ctx context.Context, tx pgx.Tx, workspace ids.ID) error {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT true FROM provider_workspace_memberships m JOIN domain_accounts a ON a.id=m.account_id
 WHERE m.workspace_id=$1 AND m.account_id=$2 AND m.membership='OWNER' AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL FOR SHARE OF m,a`, workspace, domainkit.ActorID(ctx)).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return procurementMissing()
	}
	if err != nil {
		return err
	}
	if err = staffRole(ctx, tx, workspace, vendorRole); err != nil {
		return err
	}
	return requireStaffStepUp(ctx, tx)
}
func (s *svc) newSupplier(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Workspace ids.ID     `json:"workspace_id"`
		Label     string     `json:"label"`
		Reference string     `json:"reference"`
		Until     *time.Time `json:"retain_until"`
	}
	s.rt.Command(w, r, "procurement.supplier", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if err := procurementOwner(ctx, tx, in.Workspace); err != nil {
			return domainkit.Change{}, err
		}
		in.Label = strings.TrimSpace(in.Label)
		in.Reference = strings.ToUpper(strings.TrimSpace(in.Reference))
		if !supplierDetails(in.Label, in.Reference, in.Until, s.rt.Now()) {
			return domainkit.Change{}, procurementInput()
		}
		id := ids.New()
		tag, err := tx.Exec(ctx, "INSERT INTO vendor_supplier_profiles(id,workspace_id,label,reference,retain_until) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING", id, in.Workspace, in.Label, in.Reference, in.Until)
		if err == nil && tag.RowsAffected() != 1 {
			return domainkit.Change{}, procurementStale()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		return s.supplierChanged(ctx, tx, id, 1, "created", 201)
	})
}

type rfqLine struct {
	Type          ids.ID    `json:"type_id"`
	Specification string    `json:"specification"`
	Brands        []string  `json:"allowed_brands"`
	Grades        []string  `json:"allowed_grades"`
	Quantity      string    `json:"quantity"`
	Unit          string    `json:"unit"`
	Due           time.Time `json:"due_at"`
	Rule          *ids.ID   `json:"replenishment_id"`
	RuleVersion   *int64    `json:"replenishment_version"`
}

func validOptions(items []string) bool {
	if len(items) > 25 {
		return false
	}
	for i, item := range items {
		if strings.TrimSpace(item) == "" || len(item) > 100 || slices.Contains(items[:i], item) {
			return false
		}
	}
	return true
}

func (s *svc) newRFQ(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Workspace ids.ID    `json:"workspace_id"`
		Warehouse ids.ID    `json:"warehouse_id"`
		Access    string    `json:"access"`
		Deadline  time.Time `json:"deadline"`
		Currency  string    `json:"currency"`
		Budget    int64     `json:"budget_minor"`
		Invite    []ids.ID  `json:"invite"`
		Lines     []rfqLine `json:"lines"`
	}
	s.rt.Command(w, r, "procurement.publish", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if len(in.Lines) == 0 || len(in.Lines) > 40 || in.Currency != "NGN" || in.Budget <= 0 || in.Budget > 9000000000000000 || !in.Deadline.After(s.rt.Now()) || in.Deadline.After(s.rt.Now().AddDate(1, 0, 0)) {
			return domainkit.Change{}, procurementInput()
		}
		switch in.Access {
		case "OPEN", "DIRECT":
			if len(in.Invite) != 0 {
				return domainkit.Change{}, procurementInput()
			}
		case "LIMITED":
			if len(in.Invite) < 2 || len(in.Invite) > 50 {
				return domainkit.Change{}, procurementInput()
			}
		case "PRIVATE":
			if len(in.Invite) != 1 {
				return domainkit.Change{}, procurementInput()
			}
		default:
			return domainkit.Change{}, procurementInput()
		}
		if err := procurementOwner(ctx, tx, in.Workspace); err != nil {
			return domainkit.Change{}, err
		}
		if err := requireIntake(ctx, tx, vendorRole, in.Workspace); err != nil {
			return domainkit.Change{}, err
		}

		id := ids.New()
		tag, err := tx.Exec(ctx, `INSERT INTO vendor_rfqs(id,workspace_id,warehouse_id,created_by,access,deadline,currency,budget)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8 FROM vendor_warehouses WHERE workspace_id=$2 AND id=$3 AND closed_at IS NULL AND $6::timestamptz>clock_timestamp() FOR SHARE`, id, in.Workspace, in.Warehouse, domainkit.ActorID(ctx), in.Access, in.Deadline, in.Currency, in.Budget)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, procurementMissing()
		}
		for i, seller := range in.Invite {
			if seller == in.Workspace || slices.Contains(in.Invite[:i], seller) {
				return domainkit.Change{}, procurementInput()
			}
			if err = staffRole(ctx, tx, seller, vendorRole); err != nil {
				return domainkit.Change{}, err
			}
			if _, err = tx.Exec(ctx, "INSERT INTO vendor_rfq_invitations(rfq_id,seller_id) VALUES($1,$2)", id, seller); err != nil {
				return domainkit.Change{}, err
			}
		}
		refs := make([]ids.ID, len(in.Lines))
		for i, line := range in.Lines {
			if !jobText(line.Specification) || !validStockQuantity(line.Quantity, line.Unit) || !line.Due.After(in.Deadline) || line.Due.After(in.Deadline.AddDate(5, 0, 0)) || !validOptions(line.Brands) || !validOptions(line.Grades) || (line.Rule == nil) != (line.RuleVersion == nil) {
				return domainkit.Change{}, procurementInput()
			}
			refs[i] = ids.New()
			tag, err = tx.Exec(ctx, `INSERT INTO vendor_rfq_lines(id,rfq_id,type_id,specification,allowed_brands,allowed_grades,qty,unit,due_at,replenishment_id,replenishment_version)
 SELECT $1,$2,$3,$4,coalesce($5::text[],'{}'),coalesce($6::text[],'{}'),$7::text::numeric,$8,$9,$10,$11
 FROM provider_taxonomy_nodes n JOIN provider_taxonomy_seed_units u ON u.code=$8
 WHERE n.id=$3 AND n.level='PRODUCT_TYPE' AND n.role='VENDOR' AND ($10::uuid IS NULL OR EXISTS(
 SELECT FROM vendor_replenishment_rules rr JOIN vendor_product_skus k ON k.workspace_id=rr.workspace_id AND k.variant_id=rr.sku_id
 JOIN vendor_products p ON p.id=k.product_id AND p.state<>'ARCHIVED' AND p.category_type_id=n.id
 WHERE rr.id=$10 AND rr.version=$11 AND rr.warehouse_id=$12 AND rr.unit=u.code AND rr.target>=$7::text::numeric FOR SHARE OF rr,p))`, refs[i], id, line.Type, line.Specification, line.Brands, line.Grades, line.Quantity, line.Unit, line.Due, line.Rule, line.RuleVersion, in.Warehouse)
			if err != nil {
				return domainkit.Change{}, err
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, procurementInput()
			}
		}
		err = s.rfqEvent(ctx, tx, id, "OPEN", 1)
		return procurementChange("published", "rfq", id, 201, map[string]any{"version": 1, "state": "OPEN", "line_ids": refs}), err
	})
}

func (s *svc) rfqEvent(ctx context.Context, tx pgx.Tx, id ids.ID, state string, version int64) error {
	return s.emit(ctx, tx, "artisan.rfq.changed.v1", "rfq", id, map[string]any{"id": id, "version": version, "state": state})
}
func (s *svc) cancelRFQ(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Version int64 `json:"version"`
	}
	s.rt.Command(w, r, "procurement.cancel_rfq", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var workspace ids.ID
		e := tx.QueryRow(ctx, `UPDATE vendor_rfqs SET state='CANCELLED',version=version+1 WHERE id=$1 AND created_by=$2 AND version=$3 AND state IN ('OPEN','PARTIALLY_AWARDED') AND deadline>clock_timestamp() RETURNING workspace_id`, id, domainkit.ActorID(ctx), input.Version).Scan(&workspace)
		if e != nil {
			return domainkit.Change{}, procurementErr(e)
		}
		if e = procurementOwner(ctx, tx, workspace); e != nil {
			return domainkit.Change{}, e
		}
		return procurementChange("cancelled", "rfq", id, 200, map[string]any{"state": "CANCELLED", "version": input.Version + 1}), s.rfqEvent(ctx, tx, id, "CANCELLED", input.Version+1)
	})
}
