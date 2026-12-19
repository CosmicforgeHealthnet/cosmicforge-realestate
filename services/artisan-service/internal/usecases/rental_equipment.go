package usecases

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func rentalConflict() error {
	return apperrors.Conflict("RENTAL_CHANGED", "Review availability, inspection, payment and accepted terms before continuing.")
}
func rentalMissing() error {
	return apperrors.NotFound("RENTAL_NOT_FOUND", "No matching equipment or rental.")
}
func rentalError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return rentalMissing()
	}
	return err
}

func (s *svc) registerEquipment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		domainkit.EquipmentRates
		Product  ids.ID `json:"product_id"`
		Revision int64  `json:"product_version"`
		Depot    ids.ID `json:"warehouse_id"`
		Serial   string `json:"serial"`
	}
	var checks saleChecks
	q := domainkit.CommerceQuote{}
	pre := func(ctx context.Context) error {
		in.Serial = strings.ToUpper(strings.TrimSpace(in.Serial))
		if in.Product.ValidateV7() != nil || in.Depot.ValidateV7() != nil || in.Revision < 1 || in.Currency != "NGN" || in.Deposit < 0 || in.Deposit > 9000000000000000 || in.Rate < 1 || in.Minimum < 1 || in.Maximum < in.Minimum || in.Maximum > 8784 || in.Rate > 9000000000000000/int64(in.Maximum) || len(in.Serial) < 2 || len(in.Serial) > 100 || !jobText(in.Collection) || in.DeliveryTerms != "" && !jobText(in.DeliveryTerms) || rentalEnd(s.rt.Now(), in.Unit, 1).IsZero() {
			return apperrors.InvalidRequest("Specify a serial, warehouse, product revision, NGN rate, term, deposit and collection terms.")
		}
		q.Lines = []domainkit.QuotedLine{{CommerceLine: domainkit.CommerceLine{Product: in.Product}}}
		q.Expires = s.rt.Now().Add(time.Hour)
		var err error
		checks, err = s.verifySale(ctx, q)
		return err
	}
	s.rt.CommandWithPre(w, r, "equipment.register", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := checks.lockNewSale(ctx, tx, q); e != nil {
			return domainkit.Change{}, e
		}
		if !checks.validUntil.After(s.rt.Now()) {
			return domainkit.Change{}, staleSale()
		}
		id := ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_equipment(id,workspace_id,product_id,product_version,warehouse_id,serial,operator_required,terms)
 SELECT $1,p.workspace_id,p.id,p.version,d.id,$2,
 (n.key LIKE '%/heavy-construction-machinery/%' OR n.key LIKE '%/scaffolding-access-lifting/%' OR coalesce(v.payload->'attributes'->>'operator_required','true')<>'false'),$3
 FROM vendor_products p JOIN vendor_product_versions v ON v.product_id=p.id AND v.version=p.version
 JOIN provider_taxonomy_nodes n ON n.id=p.category_type_id
 JOIN vendor_warehouses d ON d.id=$4 AND d.workspace_id=p.workspace_id AND d.region=v.payload->>'region'
 JOIN provider_workspace_memberships m ON m.workspace_id=p.workspace_id AND m.account_id=$5 AND m.membership='OWNER'
 JOIN provider_publication_policies pp ON pp.id=$6
 WHERE p.id=$7 AND p.version=$8 AND v.payload->'listing_modes' ? 'RENTAL' AND pp.policy->'listing_modes' ? 'RENTAL'
 AND pp.policy->>'retired'='false' AND v.payload->>'currency'='NGN' AND d.closed_at IS NULL FOR SHARE OF d
 ON CONFLICT DO NOTHING`, id, in.Serial, in.EquipmentRates, in.Depot, domainkit.ActorID(ctx), checks.scopes[0].Policy, in.Product, in.Revision)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, rentalConflict()
		}
		return s.equipmentEvent(ctx, tx, id, "register", "UNINSPECTED", 1, 201)
	})
}

func (s *svc) equipmentEvent(ctx context.Context, tx pgx.Tx, id ids.ID, action, state string, version int64, status int) (domainkit.Change, error) {
	b := map[string]any{"id": id, "version": version, "state": state}
	err := s.emit(ctx, tx, "artisan.equipment.condition_changed.v1", "equipment", id, b)
	return domainkit.Change{Body: b, Status: status, Audit: &audit.Event{Action: "equipment." + action, TargetType: "equipment", TargetID: id}}, err
}

const equipmentOwner = ` FROM vendor_equipment e JOIN provider_workspace_memberships m ON m.workspace_id=e.workspace_id AND m.membership='OWNER' AND m.account_id=$1 `

func (s *svc) listEquipment(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT e.id,to_jsonb(e)||jsonb_build_object('logs',coalesce((SELECT jsonb_agg(to_jsonb(l) ORDER BY l.version DESC)
 FROM vendor_equipment_logs l WHERE l.equipment_id=e.id),'[]'::jsonb))`+equipmentOwner+` WHERE ($2::uuid IS NULL OR e.id<$2) ORDER BY e.id DESC LIMIT 51`)
}

func (s *svc) inspectEquipment(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in struct {
			Version int64     `json:"version"`
			Detail  string    `json:"detail"`
			Media   *ids.ID   `json:"media_id"`
			Safe    *bool     `json:"safe"`
			Start   time.Time `json:"starts_at"`
			End     time.Time `json:"ends_at"`
		}
		pre := func(ctx context.Context) error {
			if !jobText(in.Detail) || action == "maintenance" && (in.Start.IsZero() || !in.Start.Before(in.End) || !in.End.After(s.rt.Now())) || action == "inspections" && (in.Safe == nil || in.Media == nil || *in.Safe && !in.End.After(s.rt.Now())) {
				return apperrors.InvalidRequest("Record an inspection with evidence and expiry or a maintenance interval.")
			}
			var workspace ids.ID
			e := s.rt.Pool.QueryRow(ctx, "SELECT e.workspace_id"+equipmentOwner+" WHERE e.id=$2", domainkit.ActorID(ctx), id).Scan(&workspace)
			if e != nil {
				return rentalError(e)
			}
			if in.Media != nil {
				return s.validateProductMedia(ctx, productDraft{Workspace: workspace, MediaIDs: []ids.ID{*in.Media}})
			}
			return nil
		}
		s.rt.CommandWithPre(w, r, "equipment."+action, &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			actor := domainkit.ActorID(ctx)
			var state string
			var until *time.Time
			e := tx.QueryRow(ctx, "SELECT e.state,e.inspection_until"+equipmentOwner+" WHERE e.id=$2 AND e.version=$3 FOR UPDATE OF e FOR SHARE OF m", actor, id, in.Version).Scan(&state, &until)
			if e != nil {
				return domainkit.Change{}, rentalError(e)
			}
			if state == "OUT" || state == "RETURNED" {
				return domainkit.Change{}, rentalConflict()
			}
			var start *time.Time
			if action == "maintenance" {
				start = &in.Start
				var busy bool
				e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM vendor_rentals WHERE equipment_id=$1 AND (state IN ('PAYMENT_PENDING','CONFIRMED') OR (state='HELD' AND expires_at>clock_timestamp())) AND starts_at<$3 AND ends_at>$2)`, id, in.Start, in.End).Scan(&busy)
				if e != nil {
					return domainkit.Change{}, e
				}
				if busy {
					return domainkit.Change{}, rentalConflict()
				}
				if !in.Start.After(s.rt.Now()) {
					state = "MAINTENANCE"
					until = nil
				}
			} else {
				state = "UNSAFE"
				until = nil
				if *in.Safe {
					var inService bool
					e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM vendor_equipment_logs l WHERE l.equipment_id=$1 AND l.action='maintenance' AND l.starts_at<=now() AND l.ends_at>now())`, id).Scan(&inService)
					if e != nil {
						return domainkit.Change{}, e
					}
					if inService {
						return domainkit.Change{}, rentalConflict()
					}
					state = "SAFE"
					until = &in.End
				}
			}
			tag, e := tx.Exec(ctx, `INSERT INTO vendor_equipment_logs(id,equipment_id,version,action,detail,media_id,actor_id,starts_at,ends_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT DO NOTHING`, ids.New(), id, in.Version+1, action, in.Detail, in.Media, actor, start, in.End)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, rentalConflict()
			}
			if _, e = tx.Exec(ctx, "UPDATE vendor_equipment SET state=$2,version=version+1,inspection_until=$3 WHERE id=$1", id, state, until); e != nil {
				return domainkit.Change{}, e
			}
			return s.equipmentEvent(ctx, tx, id, action, state, in.Version+1, 200)
		})
	}
}
