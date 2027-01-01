package usecases

// Priced manager appointments (property-manager spec §§5-7, §17). The owner
// discovers verified managers and their published prices through
// property-manager-service, asks for a locked quote on a property it has
// authority over (this service attests the canonical units, category and
// region), requests the appointment, and accepts the exact agreement
// version. When both parties have accepted, this service creates its own
// canonical manager assignment (the manager already accepted the agreement,
// so it starts ACCEPTED, then ACTIVE once its term begins) and binds it back
// to the agreement; the binding is retried by the worker until recorded.
// property-manager-service never decides authority over the property, and
// this service never decides prices.

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/domain"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/manager"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/lifecycle"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/repositories/db"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/schema"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// ngStates maps Nigerian state names to ISO 3166-2 subdivision codes.
var ngStates = map[string]string{
	"ABIA": "AB", "ADAMAWA": "AD", "AKWA IBOM": "AK", "ANAMBRA": "AN", "BAUCHI": "BA", "BAYELSA": "BY", "BENUE": "BE", "BORNO": "BO",
	"CROSS RIVER": "CR", "DELTA": "DE", "EBONYI": "EB", "EDO": "ED", "EKITI": "EK", "ENUGU": "EN", "FCT": "FC", "ABUJA": "FC",
	"FEDERAL CAPITAL TERRITORY": "FC", "GOMBE": "GO", "IMO": "IM", "JIGAWA": "JI", "KADUNA": "KD", "KANO": "KN", "KATSINA": "KT",
	"KEBBI": "KE", "KOGI": "KO", "KWARA": "KW", "LAGOS": "LA", "NASARAWA": "NA", "NIGER": "NI", "OGUN": "OG", "ONDO": "ON", "OSUN": "OS",
	"OYO": "OY", "PLATEAU": "PL", "RIVERS": "RI", "SOKOTO": "SO", "TARABA": "TA", "YOBE": "YO", "ZAMFARA": "ZA",
}

var subdivisionRE = regexp.MustCompile(`^[A-Z0-9]{1,3}$`)

// regionCode derives the ISO 3166-2 code of a property's address; an
// address that cannot be mapped is reported, never guessed.
func regionCode(country, state string) (string, error) {
	st := strings.ToUpper(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(state), " State")))
	st = strings.TrimSuffix(st, " STATE")
	if cc, sub, ok := strings.Cut(st, "-"); ok && cc == country && subdivisionRE.MatchString(sub) {
		return st, nil
	}
	if country == "NG" {
		if code, ok := ngStates[st]; ok {
			return "NG-" + code, nil
		}
	}
	if subdivisionRE.MatchString(st) {
		return country + "-" + st, nil
	}
	return "", apperrors.Unprocessable("REGION_UNMAPPED", "The property's state/region cannot be mapped to an ISO 3166-2 code; record it as a code such as "+country+"-LA.")
}

func pmCategory(c string) string {
	if c == "MIXED_USE" {
		return "MIXED"
	}
	return c
}

// PMView is a property-manager-service readback passed through unchanged.
type PMView map[string]any

func view(raw json.RawMessage) PMView {
	if len(raw) == 0 {
		return nil
	}
	v := PMView{}
	_ = json.Unmarshal(raw, &v)
	return v
}

func (s *Service) managers() (manager.API, error) {
	if s.Managers == nil {
		return nil, unavailable("Manager appointment", "property-manager-service")
	}
	return s.Managers, nil
}

// pmError keeps property-manager-service decisions (4xx) and turns
// outages into 503, never into success.
func pmError(err error) error {
	if err == nil {
		return nil
	}
	var ae *apperrors.Error
	if errors.As(err, &ae) {
		return err
	}
	return httpx.ToAppError(err)
}

// SearchManagers searches verified managers' published offers.
func (s *Service) SearchManagers(ctx context.Context, subj authz.Subject, q url.Values) (PMView, error) {
	if _, err := s.authorize(ctx, subj, authz.ActManagerSearch, ids.Nil); err != nil {
		return nil, err
	}
	pm, err := s.managers()
	if err != nil {
		return nil, err
	}
	allowed := url.Values{}
	for _, k := range []string{"region_code", "service_code", "property_category", "language", "emergency", "currency", "max_from_price_minor", "capacity_available", "cursor", "limit"} {
		if v := q.Get(k); v != "" {
			allowed.Set(k, v)
		}
	}
	raw, err := pm.Directory(ctx, allowed)
	return view(raw), pmError(err)
}

// GetManager reads one published manager profile live.
func (s *Service) GetManager(ctx context.Context, subj authz.Subject, id ids.ID) (PMView, error) {
	if _, err := s.authorize(ctx, subj, authz.ActManagerSearch, ids.Nil); err != nil {
		return nil, err
	}
	pm, err := s.managers()
	if err != nil {
		return nil, err
	}
	raw, err := pm.Profile(ctx, id)
	return view(raw), pmError(err)
}

// ManagerQuoteInput asks for a locked quote on one property.
type ManagerQuoteInput struct {
	ProfileID                  ids.ID   `json:"profile_id" v:"required"`
	PriceBookID                ids.ID   `json:"price_book_id" v:"required"`
	ExpectedPriceBookVersionID *ids.ID  `json:"expected_price_book_version_id,omitempty" doc:"The published price version the owner reviewed; a newer one is reported, never substituted"`
	PropertyID                 ids.ID   `json:"property_id" v:"required"`
	UnitIDs                    []ids.ID `json:"unit_ids,omitempty" v:"max=1000" doc:"Subset of the property's active units; omitted = all (a property without units counts as one)"`
	Addons                     []string `json:"addons,omitempty" v:"max=20"`
	BillingStart               string   `json:"billing_start" v:"required,max=10" doc:"YYYY-MM-DD"`
	TermMonths                 int      `json:"term_months" v:"required,min=1,max=36"`
}

var manageableUnits = []string{"UNIT", "ROOM", "SHOP", "OFFICE", "WAREHOUSE"}

// QuoteManager authorizes the owner on the property, attests its canonical
// scope and asks property-manager-service for a locked quote.
func (s *Service) QuoteManager(ctx context.Context, subj authz.Subject, in ManagerQuoteInput, key string) (PMView, error) {
	if err := schema.Validate(in); err != nil {
		return nil, err
	}
	pm, err := s.managers()
	if err != nil {
		return nil, err
	}
	if _, err = s.authorize(ctx, subj, authz.Do(authz.CapManagerAssign), in.PropertyID); err != nil {
		return nil, err
	}
	item, err := s.attestScope(ctx, in.PropertyID, in.UnitIDs)
	if err != nil {
		return nil, err
	}
	q, err := pm.CreateQuote(ctx, manager.QuoteRequest{ProfileID: in.ProfileID, PriceBookID: in.PriceBookID, ExpectedPriceBookVersionID: in.ExpectedPriceBookVersionID,
		Scope: []manager.ScopeItem{item}, Addons: in.Addons, BillingStart: in.BillingStart, TermMonths: in.TermMonths}, "owner-quote:"+key)
	return view(q.Raw), pmError(err)
}

// attestScope is this service's attestation of a property for a manager
// quote or amendment: its category, ISO 3166-2 region (from the address,
// never guessed) and canonical manageable units (a subset when unitIDs is
// given; a property without units counts as one).
func (s *Service) attestScope(ctx context.Context, propertyID ids.ID, unitIDs []ids.ID) (manager.ScopeItem, error) {
	var category, country, state string
	err := s.dbq(ctx).QueryRow(ctx, `SELECT p.category,a.country_code,a.state_region FROM properties p JOIN property_addresses a ON a.property_id=p.id WHERE p.id=$1`, propertyID).Scan(&category, &country, &state)
	if errors.Is(err, pgx.ErrNoRows) {
		return manager.ScopeItem{}, apperrors.Unprocessable("PROPERTY_ADDRESS_REQUIRED", "The property needs an address before a manager can be quoted.")
	}
	if err != nil {
		return manager.ScopeItem{}, err
	}
	region, err := regionCode(country, state)
	if err != nil {
		return manager.ScopeItem{}, err
	}
	rows, err := s.dbq(ctx).Query(ctx, `SELECT id FROM property_units WHERE property_id=$1 AND status='ACTIVE' AND unit_type = ANY($2) ORDER BY id`, propertyID, manageableUnits)
	if err != nil {
		return manager.ScopeItem{}, err
	}
	var all []ids.ID
	for rows.Next() {
		var u ids.ID
		if err = rows.Scan(&u); err != nil {
			rows.Close()
			return manager.ScopeItem{}, err
		}
		all = append(all, u)
	}
	rows.Close()
	units := all
	if len(all) == 0 {
		units = []ids.ID{propertyID} // a single dwelling is one manageable unit
	}
	if len(unitIDs) > 0 {
		have := map[ids.ID]bool{}
		for _, u := range units {
			have[u] = true
		}
		for _, u := range unitIDs {
			if !have[u] {
				return manager.ScopeItem{}, apperrors.InvalidRequest("Unit " + u.String() + " is not an active unit of the property.")
			}
		}
		units = unitIDs
	}
	return manager.ScopeItem{PropertyID: propertyID, PropertyCategory: pmCategory(category), RegionCode: region, UnitIDs: units}, nil
}

// authorizeScope requires manager.assign on every property of a PM scope.
func (s *Service) authorizeScope(ctx context.Context, subj authz.Subject, scope []manager.ScopeItem) error {
	if len(scope) == 0 {
		return notFound("manager_quote")
	}
	for _, it := range scope {
		if _, err := s.authorize(ctx, subj, authz.Do(authz.CapManagerAssign), it.PropertyID); err != nil {
			return err
		}
	}
	return nil
}

// GetManagerQuote reads a quote of the acting owner.
func (s *Service) GetManagerQuote(ctx context.Context, subj authz.Subject, id ids.ID) (PMView, error) {
	pm, err := s.managers()
	if err != nil {
		return nil, err
	}
	q, err := pm.GetQuote(ctx, id)
	if err != nil {
		return nil, pmError(err)
	}
	if err = s.authorizeScope(ctx, subj, q.Scope); err != nil {
		return nil, err
	}
	return view(q.Raw), nil
}

// ManagerAppointmentInput requests an appointment at a locked quote.
type ManagerAppointmentInput struct {
	QuoteID ids.ID `json:"quote_id" v:"required"`
}

// RequestManagerAppointment consents to the quoted price and requests the
// appointment (manager capacity is held by property-manager-service).
func (s *Service) RequestManagerAppointment(ctx context.Context, subj authz.Subject, in ManagerAppointmentInput, key string) (PMView, error) {
	if err := schema.Validate(in); err != nil {
		return nil, err
	}
	pm, err := s.managers()
	if err != nil {
		return nil, err
	}
	q, err := pm.GetQuote(ctx, in.QuoteID)
	if err != nil {
		return nil, pmError(err)
	}
	if err = s.authorizeScope(ctx, subj, q.Scope); err != nil {
		return nil, err
	}
	for _, it := range q.Scope {
		if _, err = s.requireMutable(ctx, it.PropertyID); err != nil {
			return nil, err
		}
	}
	a, err := pm.CreateAppointment(ctx, in.QuoteID, "owner-appointment:"+key)
	return view(a.Raw), pmError(err)
}

func (s *Service) ownerAppointment(ctx context.Context, subj authz.Subject, id ids.ID) (manager.Appointment, error) {
	pm, err := s.managers()
	if err != nil {
		return manager.Appointment{}, err
	}
	a, err := pm.GetAppointment(ctx, id)
	if err != nil {
		return a, pmError(err)
	}
	if a.Quote == nil {
		return a, notFound("manager_appointment")
	}
	return a, s.authorizeScope(ctx, subj, a.Quote.Scope)
}

// GetManagerAppointment reads an appointment of the acting owner.
func (s *Service) GetManagerAppointment(ctx context.Context, subj authz.Subject, id ids.ID) (PMView, error) {
	a, err := s.ownerAppointment(ctx, subj, id)
	return view(a.Raw), err
}

// CancelInput carries a cancellation reason.
type CancelInput struct {
	Reason string `json:"reason" v:"required,max=500"`
}

// CancelManagerAppointment cancels an appointment before activation.
func (s *Service) CancelManagerAppointment(ctx context.Context, subj authz.Subject, id ids.ID, in CancelInput, key string) (PMView, error) {
	if err := schema.Validate(in); err != nil {
		return nil, err
	}
	if _, err := s.ownerAppointment(ctx, subj, id); err != nil {
		return nil, err
	}
	a, err := s.Managers.CancelAppointment(ctx, id, in.Reason, "owner-cancel:"+key)
	return view(a.Raw), pmError(err)
}

func (s *Service) ownerAgreement(ctx context.Context, subj authz.Subject, id ids.ID) (manager.Agreement, manager.Appointment, error) {
	pm, err := s.managers()
	if err != nil {
		return manager.Agreement{}, manager.Appointment{}, err
	}
	g, err := pm.GetAgreement(ctx, id)
	if err != nil {
		return g, manager.Appointment{}, pmError(err)
	}
	a, err := s.ownerAppointment(ctx, subj, g.AppointmentID)
	return g, a, err
}

// GetManagerAgreement reads an agreement of the acting owner.
func (s *Service) GetManagerAgreement(ctx context.Context, subj authz.Subject, id ids.ID) (PMView, error) {
	g, _, err := s.ownerAgreement(ctx, subj, id)
	return view(g.Raw), err
}

// AgreementAcceptInput accepts the exact agreement version.
type AgreementAcceptInput struct {
	Digest string `json:"digest" v:"required,max=64" doc:"SHA-256 digest of the agreement version the owner reviewed"`
}

// AcceptedAgreement is the result of the owner's acceptance.
type AcceptedAgreement struct {
	Agreement   PMView   `json:"agreement"`
	Assignments []ids.ID `json:"assignment_ids"`
}

// AcceptManagerAgreementPre authorizes the owner (with co-owner consent on
// each property) and relays the acceptance to property-manager-service.
func (s *Service) AcceptManagerAgreementPre(ctx context.Context, subj authz.Subject, id ids.ID, in AgreementAcceptInput, key string) (manager.Agreement, manager.Appointment, error) {
	if err := schema.Validate(in); err != nil {
		return manager.Agreement{}, manager.Appointment{}, err
	}
	known, a, err := s.ownerAgreement(ctx, subj, id)
	if err != nil {
		return manager.Agreement{}, a, err
	}
	// Nobody signs a term that is over: no manager could be assigned for it.
	if known.State != "SIGNED" && known.State != "ACTIVE" {
		if ends, err := time.Parse("2006-01-02", known.EndsOn); err == nil && !ends.After(s.now()) {
			return manager.Agreement{}, a, errAgreementEnded()
		}
	}
	for _, it := range a.Quote.Scope {
		d, err := s.authorize(ctx, subj, authz.Do(authz.CapManagerAssign), it.PropertyID)
		if err != nil {
			return manager.Agreement{}, a, err
		}
		if err = s.requireConsent(ctx, d, it.PropertyID, ConsentManagerAssignment, id, accountOf(subj)); err != nil {
			return manager.Agreement{}, a, err
		}
	}
	g, err := s.Managers.AcceptAgreement(ctx, id, in.Digest, "owner-agreement:"+key)
	return g, a, pmError(err)
}

func errAgreementEnded() error {
	return conflict("AGREEMENT_ENDED", "The agreed term is already over. Ask the manager for a new agreement.")
}

// roleForService maps a PM package service to the owner role matrix.
var roleForService = map[string]string{
	"LONG_LET_MANAGEMENT": "FULL_MANAGEMENT", "COMMERCIAL_MANAGEMENT": "FULL_MANAGEMENT", "SHORT_LET_MANAGEMENT": "SHORTLET_OPERATIONS",
	"HOSPITALITY_OPERATIONS": "SHORTLET_OPERATIONS", "LAND_MANAGEMENT": "INSPECTION_ONLY", "INSPECTION": "INSPECTION_ONLY",
}

type agreementTerms struct {
	Parties struct {
		Manager struct {
			ProfileID ids.ID `json:"profile_id"`
		} `json:"manager"`
	} `json:"parties"`
	Service struct {
		Name        string `json:"name"`
		ServiceCode string `json:"service_code"`
	} `json:"service"`
	Price struct {
		Currency string `json:"currency"`
	} `json:"price"`
}

// AcceptManagerAgreementTx records the owner's acceptance. When the
// agreement is SIGNED it creates the canonical assignment per property
// (ACCEPTED, ACTIVE once started) linked to the agreement for binding.
func (s *Service) AcceptManagerAgreementTx(ctx context.Context, subj authz.Subject, g manager.Agreement, a manager.Appointment) (AcceptedAgreement, error) {
	out := AcceptedAgreement{Agreement: view(g.Raw), Assignments: []ids.ID{}}
	if g.State != "SIGNED" && g.State != "ACTIVE" {
		return out, nil
	}
	if g.ManagerAccountID == nil {
		return out, apperrors.Unavailable("property-manager-service did not name the manager account.")
	}
	var t agreementTerms
	_ = json.Unmarshal(g.Terms, &t)
	role := roleForService[t.Service.ServiceCode]
	if role == "" {
		return out, apperrors.Unprocessable("UNSUPPORTED_SERVICE", "The agreed service cannot be delegated by an owner assignment.")
	}
	caps, _ := capsFor(role, nil)
	starts, err := time.Parse("2006-01-02", g.StartsOn)
	if err != nil {
		return out, apperrors.Unavailable("The agreement start date is unreadable.")
	}
	ends, err := time.Parse("2006-01-02", g.EndsOn)
	if err != nil {
		return out, apperrors.Unavailable("The agreement end date is unreadable.")
	}
	now := s.now()
	if starts.Before(now) {
		starts = now
	}
	if ends.Sub(starts) > maxMandate {
		ends = starts.Add(maxMandate)
	}
	name := t.Service.Name
	if name == "" {
		name = "Property manager"
	}
	msg := "Appointed at the published price under CosmicForge manager agreement " + g.ID.String()
	err = s.InTx(ctx, func(ctx context.Context) error {
		tx := mustTx(ctx)
		for _, it := range a.Quote.Scope {
			var existing ids.ID
			err := tx.QueryRow(ctx, `SELECT assignment_id FROM manager_agreement_links WHERE pm_agreement_id=$1 AND property_id=$2`, g.ID, it.PropertyID).Scan(&existing)
			if err == nil {
				out.Assignments = append(out.Assignments, existing)
				continue // idempotent: already created
			}
			if !isNoRows(err) {
				return err
			}
			if !ends.After(starts) {
				return errAgreementEnded()
			}
			if _, err = s.requireMutable(ctx, it.PropertyID); err != nil {
				return err
			}
			p, err := s.q.InsertManagerProposal(ctx, tx, db.InsertManagerProposalParams{ID: ids.New(), PropertyID: it.PropertyID, ManagerDomain: "property-manager",
				ManagerRefID: *g.ManagerAccountID, ManagerDisplayName: truncate(name, 160), RoleType: role, Capabilities: caps, FeeType: "NONE", Message: &msg,
				ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now})
			if err != nil {
				return err
			}
			creator := s.actingAccount(ctx, subj, it.PropertyID)
			asg, err := s.q.InsertManagerAssignment(ctx, tx, db.InsertManagerAssignmentParams{ID: ids.New(), PropertyID: it.PropertyID, ProposalID: &p.ID,
				ManagerDomain: "property-manager", ManagerRefID: *g.ManagerAccountID, ManagerDisplayName: p.ManagerDisplayName, RoleType: role,
				StartsAt: starts.UTC(), EndsAt: ends.UTC(), ReportSchedule: "MONTHLY", CreatedByAccount: creator, CreatedAt: now})
			if isUnique(err, "manager_assignments_live_uniq") {
				return conflict("MANAGER_ALREADY_ASSIGNED", "This manager already holds a live assignment for the property.")
			}
			if err != nil {
				return err
			}
			currency := t.Price.Currency
			if currency == "" {
				currency = "NGN"
			}
			if _, err = s.q.InsertManagerPermission(ctx, tx, db.InsertManagerPermissionParams{ID: ids.New(), AssignmentID: asg.ID, VersionNo: 1, Capabilities: caps,
				Currency: currency, EmergencyRule: "NOTIFY_OWNER", CreatedByAccount: creator, CreatedAt: now}); err != nil {
				return err
			}
			if _, err = s.q.SetManagerProposalStatus(ctx, tx, db.SetManagerProposalStatusParams{ID: p.ID, Status: "SUBMITTED", Status_2: "ACCEPTED", UpdatedAt: now}); err != nil {
				return err
			}
			if err = domain.ManagerAssignment.RecordCreation(ctx, tx, asg.ID, &asg.PropertyID, "PROPOSED", now); err != nil {
				return err
			}
			// The manager accepted the agreement: no separate response is awaited.
			if _, _, err = s.transition(ctx, domain.ManagerAssignment, asg.ID, lifecycle.Change{To: "ACCEPTED", Command: "agreement_signed"}); err != nil {
				return err
			}
			if !asg.StartsAt.After(now) {
				if _, _, err = s.transition(ctx, domain.ManagerAssignment, asg.ID, lifecycle.Change{To: "ACTIVE", Command: "start"}); err != nil {
					return err
				}
			}
			if _, err = tx.Exec(ctx, `INSERT INTO manager_agreement_links(id,pm_agreement_id,pm_appointment_id,pm_quote_id,property_id,assignment_id,firm_id,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
				ids.New(), g.ID, a.ID, a.QuoteID, it.PropertyID, asg.ID, g.FirmID, now); err != nil {
				return err
			}
			if err = s.propertyHistory(ctx, it.PropertyID, "MANAGER_ASSIGNED", "Manager appointed under agreement "+g.ID.String(), AggAssignment, asg.ID); err != nil {
				return err
			}
			if err = s.record(ctx, "manager.assignment.create_from_agreement", AggAssignment, asg.ID, map[string]any{"pm_agreement_id": g.ID, "capabilities": caps}, nil); err != nil {
				return err
			}
			if err = s.emitAssignment(ctx, "manager.assignment.created.v1", asg.ID, "", nil); err != nil {
				return err
			}
			out.Assignments = append(out.Assignments, asg.ID)
		}
		return nil
	})
	return out, err
}

// withOwnerActor carries the owner as the delegated actor of a downstream
// call made by the worker on that owner's behalf.
func withOwnerActor(ctx context.Context, owner ids.ID) context.Context {
	v := requestcontext.From(ctx)
	v.Actor = requestcontext.Actor{Domain: string(platform.DomainIndividualOwner), ID: owner}
	return requestcontext.With(ctx, v)
}

// BindManagerAgreements records pending assignment bindings at
// property-manager-service (worker; safe to retry).
func (s *Service) BindManagerAgreements(ctx context.Context, batch int32) error {
	if s.Managers == nil {
		return nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT l.id,l.pm_agreement_id,l.property_id,l.assignment_id,a.created_by_account,
			(SELECT max(version_no) FROM manager_permissions WHERE assignment_id=l.assignment_id), a.status
		FROM manager_agreement_links l JOIN manager_assignments a ON a.id=l.assignment_id WHERE l.bind_state='PENDING' ORDER BY l.created_at LIMIT $1`, batch)
	if err != nil {
		return err
	}
	type due struct {
		id, agreement, property, assignment, owner ids.ID
		version                                    int32
		status                                     string
	}
	var list []due
	for rows.Next() {
		var d due
		if err = rows.Scan(&d.id, &d.agreement, &d.property, &d.assignment, &d.owner, &d.version, &d.status); err != nil {
			rows.Close()
			return err
		}
		list = append(list, d)
	}
	rows.Close()
	for _, d := range list {
		// The binding is made on behalf of the owner who created the assignment.
		bctx := withOwnerActor(ctx, d.owner)
		status := d.status
		if status != "ACTIVE" && status != "ACCEPTED" {
			status = "ACCEPTED"
		}
		_, berr := s.Managers.Bind(bctx, d.agreement, manager.Binding{SourceAssignmentID: d.assignment, PropertyID: d.property, PermissionVersion: int(d.version), Status: status}, "owner-bind:"+d.assignment.String())
		if berr != nil {
			_, _ = s.Pool.Exec(ctx, `UPDATE manager_agreement_links SET bind_attempts=bind_attempts+1,last_error=$2 WHERE id=$1`, d.id, truncate(berr.Error(), 300))
			s.Logger.Warn("manager agreement binding not recorded; will retry", "assignment_id", d.assignment, "error", berr)
			continue
		}
		if _, err = s.Pool.Exec(ctx, `UPDATE manager_agreement_links SET bind_state='BOUND',bound_at=now(),last_error=NULL WHERE id=$1`, d.id); err != nil {
			return err
		}
	}
	return nil
}
