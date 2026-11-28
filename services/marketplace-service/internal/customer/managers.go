package customer

// Property manager discovery. property-manager-service publishes manager
// profiles and offers (property_manager.profile.published/withdrawn.v1,
// property_manager.catalogue.published/retired.v1); Marketplace keeps a
// public-safe projection for search and links customers to the manager. The
// projection never authors prices, capacity or mandates: the detail view
// reads the manager back live from property-manager-service and shows its
// current published prices, or marks the projection as possibly stale when
// the service is not reachable.

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// ManagerConsumer is the durable consumer of property-manager events.
const ManagerConsumer = "marketplace-service-property-managers"

// ManagerEvents are the consumed property-manager event types.
var ManagerEvents = []string{"property_manager.profile.published.v1", "property_manager.profile.withdrawn.v1",
	"property_manager.catalogue.published.v1", "property_manager.catalogue.retired.v1"}

// ManagerHandler exposes the manager projection with producer and type
// checks (worker and tests).
func ManagerHandler(rt *domainkit.Runtime) domainkit.Handler {
	return domainkit.UpstreamHandler(platform.PropertyManagerService, ManagerEvents, onManager)
}

type managerProfileEvent struct {
	ProfileID         ids.ID   `json:"profile_id"`
	ProfileVersionID  ids.ID   `json:"profile_version_id"`
	OwnerType         string   `json:"owner_type"`
	DisplayName       string   `json:"display_name"`
	Languages         []string `json:"languages"`
	Specialisations   []string `json:"specialisations"`
	RegionCodes       []string `json:"region_codes"`
	EmergencyCoverage bool     `json:"emergency_coverage"`
	Badges            []string `json:"badges"`
	State             string   `json:"state"`
}

type managerOfferEvent struct {
	ProfileID          ids.ID `json:"profile_id"`
	PackageID          ids.ID `json:"package_id"`
	PriceBookID        ids.ID `json:"price_book_id"`
	PriceBookVersionID ids.ID `json:"price_book_version_id"`
	ServiceCode        string `json:"service_code"`
	PropertyCategory   string `json:"property_category"`
	RegionCode         string `json:"region_code"`
	Currency           string `json:"currency"`
	Model              string `json:"model"`
	Interval           string `json:"interval"`
	FromPriceMinor     *int64 `json:"from_price_minor"`
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// onManager projects one event; an event older than the projected state
// (out of order) changes nothing.
func onManager(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
	switch e.EventType {
	case "property_manager.profile.published.v1", "property_manager.profile.withdrawn.v1":
		var p managerProfileEvent
		if err := e.DecodePayload(&p); err != nil || p.ProfileID.IsZero() {
			return events.Permanent(errors.New("invalid manager profile payload"))
		}
		if e.EventType == "property_manager.profile.withdrawn.v1" {
			_, err := tx.Exec(ctx, `UPDATE manager_directory SET listed=false,last_occurred_at=$2,updated_at=now() WHERE profile_id=$1 AND last_occurred_at<$2`, p.ProfileID, e.OccurredAt)
			return err
		}
		if p.ProfileVersionID.IsZero() || p.DisplayName == "" || (p.OwnerType != "ACCOUNT" && p.OwnerType != "FIRM") {
			return events.Permanent(errors.New("invalid manager profile payload"))
		}
		_, err := tx.Exec(ctx, `INSERT INTO manager_directory(profile_id,profile_version_id,owner_type,display_name,languages,specialisations,region_codes,emergency_coverage,badges,listed,last_occurred_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,true,$10)
			ON CONFLICT (profile_id) DO UPDATE SET profile_version_id=EXCLUDED.profile_version_id,owner_type=EXCLUDED.owner_type,display_name=EXCLUDED.display_name,languages=EXCLUDED.languages,
				specialisations=EXCLUDED.specialisations,region_codes=EXCLUDED.region_codes,emergency_coverage=EXCLUDED.emergency_coverage,badges=EXCLUDED.badges,listed=true,
				last_occurred_at=EXCLUDED.last_occurred_at,updated_at=now()
			WHERE manager_directory.last_occurred_at<EXCLUDED.last_occurred_at`,
			p.ProfileID, p.ProfileVersionID, p.OwnerType, p.DisplayName, nonNil(p.Languages), nonNil(p.Specialisations), nonNil(p.RegionCodes), p.EmergencyCoverage, nonNil(p.Badges), e.OccurredAt)
		return err
	default:
		var o managerOfferEvent
		if err := e.DecodePayload(&o); err != nil || o.PriceBookID.IsZero() || o.ProfileID.IsZero() {
			return events.Permanent(errors.New("invalid manager catalogue payload"))
		}
		if e.EventType == "property_manager.catalogue.retired.v1" {
			_, err := tx.Exec(ctx, `INSERT INTO manager_offers(price_book_id,profile_id,package_id,live,last_occurred_at) VALUES($1,$2,$3,false,$4)
				ON CONFLICT (price_book_id) DO UPDATE SET live=false,last_occurred_at=EXCLUDED.last_occurred_at,updated_at=now() WHERE manager_offers.last_occurred_at<EXCLUDED.last_occurred_at`,
				o.PriceBookID, o.ProfileID, o.PackageID, e.OccurredAt)
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO manager_offers(price_book_id,profile_id,package_id,price_book_version_id,service_code,property_category,region_code,currency,model,interval,from_price_minor,live,last_occurred_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,true,$12)
			ON CONFLICT (price_book_id) DO UPDATE SET price_book_version_id=EXCLUDED.price_book_version_id,service_code=EXCLUDED.service_code,property_category=EXCLUDED.property_category,
				region_code=EXCLUDED.region_code,currency=EXCLUDED.currency,model=EXCLUDED.model,interval=EXCLUDED.interval,from_price_minor=EXCLUDED.from_price_minor,live=true,
				last_occurred_at=EXCLUDED.last_occurred_at,updated_at=now()
			WHERE manager_offers.last_occurred_at<EXCLUDED.last_occurred_at`,
			o.PriceBookID, o.ProfileID, o.PackageID, o.PriceBookVersionID, o.ServiceCode, o.PropertyCategory, o.RegionCode, o.Currency, o.Model, o.Interval, o.FromPriceMinor, e.OccurredAt)
		return err
	}
}

// ManagerSummary is a projected manager in search results.
type ManagerSummary struct {
	ProfileID         ids.ID         `json:"profile_id"`
	DisplayName       string         `json:"display_name"`
	OwnerType         string         `json:"owner_type"`
	Languages         []string       `json:"languages"`
	Specialisations   []string       `json:"specialisations"`
	RegionCodes       []string       `json:"region_codes"`
	EmergencyCoverage bool           `json:"emergency_coverage"`
	Badges            []string       `json:"badges"`
	Offers            []ManagerOffer `json:"offers"`
	Source            string         `json:"source"`
}

// ManagerOffer is a projected offer ("from" price, indicative).
type ManagerOffer struct {
	PriceBookID      ids.ID `json:"price_book_id"`
	ServiceCode      string `json:"service_code"`
	PropertyCategory string `json:"property_category"`
	RegionCode       string `json:"region_code"`
	Currency         string `json:"currency"`
	Model            string `json:"model"`
	Interval         string `json:"interval"`
	FromPriceMinor   *int64 `json:"from_price_minor"`
}

func (s *svc) offers(ctx context.Context, profile ids.ID) ([]ManagerOffer, error) {
	rows, err := s.rt.Pool.Query(ctx, `SELECT price_book_id,service_code,property_category,region_code,currency,model,interval,from_price_minor FROM manager_offers WHERE profile_id=$1 AND live ORDER BY service_code,region_code`, profile)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ManagerOffer{}
	for rows.Next() {
		var o ManagerOffer
		if err = rows.Scan(&o.PriceBookID, &o.ServiceCode, &o.PropertyCategory, &o.RegionCode, &o.Currency, &o.Model, &o.Interval, &o.FromPriceMinor); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *svc) searchManagers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	where := []string{"d.listed"}
	args := []any{}
	arg := func(v any) string { args = append(args, v); return "$" + strconv.Itoa(len(args)) }
	offer := []string{}
	if v := q.Get("region_code"); v != "" {
		offer = append(offer, "o.region_code="+arg(v))
	}
	if v := q.Get("service_code"); v != "" {
		offer = append(offer, "o.service_code="+arg(v))
	}
	if v := q.Get("max_from_price_minor"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			domainkit.Fail(w, r, apperrors.InvalidRequest("max_from_price_minor must be a non-negative integer."))
			return
		}
		offer = append(offer, "o.from_price_minor<="+arg(n))
	}
	where = append(where, "EXISTS(SELECT 1 FROM manager_offers o WHERE o.profile_id=d.profile_id AND o.live"+strings.Join(append([]string{""}, offer...), " AND ")+")")
	if v := q.Get("language"); v != "" {
		where = append(where, arg(strings.ToLower(v))+"=ANY(d.languages)")
	}
	limit := 20
	if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 && v <= 50 {
		limit = v
	}
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT d.profile_id,d.display_name,d.owner_type,d.languages,d.specialisations,d.region_codes,d.emergency_coverage,d.badges FROM manager_directory d WHERE `+
		strings.Join(where, " AND ")+` ORDER BY d.updated_at DESC, d.profile_id LIMIT `+strconv.Itoa(limit), args...)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var out []ManagerSummary
	for rows.Next() {
		m := ManagerSummary{Source: "PROJECTION"}
		if err = rows.Scan(&m.ProfileID, &m.DisplayName, &m.OwnerType, &m.Languages, &m.Specialisations, &m.RegionCodes, &m.EmergencyCoverage, &m.Badges); err != nil {
			rows.Close()
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, m)
	}
	rows.Close()
	items := []ManagerSummary{}
	for _, m := range out {
		if m.Offers, err = s.offers(r.Context(), m.ProfileID); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		items = append(items, m)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items})
}

// getManager returns the manager read back live from property-manager-
// service (current published prices and verified badges), falling back to
// the projection marked PROJECTION_STALE_POSSIBLE when it is unreachable.
func (s *svc) getManager(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if c := s.deps.Managers; c != nil {
		var env struct {
			Data map[string]any `json:"data"`
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		err = c.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/manager-profiles/" + id.String()}, &env)
		var re *httpx.RemoteError
		switch {
		case err == nil:
			domainkit.Data(w, http.StatusOK, map[string]any{"source": "LIVE", "manager": env.Data})
			return
		case errors.As(err, &re) && re.Status == http.StatusNotFound:
			domainkit.Fail(w, r, apperrors.NotFound("MANAGER_NOT_FOUND", "Manager not found."))
			return
		}
		s.rt.Log.Warn("manager live readback failed; serving projection", "profile_id", id, "error", err)
	}
	m := ManagerSummary{Source: "PROJECTION_STALE_POSSIBLE"}
	err = s.rt.Pool.QueryRow(r.Context(), `SELECT profile_id,display_name,owner_type,languages,specialisations,region_codes,emergency_coverage,badges FROM manager_directory WHERE profile_id=$1 AND listed`, id).
		Scan(&m.ProfileID, &m.DisplayName, &m.OwnerType, &m.Languages, &m.Specialisations, &m.RegionCodes, &m.EmergencyCoverage, &m.Badges)
	if errors.Is(err, pgx.ErrNoRows) {
		domainkit.Fail(w, r, apperrors.NotFound("MANAGER_NOT_FOUND", "Manager not found."))
		return
	}
	if err == nil {
		m.Offers, err = s.offers(r.Context(), id)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"source": m.Source, "manager": m})
}
