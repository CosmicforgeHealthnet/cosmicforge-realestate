// Package catalogue holds a manager's public profile, service packages and
// price books (spec §§4-7). A profile belongs to an independent manager or
// a firm. Drafts can be prepared before verification; publication requires
// a verified owner, an active service area, a published package with a
// published price book and active capacity for it, and explicit consent.
// Published versions are immutable; price changes create new versions that
// apply to new quotes only. The public directory exposes only safe fields
// from published versions of currently verified owners.
package catalogue

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

const (
	tagProfile = "01 Profile & Verification"
	tagPricing = "04 Packages & Pricing"
	tagDir     = "03 Directory"
)

// Module is the catalogue bounded context.
type Module struct{ rt *domainkit.Runtime }

// New builds the module.
func New(rt *domainkit.Runtime) *Module { return &Module{rt: rt} }

// Routes declares the module's HTTP operations.
func (m *Module) Routes() []api.Route {
	a := func(tag, method, path string, status int, req any, h http.HandlerFunc, summary string, q ...api.Param) api.Route {
		return api.Route{Method: method, Path: path, Audience: api.Actor, Tag: tag, Status: status, Req: req, Handler: h, Summary: summary, Query: q}
	}
	pub := func(path string, h http.HandlerFunc, summary string, q ...api.Param) api.Route {
		return api.Route{Method: http.MethodGet, Path: path, Audience: api.Public, Tag: tagDir, Status: 200, Handler: h, Summary: summary, Query: q}
	}
	firmQ := api.Param{Name: "firm_id", Description: "Act on a firm's profile (members; catalogue.publish to change)."}
	g, p := http.MethodGet, http.MethodPost
	return []api.Route{
		a(tagProfile, g, "/profile", 200, nil, m.getProfile, "The manager's (or firm's) profile draft and publication state.", firmQ),
		a(tagProfile, http.MethodPatch, "/profile", 200, profileInput{}, m.patchProfile, "Create or update the profile draft (public-safe fields only; never identity documents or addresses)."),
		a(tagProfile, p, "/profile/publish", 200, publishInput{}, m.publishProfile, "Publish an immutable public snapshot: needs a verified owner, an active service area, a published package with a published price book and capacity, and consent."),
		a(tagProfile, p, "/profile/pause", 200, ownerInput{}, m.pauseProfile, "Withdraw the profile from discovery; no new appointments."),
		a(tagProfile, g, "/service-areas", 200, nil, m.listAreas, "Service areas of the profile.", firmQ),
		a(tagProfile, p, "/service-areas", 201, areaInput{}, m.createArea, "Add a service area (ISO 3166-2 region, optional city)."),
		a(tagProfile, http.MethodPatch, "/service-areas/{area_id}", 200, areaPatch{}, m.patchArea, "Deactivate or reactivate a service area."),
		a(tagPricing, g, "/packages", 200, nil, m.listPackages, "Service packages of the profile with their current version.", firmQ),
		a(tagPricing, p, "/packages", 201, packageInput{}, m.createPackage, "Create a package with a first draft version (service, property category, inclusions, exclusions, terms)."),
		a(tagPricing, g, "/packages/{package_id}", 200, nil, m.getPackage, "One package with all its versions."),
		a(tagPricing, http.MethodPatch, "/packages/{package_id}", 200, versionDraftInput{}, m.patchPackage, "Edit the package's draft version (published versions are immutable)."),
		a(tagPricing, p, "/packages/{package_id}/versions", 201, versionDraftInput{}, m.newPackageVersion, "Start a new draft version from the current one."),
		a(tagPricing, p, "/packages/{package_id}/publish", 200, nil, m.publishPackage, "Publish the draft version (verified owner); the previous published version is retired."),
		a(tagPricing, p, "/packages/{package_id}/retire", 200, nil, m.retirePackage, "Retire the package and its price books; accepted agreements are unaffected."),
		a(tagPricing, g, "/price-books", 200, nil, m.listPriceBooks, "Price books of a package (query: package_id).", api.Param{Name: "package_id", Required: true}),
		a(tagPricing, p, "/price-books", 201, priceBookInput{}, m.createPriceBook, "Create a price book for a package in one region and currency, with a first draft rule."),
		a(tagPricing, g, "/price-books/{price_book_id}", 200, nil, m.getPriceBook, "One price book with all its versions."),
		a(tagPricing, p, "/price-books/{price_book_id}/versions", 201, ruleInput{}, m.newPriceVersion, "Create a new draft price version (a published version is never edited)."),
		a(tagPricing, p, "/price-books/{price_book_id}/preview", 200, ruleInput{}, m.previewPrice, "Validate a rule and price its boundary quantities; reports non-monotonic totals. Nothing is saved."),
		a(tagPricing, p, "/price-books/{price_book_id}/publish", 200, nil, m.publishPriceBook, "Publish the draft price version (published package, active capacity, valid rule); the previous version is retired for new quotes."),
		a(tagPricing, p, "/price-books/{price_book_id}/retire", 200, nil, m.retirePriceBook, "Retire the price book for new quotes."),
		pub("/directory", m.directory, "Search verified managers' published profiles (public-safe fields, rate limited, cursor paginated).",
			api.Param{Name: "region_code"}, api.Param{Name: "service_code"}, api.Param{Name: "property_category"}, api.Param{Name: "language"},
			api.Param{Name: "emergency", Description: "true to require emergency coverage"}, api.Param{Name: "currency"},
			api.Param{Name: "max_from_price_minor"}, api.Param{Name: "capacity_available", Description: "true to require remaining capacity"},
			api.Param{Name: "cursor"}, api.Param{Name: "limit"}),
		pub("/directory/{profile_id}", m.directoryEntry, "A published profile with verified badges and their provenance."),
		pub("/directory/{profile_id}/packages", m.directoryPackages, "Published packages with their published price books (exact rules, add-ons and taxes)."),
		pub("/directory/{profile_id}/availability", m.directoryAvailability, "Remaining capacity per service, category and region (a hint, not a reservation)."),
		{Method: g, Path: "/manager-directory", Audience: api.Internal, Tag: "_Internal", Status: 200, Handler: m.directory,
			Callers: "individual-owner-service, business-operations-service, marketplace-service",
			Query:   []api.Param{{Name: "region_code"}, {Name: "service_code"}, {Name: "property_category"}, {Name: "language"}, {Name: "emergency"}, {Name: "currency"}, {Name: "max_from_price_minor"}, {Name: "capacity_available"}, {Name: "cursor"}, {Name: "limit"}},
			Summary: "Manager search for owner and business apps (same verified, public-safe results as the public directory)."},
		{Method: g, Path: "/manager-profiles/{profile_id}", Audience: api.Internal, Tag: "_Internal", Status: 200, Handler: m.directoryEntry,
			Callers: "marketplace-service, individual-owner-service, business-operations-service",
			Summary: "Live readback of a published, verified manager profile with current offers and badges (the same public-safe view as the directory)."},
	}
}

// Events declares the event types the module produces.
func (m *Module) Events() []api.Event {
	strs := api.Strs()
	return []api.Event{
		{Type: "property_manager.profile.published.v1", Aggregate: "manager_profile", Payload: map[string]any{"profile_id": api.UUID, "profile_version_id": api.UUID,
			"owner_type": api.Enum("ACCOUNT", "FIRM"), "display_name": api.Str, "languages": strs, "specialisations": strs, "region_codes": strs,
			"emergency_coverage": map[string]any{"type": "boolean"}, "badges": strs, "published_at": map[string]any{"type": "string", "format": "date-time"}},
			Required: []string{"profile_id", "profile_version_id", "display_name"}},
		{Type: "property_manager.profile.withdrawn.v1", Aggregate: "manager_profile", Payload: map[string]any{"profile_id": api.UUID,
			"state": api.Enum("PAUSED", "RESTRICTED"), "reason": api.Str}, Required: []string{"profile_id", "state"}},
		{Type: "property_manager.catalogue.published.v1", Aggregate: "price_book", Payload: map[string]any{"profile_id": api.UUID, "package_id": api.UUID,
			"package_version_id": api.UUID, "price_book_id": api.UUID, "price_book_version_id": api.UUID, "service_code": api.Str, "property_category": api.Str,
			"region_code": api.Str, "currency": api.Str, "model": api.Str, "interval": api.Str,
			"from_price_minor": map[string]any{"type": []any{"integer", "null"}}}, Required: []string{"profile_id", "price_book_id", "price_book_version_id", "currency"}},
		{Type: "property_manager.catalogue.retired.v1", Aggregate: "price_book", Payload: map[string]any{"profile_id": api.UUID, "package_id": api.UUID,
			"price_book_id": api.UUID, "reason": api.Str}, Required: []string{"profile_id", "price_book_id"}},
	}
}

// ---- ownership ----

// owner is a resolved profile owner and the actor's rights on it.
type owner struct {
	Type    string
	ID      ids.ID
	CanEdit bool
}

func errNoProfile() error { return apperrors.NotFound("PROFILE_NOT_FOUND", "Profile not found.") }

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// resolve returns the owner the actor acts as: their own account, or a firm
// they are a live member of (editing needs catalogue.publish).
func (m *Module) resolve(ctx context.Context, q querier, firm *ids.ID) (owner, error) {
	actor := domainkit.ActorID(ctx)
	if firm == nil {
		return owner{Type: "ACCOUNT", ID: actor, CanEdit: true}, nil
	}
	mem, err := firms.LiveMember(ctx, q, *firm, actor, m.rt.Now())
	if errors.Is(err, firms.ErrNotMember) {
		return owner{}, errNoProfile()
	}
	if err != nil {
		return owner{}, err
	}
	return owner{Type: "FIRM", ID: *firm, CanEdit: mem.Has(firms.CapCatalogue)}, nil
}

func (o owner) edit() error {
	if !o.CanEdit {
		return apperrors.PermissionDenied("Your firm role does not include " + firms.CapCatalogue + ".")
	}
	return nil
}

// ownerOfProfile resolves the actor's rights on an existing profile id.
func (m *Module) ownerOfProfile(ctx context.Context, q querier, profile ids.ID) (owner, error) {
	var t string
	var id ids.ID
	err := q.QueryRow(ctx, `SELECT owner_type,owner_id FROM manager_profiles WHERE id=$1`, profile).Scan(&t, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		return owner{}, errNoProfile()
	}
	if err != nil {
		return owner{}, err
	}
	if t == "ACCOUNT" {
		if id != domainkit.ActorID(ctx) {
			return owner{}, errNoProfile()
		}
		return owner{Type: t, ID: id, CanEdit: true}, nil
	}
	return m.resolve(ctx, q, &id)
}

// verified reports whether the owner may publish now: an identity-verified
// independent manager, or an ACTIVE (KYB-verified) firm.
func verified(ctx context.Context, q querier, o owner) (bool, error) {
	var ok bool
	var err error
	if o.Type == "FIRM" {
		err = q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM manager_firms WHERE id=$1 AND state='ACTIVE')`, o.ID).Scan(&ok)
	} else {
		err = q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM verification_refs WHERE account_id=$1 AND verification_type='IDENTITY' AND status='VERIFIED' AND (expires_at IS NULL OR expires_at>now()))`, o.ID).Scan(&ok)
	}
	return ok, err
}

// verifiedOwnerSQL is the same rule as a SQL predicate over profile p.
const verifiedOwnerSQL = `(p.owner_type='FIRM' AND EXISTS(SELECT 1 FROM manager_firms f WHERE f.id=p.owner_id AND f.state='ACTIVE')
	OR p.owner_type='ACCOUNT' AND EXISTS(SELECT 1 FROM verification_refs v WHERE v.account_id=p.owner_id AND v.verification_type='IDENTITY' AND v.status='VERIFIED' AND (v.expires_at IS NULL OR v.expires_at>now())))`

func (m *Module) requireVerified(ctx context.Context, q querier, o owner) error {
	ok, err := verified(ctx, q, o)
	if err != nil {
		return err
	}
	if !ok {
		if o.Type == "FIRM" {
			return apperrors.Conflict("OWNER_NOT_VERIFIED", "The firm's KYB must be verified before publication.")
		}
		return apperrors.Conflict("OWNER_NOT_VERIFIED", "Your identity verification must be current before publication.")
	}
	return nil
}

func (m *Module) log(ctx context.Context, tx pgx.Tx, profile ids.ID, entity string, entityID ids.ID, version *ids.ID, action, reason string) error {
	var r *string
	if reason != "" {
		r = &reason
	}
	actor := domainkit.ActorID(ctx)
	var a *ids.ID
	if !actor.IsZero() {
		a = &actor
	}
	_, err := tx.Exec(ctx, `INSERT INTO publication_history(id,profile_id,entity,entity_id,version_id,action,reason,actor_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, ids.New(), profile, entity, entityID, version, action, r, a)
	return err
}

func param(r *http.Request, name string) (ids.ID, error) {
	id, err := ids.ParseV7(chi.URLParam(r, name))
	if err != nil {
		return ids.Nil, apperrors.InvalidRequest("A canonical " + name + " is required.")
	}
	return id, nil
}

func firmQuery(r *http.Request) (*ids.ID, error) {
	v := r.URL.Query().Get("firm_id")
	if v == "" {
		return nil, nil
	}
	id, err := ids.ParseV7(v)
	if err != nil {
		return nil, apperrors.InvalidRequest("firm_id must be a UUIDv7.")
	}
	return &id, nil
}

func list[T any](w http.ResponseWriter, r *http.Request, m *Module, sql string, scan func(pgx.Rows) (T, error), args ...any) {
	rows, err := m.rt.Pool.Query(r.Context(), sql, args...)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, v)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

// ---- profile ----

// Profile is the editable profile with its publication state.
type Profile struct {
	ID                 ids.ID     `json:"id"`
	OwnerType          string     `json:"owner_type"`
	OwnerID            ids.ID     `json:"owner_id"`
	State              string     `json:"state"`
	DisplayName        string     `json:"display_name"`
	Bio                string     `json:"bio"`
	LogoMediaID        *ids.ID    `json:"logo_media_id"`
	YearsExperience    int        `json:"years_experience"`
	Languages          []string   `json:"languages"`
	Specialisations    []string   `json:"specialisations"`
	EmergencyCoverage  bool       `json:"emergency_coverage"`
	EmergencyHours     string     `json:"emergency_hours"`
	PublishedVersionID *ids.ID    `json:"published_version_id"`
	PublishedAt        *time.Time `json:"published_at"`
	RestrictedReason   *string    `json:"restricted_reason"`
	Version            int64      `json:"version"`
}

const profileCols = `id,owner_type,owner_id,state,display_name,bio,logo_media_id,years_experience,languages,specialisations,emergency_coverage,emergency_hours,published_version_id,published_at,restricted_reason,version`

func scanProfile(row pgx.Row) (Profile, error) {
	var p Profile
	err := row.Scan(&p.ID, &p.OwnerType, &p.OwnerID, &p.State, &p.DisplayName, &p.Bio, &p.LogoMediaID, &p.YearsExperience, &p.Languages, &p.Specialisations,
		&p.EmergencyCoverage, &p.EmergencyHours, &p.PublishedVersionID, &p.PublishedAt, &p.RestrictedReason, &p.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, errNoProfile()
	}
	return p, err
}

func (m *Module) profileOf(ctx context.Context, q querier, o owner, lock bool) (Profile, error) {
	sql := `SELECT ` + profileCols + ` FROM manager_profiles WHERE owner_type=$1 AND owner_id=$2`
	if lock {
		sql += ` FOR UPDATE`
	}
	return scanProfile(q.QueryRow(ctx, sql, o.Type, o.ID))
}

func (m *Module) getProfile(w http.ResponseWriter, r *http.Request) {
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
	domainkit.Data(w, http.StatusOK, p)
}

type profileInput struct {
	FirmID            *ids.ID  `json:"firm_id,omitempty"`
	DisplayName       *string  `json:"display_name,omitempty" schema:"min=2,max=120"`
	Bio               *string  `json:"bio,omitempty" schema:"max=2000"`
	LogoMediaID       *ids.ID  `json:"logo_media_id,omitempty"`
	YearsExperience   *int     `json:"years_experience,omitempty" schema:"min=0,max=80"`
	Languages         []string `json:"languages,omitempty" schema:"maxItems=20"`
	Specialisations   []string `json:"specialisations,omitempty" schema:"maxItems=20"`
	EmergencyCoverage *bool    `json:"emergency_coverage,omitempty"`
	EmergencyHours    *string  `json:"emergency_hours,omitempty" schema:"max=200"`
	// Version is required when updating an existing profile.
	Version int64 `json:"version"`
}

// Specialisations are a controlled vocabulary (no arbitrary badges).
var Specialisations = []string{"RESIDENTIAL_LETTINGS", "SHORT_LET", "COMMERCIAL", "LAND", "HOSPITALITY", "STUDENT_HOUSING", "ESTATE_FACILITIES", "INSPECTIONS", "SALES_COORDINATION"}

func cleanList(in []string, upper bool, allowed []string, max int) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		if upper {
			v = strings.ToUpper(v)
		} else {
			v = strings.ToLower(v)
		}
		if v == "" || len(v) > 40 || seen[v] {
			continue
		}
		if allowed != nil {
			ok := false
			for _, a := range allowed {
				ok = ok || a == v
			}
			if !ok {
				return nil, apperrors.InvalidRequest("Unsupported value " + v + ".")
			}
		}
		seen[v] = true
		out = append(out, v)
	}
	if len(out) > max {
		return nil, apperrors.InvalidRequest("Too many values.")
	}
	return out, nil
}

func (m *Module) patchProfile(w http.ResponseWriter, r *http.Request) {
	var in profileInput
	m.rt.Command(w, r, "catalogue.profile.update", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		o, err := m.resolve(ctx, tx, in.FirmID)
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = o.edit(); err != nil {
			return domainkit.Change{}, err
		}
		p, err := m.profileOf(ctx, tx, o, true)
		created := false
		if apperrors.CodeOf(err) == "PROFILE_NOT_FOUND" {
			if in.DisplayName == nil {
				return domainkit.Change{}, apperrors.InvalidRequest("display_name is required to create the profile.")
			}
			p = Profile{ID: ids.New(), OwnerType: o.Type, OwnerID: o.ID, State: "DRAFT", Languages: []string{}, Specialisations: []string{}}
			created, err = true, nil
		} else if err == nil && in.Version != p.Version {
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The profile has changed; reload and retry.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if in.DisplayName != nil {
			p.DisplayName = strings.TrimSpace(*in.DisplayName)
		}
		if in.Bio != nil {
			p.Bio = strings.TrimSpace(*in.Bio)
		}
		if in.LogoMediaID != nil {
			p.LogoMediaID = in.LogoMediaID
		}
		if in.YearsExperience != nil {
			p.YearsExperience = *in.YearsExperience
		}
		if in.Languages != nil {
			if p.Languages, err = cleanList(in.Languages, false, nil, 20); err != nil {
				return domainkit.Change{}, err
			}
		}
		if in.Specialisations != nil {
			if p.Specialisations, err = cleanList(in.Specialisations, true, Specialisations, 20); err != nil {
				return domainkit.Change{}, err
			}
		}
		if in.EmergencyCoverage != nil {
			p.EmergencyCoverage = *in.EmergencyCoverage
		}
		if in.EmergencyHours != nil {
			p.EmergencyHours = strings.TrimSpace(*in.EmergencyHours)
		}
		if len(p.DisplayName) < 2 || len(p.DisplayName) > 120 || len(p.Bio) > 2000 || p.YearsExperience < 0 || p.YearsExperience > 80 || len(p.EmergencyHours) > 200 {
			return domainkit.Change{}, apperrors.InvalidRequest("display_name (2-120), bio (≤2000), years_experience (0-80) and emergency_hours (≤200) are out of range.")
		}
		if created {
			_, err = tx.Exec(ctx, `INSERT INTO manager_profiles(id,owner_type,owner_id,display_name,bio,logo_media_id,years_experience,languages,specialisations,emergency_coverage,emergency_hours) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
				p.ID, p.OwnerType, p.OwnerID, p.DisplayName, p.Bio, p.LogoMediaID, p.YearsExperience, p.Languages, p.Specialisations, p.EmergencyCoverage, p.EmergencyHours)
		} else {
			_, err = tx.Exec(ctx, `UPDATE manager_profiles SET display_name=$2,bio=$3,logo_media_id=$4,years_experience=$5,languages=$6,specialisations=$7,emergency_coverage=$8,emergency_hours=$9,version=version+1,updated_at=now() WHERE id=$1`,
				p.ID, p.DisplayName, p.Bio, p.LogoMediaID, p.YearsExperience, p.Languages, p.Specialisations, p.EmergencyCoverage, p.EmergencyHours)
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if p, err = scanProfile(tx.QueryRow(ctx, `SELECT `+profileCols+` FROM manager_profiles WHERE id=$1`, p.ID)); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: p, Audit: &audit.Event{Action: "profile.updated", TargetType: "manager_profile", TargetID: p.ID}}, nil
	})
}

type ownerInput struct {
	FirmID *ids.ID `json:"firm_id,omitempty"`
}

type publishInput struct {
	FirmID  *ids.ID `json:"firm_id,omitempty"`
	Consent bool    `json:"consent" schema:"required"`
	Version int64   `json:"version" schema:"required"`
}

// Badge is a verified credential shown on a profile, with provenance.
type Badge struct {
	Kind       string     `json:"kind"`
	Source     string     `json:"source"`
	Reference  string     `json:"reference,omitempty"`
	VerifiedAt *time.Time `json:"verified_at"`
	ExpiresAt  *time.Time `json:"expires_at"`
}

var badgeKinds = map[string]string{"IDENTITY": "IDENTITY_VERIFIED", "PROFESSIONAL_CREDENTIAL": "LICENCE_VERIFIED", "INSURANCE_COVER": "INSURANCE_VERIFIED", "BUSINESS": "KYB_VERIFIED"}

// badges reads the owner's current VERIFIED, unexpired verification
// references (verification-service decisions only).
func badges(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, ownerType string, ownerID ids.ID) ([]Badge, error) {
	sql := `SELECT verification_type,reference,decided_at,expires_at FROM verification_refs WHERE status='VERIFIED' AND (expires_at IS NULL OR expires_at>now()) AND `
	if ownerType == "FIRM" {
		sql += `firm_id=$1`
	} else {
		sql += `account_id=$1 AND firm_id IS NULL`
	}
	rows, err := q.Query(ctx, sql+` ORDER BY verification_type,reference`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Badge{}
	for rows.Next() {
		var t string
		b := Badge{Source: "verification-service"}
		if err = rows.Scan(&t, &b.Reference, &b.VerifiedAt, &b.ExpiresAt); err != nil {
			return nil, err
		}
		b.Kind = badgeKinds[t]
		out = append(out, b)
	}
	return out, rows.Err()
}

func (m *Module) publishProfile(w http.ResponseWriter, r *http.Request) {
	var in publishInput
	m.rt.Command(w, r, "catalogue.profile.publish", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		o, err := m.resolve(ctx, tx, in.FirmID)
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = o.edit(); err != nil {
			return domainkit.Change{}, err
		}
		p, err := m.profileOf(ctx, tx, o, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		switch {
		case in.Version != p.Version:
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The profile has changed; reload and retry.")
		case !in.Consent:
			return domainkit.Change{}, apperrors.InvalidRequest("Consent to public listing is required.")
		case p.State == "RESTRICTED" && (p.RestrictedReason == nil || *p.RestrictedReason != "VERIFICATION_LAPSED"):
			return domainkit.Change{}, apperrors.Conflict("PROFILE_RESTRICTED", "The profile is restricted by an administrative decision.")
		}
		if err = m.requireVerified(ctx, tx, o); err != nil {
			return domainkit.Change{}, err
		}
		var areas, sellable int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM profile_service_areas WHERE profile_id=$1 AND active`, p.ID).Scan(&areas); err != nil {
			return domainkit.Change{}, err
		}
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM price_books b JOIN service_packages k ON k.id=b.package_id JOIN package_versions v ON v.package_id=k.id AND v.state='PUBLISHED'
			WHERE k.profile_id=$1 AND k.state='PUBLISHED' AND b.state='PUBLISHED'
			AND EXISTS(SELECT 1 FROM capacity_rules c WHERE c.owner_type=$2 AND c.owner_id=$3 AND c.active AND c.service_code=v.service_code AND c.property_category=v.property_category AND c.region_code=b.region_code)`,
			p.ID, o.Type, o.ID).Scan(&sellable); err != nil {
			return domainkit.Change{}, err
		}
		if areas == 0 || sellable == 0 {
			return domainkit.Change{}, apperrors.Conflict("CATALOGUE_INCOMPLETE", "Publication needs an active service area and a published package with a published price book and active capacity.")
		}
		bs, err := badges(ctx, tx, o.Type, o.ID)
		if err != nil {
			return domainkit.Change{}, err
		}
		var regions []string
		rows, err := tx.Query(ctx, `SELECT DISTINCT region_code FROM profile_service_areas WHERE profile_id=$1 AND active ORDER BY 1`, p.ID)
		if err != nil {
			return domainkit.Change{}, err
		}
		for rows.Next() {
			var rc string
			if err = rows.Scan(&rc); err != nil {
				rows.Close()
				return domainkit.Change{}, err
			}
			regions = append(regions, rc)
		}
		rows.Close()
		var number int
		if err = tx.QueryRow(ctx, `SELECT coalesce(max(number),0)+1 FROM profile_versions WHERE profile_id=$1`, p.ID).Scan(&number); err != nil {
			return domainkit.Change{}, err
		}
		kinds := []string{}
		for _, b := range bs {
			kinds = append(kinds, b.Kind)
		}
		snapshot := map[string]any{"display_name": p.DisplayName, "bio": p.Bio, "logo_media_id": p.LogoMediaID, "years_experience": p.YearsExperience,
			"languages": p.Languages, "specialisations": p.Specialisations, "emergency_coverage": p.EmergencyCoverage, "emergency_hours": p.EmergencyHours,
			"region_codes": regions, "owner_type": o.Type, "badges": bs}
		raw, _ := json.Marshal(snapshot)
		vid := ids.New()
		var at time.Time
		if err = tx.QueryRow(ctx, `INSERT INTO profile_versions(id,profile_id,number,snapshot,published_by) VALUES($1,$2,$3,$4,$5) RETURNING published_at`, vid, p.ID, number, raw, domainkit.ActorID(ctx)).Scan(&at); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO account_consents(id,account_id,purpose,granted,source) VALUES($1,$2,'PROFILE_PUBLICATION',true,'PROFILE_PUBLISH')`, ids.New(), domainkit.ActorID(ctx)); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE manager_profiles SET state='PUBLISHED',published_version_id=$2,published_at=$3,restricted_reason=NULL,version=version+1,updated_at=now() WHERE id=$1`, p.ID, vid, at); err != nil {
			return domainkit.Change{}, err
		}
		if err = m.log(ctx, tx, p.ID, "PROFILE", p.ID, &vid, "PUBLISHED", ""); err != nil {
			return domainkit.Change{}, err
		}
		if p, err = scanProfile(tx.QueryRow(ctx, `SELECT `+profileCols+` FROM manager_profiles WHERE id=$1`, p.ID)); err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.rt.Event(ctx, "property_manager.profile.published.v1", "manager_profile", p.ID, map[string]any{"profile_id": p.ID, "profile_version_id": vid,
			"owner_type": o.Type, "display_name": p.DisplayName, "languages": p.Languages, "specialisations": p.Specialisations, "region_codes": regions,
			"emergency_coverage": p.EmergencyCoverage, "badges": kinds, "published_at": at})
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: p, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "profile.published", TargetType: "manager_profile", TargetID: p.ID, Metadata: map[string]any{"profile_version_id": vid}}}, nil
	})
}

func (m *Module) pauseProfile(w http.ResponseWriter, r *http.Request) {
	var in ownerInput
	m.rt.Command(w, r, "catalogue.profile.pause", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		o, err := m.resolve(ctx, tx, in.FirmID)
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = o.edit(); err != nil {
			return domainkit.Change{}, err
		}
		p, err := m.profileOf(ctx, tx, o, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if p.State != "PUBLISHED" {
			return domainkit.Change{}, apperrors.Conflict("INVALID_TRANSITION", "Only a published profile can be paused.")
		}
		c, err := m.withdraw(ctx, tx, p.ID, "PAUSED", "SELF_PAUSE")
		if err != nil {
			return domainkit.Change{}, err
		}
		if c.Body, err = scanProfile(tx.QueryRow(ctx, `SELECT `+profileCols+` FROM manager_profiles WHERE id=$1`, p.ID)); err != nil {
			return domainkit.Change{}, err
		}
		return c, nil
	})
}

func (m *Module) withdraw(ctx context.Context, tx pgx.Tx, profile ids.ID, state, reason string) (domainkit.Change, error) {
	var restricted *string
	if state == "RESTRICTED" {
		restricted = &reason
	}
	if _, err := tx.Exec(ctx, `UPDATE manager_profiles SET state=$2,restricted_reason=$3,version=version+1,updated_at=now() WHERE id=$1`, profile, state, restricted); err != nil {
		return domainkit.Change{}, err
	}
	if err := m.log(ctx, tx, profile, "PROFILE", profile, nil, state, reason); err != nil {
		return domainkit.Change{}, err
	}
	ev, err := m.rt.Event(ctx, "property_manager.profile.withdrawn.v1", "manager_profile", profile, map[string]any{"profile_id": profile, "state": state, "reason": reason})
	if err != nil {
		return domainkit.Change{}, err
	}
	return domainkit.Change{Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "profile." + strings.ToLower(state), TargetType: "manager_profile", TargetID: profile, Metadata: map[string]any{"reason": reason}}}, nil
}

// Sweep restricts published profiles whose owner is no longer verified
// (identity expired, firm KYB lapsed). Discovery already hides them at
// query time; this records the state and notifies projections.
func (m *Module) Sweep(ctx context.Context) error {
	rows, err := m.rt.Pool.Query(ctx, `SELECT p.id FROM manager_profiles p WHERE p.state='PUBLISHED' AND NOT `+verifiedOwnerSQL+` LIMIT 100`)
	if err != nil {
		return err
	}
	var due []ids.ID
	for rows.Next() {
		var id ids.ID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		due = append(due, id)
	}
	rows.Close()
	for _, id := range due {
		err := pgxTx(ctx, m, func(ctx context.Context, tx pgx.Tx) error {
			var state string
			if err := tx.QueryRow(ctx, `SELECT state FROM manager_profiles WHERE id=$1 FOR UPDATE`, id).Scan(&state); err != nil || state != "PUBLISHED" {
				return err
			}
			c, err := m.withdraw(ctx, tx, id, "RESTRICTED", "VERIFICATION_LAPSED")
			if err != nil {
				return err
			}
			return m.rt.Commit(ctx, tx, c)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
