package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

type offeringDraft struct {
	Safety []ids.ID `json:"safety_document_refs,omitempty"`
	domainkit.ServiceTerms
	Workspace  ids.ID                     `json:"workspace_id"`
	Attributes map[string]json.RawMessage `json:"attributes"`
}
type offering struct {
	offeringDraft
	ID      ids.ID `json:"id"`
	Version int64  `json:"version"`
	State   string `json:"state"`
}

func changedService() error {
	return apperrors.Conflict("SERVICE_CHANGED", "Refresh the service and check its version and publication status.")
}
func missingService() error { return apperrors.NotFound("SERVICE_NOT_FOUND", "Service not found.") }
func (d offeringDraft) validate() (catalogue.Node, error) {
	seed, e := catalogue.Open()
	if e != nil {
		return catalogue.Node{}, e
	}
	n, e := taxonomyNode(seed, d.Type.String(), Role)
	if e != nil {
		return n, e
	}
	if n.Level != "SERVICE_TYPE" || len(strings.Split(n.Key, "/")) != 5 {
		return n, apperrors.InvalidRequest("Choose a canonical trade service.")
	}
	if e = n.ValidateAttributes(Role, d.Schema, d.Attributes); e != nil {
		return n, apperrors.Unprocessable("INVALID_SERVICE_ATTRIBUTES", e.Error())
	}
	for _, v := range []string{d.Scope, d.Exclusions, d.Materials, d.Conditions, d.Warranty} {
		if len(strings.TrimSpace(v)) < 2 || len(v) > 2000 {
			return n, apperrors.InvalidRequest("Describe the scope, exclusions, materials, warranty and booking conditions.")
		}
	}
	if len(d.Areas) == 0 || len(d.Areas) > 30 || d.Capacity < 1 || d.Capacity > 1000 {
		return n, apperrors.InvalidRequest("Choose coverage and concurrent job capacity.")
	}
	for i, v := range d.Areas {
		if !regionRE.MatchString(v) || slices.Contains(d.Areas[:i], v) {
			return n, apperrors.InvalidRequest("Choose distinct service regions.")
		}
	}
	var days int
	if raw, ok := d.Attributes["warranty_days"]; ok && (json.Unmarshal(raw, &days) != nil || days > 36500) {
		return n, apperrors.InvalidRequest("Specify up to 36500 days of coverage.")
	}
	var model, unit string
	var emergency, recurring, assessment bool
	var duration, crew int
	for k, out := range map[string]any{"pricing_model": &model, "scope_unit": &unit, "duration_minutes": &duration, "crew_size": &crew, "emergency_available": &emergency, "recurring_available": &recurring, "assessment_required": &assessment} {
		if b, ok := d.Attributes[k]; ok && json.Unmarshal(b, out) != nil {
			return n, apperrors.InvalidRequest("Check the service attributes.")
		}
	}
	if raw, ok := d.Attributes["headcount"]; ok {
		var headcount int
		if json.Unmarshal(raw, &headcount) != nil || headcount < 1 || headcount > 1000 || crew != 0 && crew != headcount {
			return n, apperrors.InvalidRequest("Use the same positive headcount and crew size.")
		}
		crew = headcount
	}
	if (d.Mode == "BOOKING" || d.Mode == "RECURRING") && crew > 20 {
		return n, apperrors.InvalidRequest("Book at most 20 workers per field team.")
	}
	if model != d.Model || d.Currency != "NGN" || d.Rate < 0 || d.Rate > 9000000000000000 || (d.Model == "QUOTE_ONLY") != (d.Rate == 0) ||
		(d.Model == "PER_UNIT" || d.Model == "PER_AREA") && strings.TrimSpace(unit) == "" || duration > 10080 || crew > 1000 {
		return n, apperrors.InvalidRequest("Choose a matching price model and rate. Quote-only services have no price. Unit rates need a unit.")
	}
	if !slices.Contains([]string{"BOOKING", "QUOTE", "ASSESSMENT", "EMERGENCY", "RECURRING", "WORK_PACKAGE"}, d.Mode) ||
		(d.Model == "QUOTE_ONLY" && d.Mode != "QUOTE") || d.Mode == "BOOKING" && (assessment || duration == 0 || model == "ASSESSMENT") ||
		d.Mode == "EMERGENCY" && !emergency || d.Mode == "RECURRING" && !recurring {
		return n, apperrors.InvalidRequest("Match the booking mode to the service duration and requirements.")
	}
	return n, nil
}

const ownOffering = `SELECT s.id,s.version,s.state,v.payload FROM artisan_services s
 JOIN artisan_service_versions v ON v.service_id=s.id AND v.version=s.version
 JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id WHERE m.account_id=$1 AND m.membership='OWNER'`

func scanOffering(row pgx.Row) (offering, error) {
	var o offering
	err := row.Scan(&o.ID, &o.Version, &o.State, &o.offeringDraft)
	if errors.Is(err, pgx.ErrNoRows) {
		return o, missingService()
	}
	return o, err
}

func (s *svc) readOfferings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor := domainkit.ActorID(ctx)
	if chi.URLParam(r, "id") != "" {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		o, e := scanOffering(s.rt.Pool.QueryRow(ctx, ownOffering+" AND s.id=$2", actor, id))
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/schema") {
			seed, e := catalogue.Open()
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			n, e := taxonomyNode(seed, o.Type.String(), Role)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			// A later catalogue update must never replace a saved listing's form.
			e = s.rt.Pool.QueryRow(ctx, `SELECT schema_version,schema_snapshot FROM artisan_service_versions WHERE service_id=$1 AND version=$2`, o.ID, o.Version).Scan(&n.SchemaVersion, &n.Attributes)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			domainkit.Data(w, 200, n)
			return
		}
		domainkit.Data(w, 200, o)
		return
	}
	workspace, e := ids.ParseV7(r.URL.Query().Get("workspace_id"))
	if e != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace."))
		return
	}
	query := ownOffering + " AND s.workspace_id=$2"
	if manpowerPath(r) {
		query += " AND " + manpowerListing
	}
	rows, e := s.rt.Pool.Query(ctx, query+" ORDER BY s.updated_at DESC,s.id LIMIT 100", actor, workspace)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	list, e := pgx.CollectRows(rows, func(row pgx.CollectableRow) (offering, error) { return scanOffering(row) })
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, 200, map[string]any{"items": list})
}

func (s *svc) saveOffering(w http.ResponseWriter, r *http.Request) {
	var in struct {
		offeringDraft
		Expected int64 `json:"expected_version"`
	}
	id := ids.New()
	create := r.Method == "POST"
	if !create {
		var e error
		id, e = pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
	}
	var n catalogue.Node
	pre := func(ctx context.Context) error {
		var e error
		n, e = in.validate()
		if e != nil {
			return e
		}
		if manpowerPath(r) && !workforceOffer(in.offeringDraft) {
			return apperrors.InvalidRequest("Specify a workforce headcount of 1 to 20.")
		}
		return s.checkServiceFiles(ctx, in.offeringDraft)
	}
	s.rt.CommandWithPre(w, r, "service.save", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		category := strings.Join(strings.Split(n.Key, "/")[:3], "/")
		var member ids.ID
		e := tx.QueryRow(ctx, `SELECT m.account_id FROM provider_workspace_memberships m JOIN provider_onboarding_flows f ON f.workspace_id=m.workspace_id AND f.account_id=m.account_id
 JOIN provider_role_applications a ON a.flow_id=f.id WHERE m.account_id=$1 AND m.workspace_id=$2 AND m.membership='OWNER'
 AND a.role='ARTISAN' AND a.state='EVIDENCE_REQUIRED' AND a.details->'categories' ? $3 FOR SHARE OF m,a`, actor, in.Workspace, category).Scan(&member)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.PermissionDenied("Submit an Artisan application for this trade first.")
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		status := 200
		if create {
			if in.Expected != 0 {
				return domainkit.Change{}, changedService()
			}
			status = 201
			_, e = tx.Exec(ctx, `INSERT INTO artisan_services(id,workspace_id,service_type_id,version,state) VALUES($1,$2,$3,1,'DRAFT')`, id, in.Workspace, in.Type)
		} else {
			tag, err := tx.Exec(ctx, `UPDATE artisan_services SET version=version+1,state='DRAFT',updated_at=now() WHERE id=$1 AND workspace_id=$2 AND service_type_id=$3 AND version=$4 AND state IN ('DRAFT','PAUSED','REJECTED')`, id, in.Workspace, in.Type, in.Expected)
			if err != nil {
				return domainkit.Change{}, err
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, changedService()
			}
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		o := offering{in.offeringDraft, id, in.Expected + 1, "DRAFT"}
		_, e = tx.Exec(ctx, `INSERT INTO artisan_service_versions(service_id,version,schema_version,schema_snapshot,payload,created_by) VALUES($1,$2,$3,$4,$5,$6)`, id, o.Version, in.Schema, n.Attributes, in.offeringDraft, actor)
		return domainkit.Change{Status: status, Body: o, Audit: &audit.Event{Action: "service.saved", TargetType: "service", TargetID: id}}, e
	})
}

func (s *svc) checkServiceFiles(ctx context.Context, d offeringDraft) error {
	files := map[string]json.RawMessage{}
	for _, k := range []string{"qualification_refs", "insurance_refs"} {
		if b, ok := d.Attributes[k]; ok {
			files[k] = b
		}
	}
	if len(d.Safety) > 0 {
		files["service_safety_refs"], _ = json.Marshal(d.Safety)
	}
	if len(files) == 0 {
		return nil
	}
	return s.validateProductMedia(ctx, productDraft{Workspace: d.Workspace, Attributes: files})
}
