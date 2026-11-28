package catalogue

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func pgxTx(ctx context.Context, m *Module, fn func(ctx context.Context, tx pgx.Tx) error) error {
	return database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, fn)
}

var (
	regionRE = regexp.MustCompile(`^[A-Z]{2}(-[A-Z0-9]{1,3})?$`)
	keyRE    = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,63}$`)
)

// ---- service areas ----

// Area is a service area.
type Area struct {
	ID         ids.ID `json:"id"`
	RegionCode string `json:"region_code"`
	City       string `json:"city"`
	Active     bool   `json:"active"`
	Version    int64  `json:"version"`
}

func (m *Module) listAreas(w http.ResponseWriter, r *http.Request) {
	firm, err := firmQuery(r)
	var o owner
	if err == nil {
		o, err = m.resolve(r.Context(), m.rt.Pool, firm)
	}
	var p Profile
	if err == nil {
		p, err = m.profileOf(r.Context(), m.rt.Pool, o, false)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list(w, r, m, `SELECT id,region_code,city,active,version FROM profile_service_areas WHERE profile_id=$1 ORDER BY region_code,city`, func(rows pgx.Rows) (Area, error) {
		var a Area
		return a, rows.Scan(&a.ID, &a.RegionCode, &a.City, &a.Active, &a.Version)
	}, p.ID)
}

type areaInput struct {
	FirmID     *ids.ID `json:"firm_id,omitempty"`
	RegionCode string  `json:"region_code" schema:"required,pattern=^[A-Z]{2}(-[A-Z0-9]{1,3})?$"`
	City       string  `json:"city" schema:"max=120"`
}

func (m *Module) createArea(w http.ResponseWriter, r *http.Request) {
	var in areaInput
	m.rt.Command(w, r, "catalogue.area.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		o, err := m.resolve(ctx, tx, in.FirmID)
		if err == nil {
			err = o.edit()
		}
		var p Profile
		if err == nil {
			p, err = m.profileOf(ctx, tx, o, false)
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		a := Area{ID: ids.New(), RegionCode: in.RegionCode, City: strings.TrimSpace(in.City), Active: true, Version: 1}
		if !regionRE.MatchString(a.RegionCode) || len(a.City) > 120 {
			return domainkit.Change{}, apperrors.InvalidRequest("An ISO 3166-2 region_code (e.g. NG-LA) is required.")
		}
		if _, err = tx.Exec(ctx, `INSERT INTO profile_service_areas(id,profile_id,region_code,city) VALUES($1,$2,$3,$4)`, a.ID, p.ID, a.RegionCode, a.City); err != nil {
			if database.IsUniqueViolation(err, "") {
				return domainkit.Change{}, apperrors.Conflict("AREA_EXISTS", "That service area already exists.")
			}
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: a, Audit: &audit.Event{Action: "profile.area_added", TargetType: "manager_profile", TargetID: p.ID, Metadata: map[string]any{"region_code": a.RegionCode}}}, nil
	})
}

type areaPatch struct {
	Active  bool  `json:"active"`
	Version int64 `json:"version" schema:"required"`
}

func (m *Module) patchArea(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "area_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in areaPatch
	m.rt.Command(w, r, "catalogue.area.update", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var profile ids.ID
		var a Area
		err := tx.QueryRow(ctx, `SELECT profile_id,id,region_code,city,active,version FROM profile_service_areas WHERE id=$1 FOR UPDATE`, id).Scan(&profile, &a.ID, &a.RegionCode, &a.City, &a.Active, &a.Version)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("AREA_NOT_FOUND", "Service area not found.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		o, err := m.ownerOfProfile(ctx, tx, profile)
		if err == nil {
			err = o.edit()
		}
		if err != nil {
			return domainkit.Change{}, apperrors.NotFound("AREA_NOT_FOUND", "Service area not found.")
		}
		if a.Version != in.Version {
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The service area has changed; reload and retry.")
		}
		if err = tx.QueryRow(ctx, `UPDATE profile_service_areas SET active=$2,version=version+1,updated_at=now() WHERE id=$1 RETURNING active,version`, id, in.Active).Scan(&a.Active, &a.Version); err != nil {
			if database.IsUniqueViolation(err, "") {
				return domainkit.Change{}, apperrors.Conflict("AREA_EXISTS", "An identical active service area exists.")
			}
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: a, Audit: &audit.Event{Action: "profile.area_updated", TargetType: "manager_profile", TargetID: profile, Changes: map[string]any{"active": a.Active}}}, nil
	})
}

// ---- packages ----

// PackageVersion is one version of a package.
type PackageVersion struct {
	ID               ids.ID     `json:"id"`
	Number           int        `json:"number"`
	Name             string     `json:"name"`
	Description      string     `json:"description"`
	ServiceCode      string     `json:"service_code"`
	PropertyCategory string     `json:"property_category"`
	Inclusions       []string   `json:"inclusions"`
	Exclusions       []string   `json:"exclusions"`
	Terms            string     `json:"terms"`
	State            string     `json:"state"`
	PublishedAt      *time.Time `json:"published_at"`
}

// Package is a service package.
type Package struct {
	ID       ids.ID           `json:"id"`
	Key      string           `json:"key"`
	State    string           `json:"state"`
	Version  int64            `json:"version"`
	Current  *PackageVersion  `json:"current_version,omitempty"`
	Versions []PackageVersion `json:"versions,omitempty"`
}

const pvCols = `id,number,name,description,service_code,property_category,inclusions,exclusions,terms,state,published_at`

func scanPV(row pgx.Row) (PackageVersion, error) {
	var v PackageVersion
	err := row.Scan(&v.ID, &v.Number, &v.Name, &v.Description, &v.ServiceCode, &v.PropertyCategory, &v.Inclusions, &v.Exclusions, &v.Terms, &v.State, &v.PublishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, apperrors.NotFound("PACKAGE_VERSION_NOT_FOUND", "Package version not found.")
	}
	return v, err
}

func (m *Module) listPackages(w http.ResponseWriter, r *http.Request) {
	firm, err := firmQuery(r)
	var o owner
	if err == nil {
		o, err = m.resolve(r.Context(), m.rt.Pool, firm)
	}
	var p Profile
	if err == nil {
		p, err = m.profileOf(r.Context(), m.rt.Pool, o, false)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list(w, r, m, `SELECT k.id,k.key,k.state,k.version,`+prefixed("v", pvCols)+` FROM service_packages k JOIN package_versions v ON v.id=k.current_version_id WHERE k.profile_id=$1 ORDER BY k.created_at`,
		func(rows pgx.Rows) (Package, error) {
			var k Package
			var v PackageVersion
			err := rows.Scan(&k.ID, &k.Key, &k.State, &k.Version, &v.ID, &v.Number, &v.Name, &v.Description, &v.ServiceCode, &v.PropertyCategory, &v.Inclusions, &v.Exclusions, &v.Terms, &v.State, &v.PublishedAt)
			k.Current = &v
			return k, err
		}, p.ID)
}

func prefixed(alias, cols string) string {
	parts := strings.Split(cols, ",")
	for i, c := range parts {
		parts[i] = alias + "." + c
	}
	return strings.Join(parts, ",")
}

type versionDraftInput struct {
	Name             *string  `json:"name,omitempty" schema:"min=2,max=120"`
	Description      *string  `json:"description,omitempty" schema:"max=4000"`
	ServiceCode      *string  `json:"service_code,omitempty" schema:"enum=LONG_LET_MANAGEMENT|SHORT_LET_MANAGEMENT|COMMERCIAL_MANAGEMENT|LAND_MANAGEMENT|HOSPITALITY_OPERATIONS|INSPECTION"`
	PropertyCategory *string  `json:"property_category,omitempty" schema:"enum=RESIDENTIAL|COMMERCIAL|LAND|HOSPITALITY|MIXED"`
	Inclusions       []string `json:"inclusions,omitempty" schema:"maxItems=50"`
	Exclusions       []string `json:"exclusions,omitempty" schema:"maxItems=50"`
	Terms            *string  `json:"terms,omitempty" schema:"max=8000"`
}

type packageInput struct {
	FirmID *ids.ID `json:"firm_id,omitempty"`
	Key    string  `json:"key" schema:"required,pattern=^[A-Z][A-Z0-9_]{1,63}$"`
	versionDraftInput
}

func applyDraft(v *PackageVersion, in versionDraftInput) error {
	if in.Name != nil {
		v.Name = strings.TrimSpace(*in.Name)
	}
	if in.Description != nil {
		v.Description = strings.TrimSpace(*in.Description)
	}
	if in.ServiceCode != nil {
		v.ServiceCode = *in.ServiceCode
	}
	if in.PropertyCategory != nil {
		v.PropertyCategory = *in.PropertyCategory
	}
	if in.Terms != nil {
		v.Terms = strings.TrimSpace(*in.Terms)
	}
	clean := func(in []string) []string {
		out := []string{}
		for _, s := range in {
			if s = strings.TrimSpace(s); s != "" && len(s) <= 200 {
				out = append(out, s)
			}
		}
		return out
	}
	if in.Inclusions != nil {
		v.Inclusions = clean(in.Inclusions)
	}
	if in.Exclusions != nil {
		v.Exclusions = clean(in.Exclusions)
	}
	if len(v.Name) < 2 || len(v.Name) > 120 || len(v.Description) > 4000 || len(v.Terms) > 8000 || len(v.Inclusions) > 50 || len(v.Exclusions) > 50 ||
		!slices.Contains(firms.ServiceCodes, v.ServiceCode) || !slices.Contains(firms.PropertyCategories, v.PropertyCategory) {
		return apperrors.InvalidRequest("name (2-120), service_code, property_category and bounded description/terms/inclusions/exclusions are required.")
	}
	return nil
}

func (m *Module) createPackage(w http.ResponseWriter, r *http.Request) {
	var in packageInput
	m.rt.Command(w, r, "catalogue.package.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		o, err := m.resolve(ctx, tx, in.FirmID)
		if err == nil {
			err = o.edit()
		}
		var p Profile
		if err == nil {
			p, err = m.profileOf(ctx, tx, o, false)
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if !keyRE.MatchString(in.Key) {
			return domainkit.Change{}, apperrors.InvalidRequest("key must look like LONG_LET_STANDARD.")
		}
		v := PackageVersion{ID: ids.New(), Number: 1, State: "DRAFT", Inclusions: []string{}, Exclusions: []string{}}
		if err = applyDraft(&v, in.versionDraftInput); err != nil {
			return domainkit.Change{}, err
		}
		k := Package{ID: ids.New(), Key: in.Key, State: "DRAFT", Version: 1}
		if _, err = tx.Exec(ctx, `INSERT INTO service_packages(id,profile_id,key) VALUES($1,$2,$3)`, k.ID, p.ID, k.Key); err != nil {
			if database.IsUniqueViolation(err, "") {
				return domainkit.Change{}, apperrors.Conflict("PACKAGE_EXISTS", "A package with this key exists.")
			}
			return domainkit.Change{}, err
		}
		if err = m.insertPV(ctx, tx, k.ID, v); err != nil {
			return domainkit.Change{}, err
		}
		k.Current = &v
		return domainkit.Change{Status: http.StatusCreated, Body: k, Audit: &audit.Event{Action: "package.created", TargetType: "service_package", TargetID: k.ID, Metadata: map[string]any{"key": k.Key}}}, nil
	})
}

func (m *Module) insertPV(ctx context.Context, tx pgx.Tx, pkg ids.ID, v PackageVersion) error {
	if _, err := tx.Exec(ctx, `INSERT INTO package_versions(id,package_id,number,name,description,service_code,property_category,inclusions,exclusions,terms,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		v.ID, pkg, v.Number, v.Name, v.Description, v.ServiceCode, v.PropertyCategory, v.Inclusions, v.Exclusions, v.Terms, domainkit.ActorID(ctx)); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE service_packages SET current_version_id=$2,version=version+1,updated_at=now() WHERE id=$1`, pkg, v.ID)
	return err
}

// pkg loads a package the actor can see, with its profile owner.
func (m *Module) pkg(ctx context.Context, q querier, id ids.ID, lock bool) (Package, ids.ID, owner, error) {
	var k Package
	var profile, current ids.ID
	sql := `SELECT id,key,state,version,profile_id,current_version_id FROM service_packages WHERE id=$1`
	if lock {
		sql += ` FOR UPDATE`
	}
	err := q.QueryRow(ctx, sql, id).Scan(&k.ID, &k.Key, &k.State, &k.Version, &profile, &current)
	if errors.Is(err, pgx.ErrNoRows) {
		return k, profile, owner{}, apperrors.NotFound("PACKAGE_NOT_FOUND", "Package not found.")
	}
	if err != nil {
		return k, profile, owner{}, err
	}
	o, err := m.ownerOfProfile(ctx, q, profile)
	if err != nil {
		return k, profile, o, apperrors.NotFound("PACKAGE_NOT_FOUND", "Package not found.")
	}
	v, err := scanPV(q.QueryRow(ctx, `SELECT `+pvCols+` FROM package_versions WHERE id=$1`, current))
	k.Current = &v
	return k, profile, o, err
}

func (m *Module) getPackage(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "package_id")
	var k Package
	if err == nil {
		k, _, _, err = m.pkg(r.Context(), m.rt.Pool, id, false)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT `+pvCols+` FROM package_versions WHERE package_id=$1 ORDER BY number`, id)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		v, err := scanPV(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		k.Versions = append(k.Versions, v)
	}
	domainkit.Data(w, http.StatusOK, k)
}

func (m *Module) patchPackage(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "package_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in versionDraftInput
	m.rt.Command(w, r, "catalogue.package.update", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		k, _, o, err := m.pkg(ctx, tx, id, true)
		if err == nil {
			err = o.edit()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		v := *k.Current
		if v.State != "DRAFT" {
			return domainkit.Change{}, apperrors.Conflict("VERSION_PUBLISHED", "Published versions are immutable; create a new version.")
		}
		if err = applyDraft(&v, in); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE package_versions SET name=$2,description=$3,service_code=$4,property_category=$5,inclusions=$6,exclusions=$7,terms=$8 WHERE id=$1`,
			v.ID, v.Name, v.Description, v.ServiceCode, v.PropertyCategory, v.Inclusions, v.Exclusions, v.Terms); err != nil {
			return domainkit.Change{}, err
		}
		k.Current = &v
		return domainkit.Change{Body: k, Audit: &audit.Event{Action: "package.draft_updated", TargetType: "service_package", TargetID: k.ID}}, nil
	})
}

func (m *Module) newPackageVersion(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "package_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in versionDraftInput
	m.rt.Command(w, r, "catalogue.package.version", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		k, _, o, err := m.pkg(ctx, tx, id, true)
		if err == nil {
			err = o.edit()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if k.State == "RETIRED" {
			return domainkit.Change{}, apperrors.Conflict("PACKAGE_RETIRED", "The package is retired.")
		}
		if k.Current.State == "DRAFT" {
			return domainkit.Change{}, apperrors.Conflict("DRAFT_EXISTS", "Edit the existing draft version instead.")
		}
		v := *k.Current
		v.ID, v.State, v.PublishedAt = ids.New(), "DRAFT", nil
		if err = tx.QueryRow(ctx, `SELECT max(number)+1 FROM package_versions WHERE package_id=$1`, id).Scan(&v.Number); err != nil {
			return domainkit.Change{}, err
		}
		if err = applyDraft(&v, in); err != nil {
			return domainkit.Change{}, err
		}
		if err = m.insertPV(ctx, tx, id, v); err != nil {
			return domainkit.Change{}, err
		}
		k.Current = &v
		return domainkit.Change{Status: http.StatusCreated, Body: k, Audit: &audit.Event{Action: "package.version_created", TargetType: "service_package", TargetID: k.ID, Metadata: map[string]any{"number": v.Number}}}, nil
	})
}

func (m *Module) publishPackage(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "package_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	m.rt.Command(w, r, "catalogue.package.publish", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		k, profile, o, err := m.pkg(ctx, tx, id, true)
		if err == nil {
			err = o.edit()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if k.State == "RETIRED" || k.Current.State != "DRAFT" {
			return domainkit.Change{}, apperrors.Conflict("INVALID_TRANSITION", "Only a draft version of a live package can be published.")
		}
		if err = m.requireVerified(ctx, tx, o); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE package_versions SET state='RETIRED' WHERE package_id=$1 AND state='PUBLISHED'`, id); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE package_versions SET state='PUBLISHED',published_at=now() WHERE id=$1`, k.Current.ID); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE service_packages SET state='PUBLISHED',version=version+1,updated_at=now() WHERE id=$1`, id); err != nil {
			return domainkit.Change{}, err
		}
		if err = m.log(ctx, tx, profile, "PACKAGE", id, &k.Current.ID, "PUBLISHED", ""); err != nil {
			return domainkit.Change{}, err
		}
		k2, _, _, err := m.pkg(ctx, tx, id, false)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: k2, Audit: &audit.Event{Action: "package.published", TargetType: "service_package", TargetID: id, Metadata: map[string]any{"package_version_id": k.Current.ID}}}, nil
	})
}

func (m *Module) retirePackage(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "package_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	m.rt.Command(w, r, "catalogue.package.retire", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		k, profile, o, err := m.pkg(ctx, tx, id, true)
		if err == nil {
			err = o.edit()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if k.State == "RETIRED" {
			return domainkit.Change{}, apperrors.Conflict("INVALID_TRANSITION", "The package is already retired.")
		}
		var evs []events.Envelope
		rows, err := tx.Query(ctx, `SELECT id FROM price_books WHERE package_id=$1 AND state<>'RETIRED'`, id)
		if err != nil {
			return domainkit.Change{}, err
		}
		var books []ids.ID
		for rows.Next() {
			var b ids.ID
			if err = rows.Scan(&b); err != nil {
				rows.Close()
				return domainkit.Change{}, err
			}
			books = append(books, b)
		}
		rows.Close()
		for _, b := range books {
			ev, err := m.retireBook(ctx, tx, profile, id, b, "PACKAGE_RETIRED")
			if err != nil {
				return domainkit.Change{}, err
			}
			evs = append(evs, ev)
		}
		if _, err = tx.Exec(ctx, `UPDATE package_versions SET state='RETIRED' WHERE package_id=$1 AND state='PUBLISHED'`, id); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE service_packages SET state='RETIRED',version=version+1,updated_at=now() WHERE id=$1`, id); err != nil {
			return domainkit.Change{}, err
		}
		if err = m.log(ctx, tx, profile, "PACKAGE", id, nil, "RETIRED", ""); err != nil {
			return domainkit.Change{}, err
		}
		k.State = "RETIRED"
		return domainkit.Change{Body: k, Events: evs, Audit: &audit.Event{Action: "package.retired", TargetType: "service_package", TargetID: id}}, nil
	})
}
