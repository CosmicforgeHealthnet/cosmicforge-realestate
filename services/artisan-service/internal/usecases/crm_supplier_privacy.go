package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/jackc/pgx/v5"
)

func supplierDetails(label, reference string, until *time.Time, now time.Time) bool {
	return len(label) >= 2 && len(label) <= 160 && len(reference) >= 2 && len(reference) <= 100 &&
		strings.IndexFunc(label+reference, unicode.IsControl) < 0 && (until == nil || until.After(now))
}
func (s *svc) supplierChanged(ctx context.Context, tx pgx.Tx, id ids.ID, version int64, action string, status int) (domainkit.Change, error) {
	state := "ACTIVE"
	if action == "erased" {
		state = "ERASED"
	}
	e := s.emit(ctx, tx, "artisan.supplier.changed.v1", "supplier_profile", id, map[string]any{"id": id, "version": version, "state": state})
	return procurementChange("supplier_"+action, "supplier_profile", id, status, map[string]any{"kind": "DIRECT", "version": version, "state": state}), e
}
func (s *svc) supplierPrivacy(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var in struct {
			Version   int64      `json:"version"`
			Label     string     `json:"label"`
			Reference string     `json:"reference"`
			Until     *time.Time `json:"retain_until"`
		}
		s.rt.Command(w, r, "supplier."+action+"."+id.String(), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			var ws ids.ID
			var version int64
			var current bool
			actor := domainkit.ActorID(ctx)
			err := tx.QueryRow(ctx, `SELECT p.workspace_id,p.version,(p.retain_until IS NULL OR p.retain_until>clock_timestamp()) FROM vendor_supplier_profiles p JOIN provider_workspaces w ON w.id=p.workspace_id
 WHERE p.id=$1 AND w.created_by=$2 AND p.erased_at IS NULL FOR UPDATE OF p`, id, actor).Scan(&ws, &version, &current)
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, crmMissing()
			}
			if err != nil {
				return domainkit.Change{}, err
			}
			if err = crmOwner(ctx, tx, ws, vendorRole, action == "erase"); err != nil {
				return domainkit.Change{}, err
			}
			if in.Version != version || (!current && action != "erase") {
				return domainkit.Change{}, crmConflict()
			}
			if action != "correct" && (in.Label != "" || in.Reference != "" || in.Until != nil) {
				return domainkit.Change{}, crmInvalid()
			}
			switch action {
			case "export":
				principal, _ := serviceauth.PrincipalFrom(ctx)
				token := ids.New()
				var expires time.Time
				err = tx.QueryRow(ctx, `INSERT INTO vendor_supplier_exports(id,supplier_id,version,requested_by,session_id,valid_until)
 SELECT $1,id,version,$3,$4,least(retain_until,clock_timestamp()+interval '10 minutes') FROM vendor_supplier_profiles
 WHERE id=$2 AND (retain_until IS NULL OR retain_until>clock_timestamp()) RETURNING valid_until`, token, id, actor, principal.Delegation.ActorSessionID).Scan(&expires)
				return domainkit.Change{Status: 201, Body: map[string]any{"export_id": token, "valid_until": expires}, Audit: &audit.Event{Action: "crm.supplier_export_requested", TargetType: "supplier_profile", TargetID: id}}, crmError(err)
			case "erase":
				return s.scrubSupplier(ctx, tx, id, version)
			case "correct":
				in.Label = strings.TrimSpace(in.Label)
				in.Reference = strings.ToUpper(strings.TrimSpace(in.Reference))
				if !supplierDetails(in.Label, in.Reference, in.Until, s.rt.Now()) {
					return domainkit.Change{}, crmInvalid()
				}
				err = tx.QueryRow(ctx, `UPDATE vendor_supplier_profiles SET label=$2,reference=$3,version=version+1,retain_until=coalesce($4,retain_until)
 WHERE id=$1 AND preservation_ref IS NULL AND (retain_until IS NULL OR retain_until>clock_timestamp()) AND ($4::timestamptz IS NULL OR $4::timestamptz>clock_timestamp()) RETURNING version`, id, in.Label, in.Reference, in.Until).Scan(&version)
				if err != nil {
					return domainkit.Change{}, crmError(err)
				}
				if _, err = tx.Exec(ctx, "DELETE FROM vendor_supplier_exports WHERE supplier_id=$1", id); err != nil {
					return domainkit.Change{}, err
				}
				return s.supplierChanged(ctx, tx, id, version, "corrected", 200)
			}
			return domainkit.Change{}, crmInvalid()
		})
	}
}

func (s *svc) supplierExport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	token, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var raw json.RawMessage
	e = database.WithTx(r.Context(), s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		principal, _ := serviceauth.PrincipalFrom(ctx)
		var id, ws ids.ID
		e := tx.QueryRow(ctx, `SELECT p.id,p.workspace_id,jsonb_build_object('id',p.id,'kind','DIRECT','purpose','PROCUREMENT','label',p.label,
 'reference',p.reference,'version',p.version,'retain_until',p.retain_until,'created_at',p.created_at)
 FROM vendor_supplier_exports x JOIN vendor_supplier_profiles p ON p.id=x.supplier_id AND p.version=x.version
 WHERE x.id=$1 AND x.requested_by=$2 AND x.session_id=$3 AND x.valid_until>clock_timestamp()
 AND p.erased_at IS NULL AND (p.retain_until IS NULL OR p.retain_until>clock_timestamp()) FOR SHARE OF p,x`, token, domainkit.ActorID(ctx), principal.Delegation.ActorSessionID).Scan(&id, &ws, &raw)
		if errors.Is(e, pgx.ErrNoRows) {
			return crmMissing()
		}
		if e != nil {
			return e
		}
		if e = crmOwner(ctx, tx, ws, vendorRole, false); e != nil {
			return e
		}
		_, e = s.rt.Audit.Record(ctx, tx, audit.Event{Action: "crm.supplier_export_read", TargetType: "supplier_profile", TargetID: id})
		return e
	})
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Content-Disposition", "attachment; filename=supplier.json")
	domainkit.Data(w, http.StatusOK, raw)
}

const supplierCanErase = `p.erased_at IS NULL AND p.preservation_ref IS NULL AND NOT EXISTS(
 SELECT FROM vendor_supplier_bids b JOIN vendor_purchase_orders o ON o.bid_id=b.id WHERE b.supplier_id=p.id
 AND (o.state NOT IN ('CANCELLED','MATCHED') OR EXISTS(SELECT FROM vendor_supplier_disputes d WHERE d.order_id=o.id AND d.resolved_at IS NULL)))`

// Preserve the non-identifying key used by price, delivery, dispute and
// invoice records. Those independent obligations have their own lifecycle.
func (s *svc) scrubSupplier(ctx context.Context, tx pgx.Tx, id ids.ID, version int64) (domainkit.Change, error) {
	tag, e := tx.Exec(ctx, `UPDATE vendor_supplier_profiles p SET label=NULL,reference=NULL,erased_at=clock_timestamp(),version=version+1 WHERE id=$1 AND version=$2 AND `+supplierCanErase, id, version)
	if e != nil {
		return domainkit.Change{}, e
	}
	if tag.RowsAffected() != 1 {
		return domainkit.Change{}, apperrors.Conflict("PRESERVATION_REQUIRED", "An active order, dispute or preservation hold prevents erasure.")
	}
	if _, e = tx.Exec(ctx, "DELETE FROM vendor_supplier_exports WHERE supplier_id=$1", id); e != nil {
		return domainkit.Change{}, e
	}
	return s.supplierChanged(ctx, tx, id, version+1, "erased", 200)
}
func (s *svc) expireSuppliers(ctx context.Context, tx pgx.Tx) error {
	rows, e := tx.Query(ctx, `SELECT p.id,p.version FROM vendor_supplier_profiles p WHERE p.retain_until<=now() AND `+supplierCanErase+" ORDER BY p.retain_until,p.id LIMIT 100 FOR UPDATE SKIP LOCKED")
	if e != nil {
		return e
	}
	type ref struct {
		ID      ids.ID
		Version int64
	}
	items, e := pgx.CollectRows(rows, pgx.RowToStructByPos[ref])
	if e != nil {
		return e
	}
	for _, item := range items {
		change, err := s.scrubSupplier(ctx, tx, item.ID, item.Version)
		if err != nil {
			return err
		}
		if err = s.rt.Commit(ctx, tx, change); err != nil {
			return err
		}
	}
	_, e = tx.Exec(ctx, "DELETE FROM vendor_supplier_exports WHERE id IN (SELECT id FROM vendor_supplier_exports WHERE valid_until<=now() ORDER BY valid_until LIMIT 500 FOR UPDATE SKIP LOCKED)")
	return e
}
