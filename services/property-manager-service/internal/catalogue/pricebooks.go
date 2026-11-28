package catalogue

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/pricing"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Addon is an optional, separately itemised service (never preselected).
type Addon struct {
	Key  string       `json:"key"`
	Name string       `json:"name"`
	Rule pricing.Rule `json:"rule"`
}

// PriceVersion is one price-book version.
type PriceVersion struct {
	ID             ids.ID          `json:"id"`
	Number         int             `json:"number"`
	Rule           pricing.Rule    `json:"rule"`
	Addons         []Addon         `json:"addons"`
	Tax            *pricing.Tax    `json:"tax"`
	FromPriceMinor *int64          `json:"from_price_minor"`
	EffectiveFrom  time.Time       `json:"effective_from"`
	EffectiveTo    *time.Time      `json:"effective_to"`
	State          string          `json:"state"`
	PublishedAt    *time.Time      `json:"published_at"`
	Preview        []pricing.Point `json:"preview,omitempty"`
}

// PriceBook prices a package in one region and currency.
type PriceBook struct {
	ID         ids.ID         `json:"id"`
	PackageID  ids.ID         `json:"package_id"`
	RegionCode string         `json:"region_code"`
	Currency   string         `json:"currency"`
	State      string         `json:"state"`
	Version    int64          `json:"version"`
	Versions   []PriceVersion `json:"versions,omitempty"`
}

const pbvCols = `id,number,rule,addons,tax,from_price_minor,effective_from,effective_to,state,published_at`

func scanPBV(row pgx.Row) (PriceVersion, error) {
	var v PriceVersion
	var rule, addons, tax []byte
	err := row.Scan(&v.ID, &v.Number, &rule, &addons, &tax, &v.FromPriceMinor, &v.EffectiveFrom, &v.EffectiveTo, &v.State, &v.PublishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, apperrors.NotFound("PRICE_VERSION_NOT_FOUND", "Price version not found.")
	}
	if err != nil {
		return v, err
	}
	_ = json.Unmarshal(rule, &v.Rule)
	_ = json.Unmarshal(addons, &v.Addons)
	if len(tax) > 0 && string(tax) != "null" {
		v.Tax = &pricing.Tax{}
		_ = json.Unmarshal(tax, v.Tax)
	}
	if v.Addons == nil {
		v.Addons = []Addon{}
	}
	return v, nil
}

type ruleInput struct {
	Rule          pricing.Rule `json:"rule" schema:"required"`
	Addons        []Addon      `json:"addons,omitempty" schema:"maxItems=20"`
	Tax           *pricing.Tax `json:"tax,omitempty"`
	EffectiveFrom *time.Time   `json:"effective_from,omitempty"`
	EffectiveTo   *time.Time   `json:"effective_to,omitempty"`
}

type priceBookInput struct {
	PackageID  ids.ID `json:"package_id" schema:"required"`
	RegionCode string `json:"region_code" schema:"required,pattern=^[A-Z]{2}(-[A-Z0-9]{1,3})?$"`
	ruleInput
}

// validateRule checks the rule, add-ons and tax against one currency.
func validateRule(in ruleInput, currency string) []pricing.Problem {
	ps := pricing.Validate(in.Rule)
	if in.Rule.Currency != currency {
		ps = append(ps, pricing.Problem{Code: "CURRENCY_MISMATCH", Message: "the rule currency must be the price book currency " + currency})
	}
	seen := map[string]bool{}
	for _, a := range in.Addons {
		switch {
		case !keyRE.MatchString(a.Key) || seen[a.Key] || len(a.Name) < 2 || len(a.Name) > 120:
			ps = append(ps, pricing.Problem{Code: "INVALID_ADDON", Message: "add-ons need a unique key and a name"})
		case a.Rule.Currency != currency:
			ps = append(ps, pricing.Problem{Code: "CURRENCY_MISMATCH", Message: "add-on " + a.Key + " must be priced in " + currency})
		case a.Rule.Model != pricing.OneOff && a.Rule.Model != pricing.FixedPerUnit:
			ps = append(ps, pricing.Problem{Code: "INVALID_ADDON", Message: "add-on " + a.Key + " must be ONE_OFF or FIXED_PER_UNIT"})
		default:
			for _, p := range pricing.Validate(a.Rule) {
				ps = append(ps, pricing.Problem{Code: p.Code, Message: "add-on " + a.Key + ": " + p.Message})
			}
		}
		seen[a.Key] = true
	}
	if t := in.Tax; t != nil && (!keyRE.MatchString(t.Code) || t.BasisPoints <= 0 || t.BasisPoints > 5000 || len(t.PolicyRef) < 2 || len(t.PolicyRef) > 120) {
		ps = append(ps, pricing.Problem{Code: "INVALID_TAX", Message: "tax needs a code, 1-5000 basis points and a policy_ref"})
	}
	if in.EffectiveTo != nil && in.EffectiveFrom != nil && !in.EffectiveTo.After(*in.EffectiveFrom) {
		ps = append(ps, pricing.Problem{Code: "INVALID_EFFECTIVE_DATES", Message: "effective_to must be after effective_from"})
	}
	return ps
}

func problemsError(ps []pricing.Problem) error {
	details := make([]apperrors.Detail, 0, len(ps))
	for _, p := range ps {
		details = append(details, apperrors.Detail{Field: "rule", Code: p.Code, Message: p.Message})
	}
	return apperrors.InvalidRequest(ps[0].Message).WithDetails(details...)
}

func fromPrice(r pricing.Rule) *int64 {
	res, err := pricing.Price(r, pricing.Input{Units: max(1, r.MinUnits), Properties: 1, Instances: 1, UnitsPerProperty: 1})
	if err != nil || r.Model == pricing.Percentage {
		return nil
	}
	v := res.GrossMinor
	return &v
}

func (m *Module) insertPBV(ctx context.Context, tx pgx.Tx, book ids.ID, number int, in ruleInput) (PriceVersion, error) {
	v := PriceVersion{ID: ids.New(), Number: number, Rule: in.Rule, Addons: in.Addons, Tax: in.Tax, State: "DRAFT", EffectiveTo: in.EffectiveTo}
	if v.Addons == nil {
		v.Addons = []Addon{}
	}
	v.EffectiveFrom = m.rt.Now()
	if in.EffectiveFrom != nil {
		v.EffectiveFrom = *in.EffectiveFrom
	}
	v.FromPriceMinor = fromPrice(in.Rule)
	rule, _ := json.Marshal(v.Rule)
	addons, _ := json.Marshal(v.Addons)
	var tax []byte
	if v.Tax != nil {
		tax, _ = json.Marshal(v.Tax)
	}
	_, err := tx.Exec(ctx, `INSERT INTO price_book_versions(id,price_book_id,number,rule,addons,tax,from_price_minor,effective_from,effective_to,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		v.ID, book, number, rule, addons, tax, v.FromPriceMinor, v.EffectiveFrom, v.EffectiveTo, domainkit.ActorID(ctx))
	return v, err
}

func (m *Module) listPriceBooks(w http.ResponseWriter, r *http.Request) {
	pkg, err := ids.ParseV7(r.URL.Query().Get("package_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("package_id is required."))
		return
	}
	if _, _, _, err = m.pkg(r.Context(), m.rt.Pool, pkg, false); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list(w, r, m, `SELECT id,package_id,region_code,currency,state,version FROM price_books WHERE package_id=$1 ORDER BY created_at`, func(rows pgx.Rows) (PriceBook, error) {
		var b PriceBook
		return b, rows.Scan(&b.ID, &b.PackageID, &b.RegionCode, &b.Currency, &b.State, &b.Version)
	}, pkg)
}

func (m *Module) createPriceBook(w http.ResponseWriter, r *http.Request) {
	var in priceBookInput
	m.rt.Command(w, r, "catalogue.price_book.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		k, _, o, err := m.pkg(ctx, tx, in.PackageID, true)
		if err == nil {
			err = o.edit()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if k.State == "RETIRED" || !regionRE.MatchString(in.RegionCode) {
			return domainkit.Change{}, apperrors.InvalidRequest("A live package and an ISO 3166-2 region_code are required.")
		}
		if ps := validateRule(in.ruleInput, in.Rule.Currency); len(ps) > 0 {
			return domainkit.Change{}, problemsError(ps)
		}
		b := PriceBook{ID: ids.New(), PackageID: k.ID, RegionCode: in.RegionCode, Currency: in.Rule.Currency, State: "DRAFT", Version: 1}
		if _, err = tx.Exec(ctx, `INSERT INTO price_books(id,package_id,region_code,currency) VALUES($1,$2,$3,$4)`, b.ID, b.PackageID, b.RegionCode, b.Currency); err != nil {
			if database.IsUniqueViolation(err, "") {
				return domainkit.Change{}, apperrors.Conflict("PRICE_BOOK_EXISTS", "This package already has a price book for this region and currency; add a version to it.")
			}
			return domainkit.Change{}, err
		}
		v, err := m.insertPBV(ctx, tx, b.ID, 1, in.ruleInput)
		if err != nil {
			return domainkit.Change{}, err
		}
		b.Versions = []PriceVersion{v}
		return domainkit.Change{Status: http.StatusCreated, Body: b, Audit: &audit.Event{Action: "price_book.created", TargetType: "price_book", TargetID: b.ID}}, nil
	})
}

// book loads a price book with its package and owner.
func (m *Module) book(ctx context.Context, q querier, id ids.ID, lock bool) (PriceBook, Package, ids.ID, owner, error) {
	var b PriceBook
	sql := `SELECT id,package_id,region_code,currency,state,version FROM price_books WHERE id=$1`
	if lock {
		sql += ` FOR UPDATE`
	}
	err := q.QueryRow(ctx, sql, id).Scan(&b.ID, &b.PackageID, &b.RegionCode, &b.Currency, &b.State, &b.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return b, Package{}, ids.Nil, owner{}, apperrors.NotFound("PRICE_BOOK_NOT_FOUND", "Price book not found.")
	}
	if err != nil {
		return b, Package{}, ids.Nil, owner{}, err
	}
	k, profile, o, err := m.pkg(ctx, q, b.PackageID, false)
	if apperrors.CodeOf(err) == "PACKAGE_NOT_FOUND" {
		err = apperrors.NotFound("PRICE_BOOK_NOT_FOUND", "Price book not found.")
	}
	return b, k, profile, o, err
}

func (m *Module) getPriceBook(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "price_book_id")
	var b PriceBook
	if err == nil {
		b, _, _, _, err = m.book(r.Context(), m.rt.Pool, id, false)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT `+pbvCols+` FROM price_book_versions WHERE price_book_id=$1 ORDER BY number`, id)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		v, err := scanPBV(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		b.Versions = append(b.Versions, v)
	}
	domainkit.Data(w, http.StatusOK, b)
}

func (m *Module) newPriceVersion(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "price_book_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in ruleInput
	m.rt.Command(w, r, "catalogue.price_book.version", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		b, _, _, o, err := m.book(ctx, tx, id, true)
		if err == nil {
			err = o.edit()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if b.State == "RETIRED" {
			return domainkit.Change{}, apperrors.Conflict("PRICE_BOOK_RETIRED", "The price book is retired.")
		}
		if ps := validateRule(in, b.Currency); len(ps) > 0 {
			return domainkit.Change{}, problemsError(ps)
		}
		// One open draft at a time: an older draft is discarded by retiring it.
		if _, err = tx.Exec(ctx, `UPDATE price_book_versions SET state='RETIRED' WHERE price_book_id=$1 AND state='DRAFT'`, id); err != nil {
			return domainkit.Change{}, err
		}
		var number int
		if err = tx.QueryRow(ctx, `SELECT max(number)+1 FROM price_book_versions WHERE price_book_id=$1`, id).Scan(&number); err != nil {
			return domainkit.Change{}, err
		}
		v, err := m.insertPBV(ctx, tx, id, number, in)
		if err != nil {
			return domainkit.Change{}, err
		}
		_, err = tx.Exec(ctx, `UPDATE price_books SET version=version+1,updated_at=now() WHERE id=$1`, id)
		return domainkit.Change{Status: http.StatusCreated, Body: v, Audit: &audit.Event{Action: "price_book.version_created", TargetType: "price_book", TargetID: id, Metadata: map[string]any{"number": number}}}, err
	})
}

func (m *Module) previewPrice(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "price_book_id")
	var b PriceBook
	if err == nil {
		b, _, _, _, err = m.book(r.Context(), m.rt.Pool, id, false)
	}
	var in ruleInput
	if err == nil {
		err = decode(w, r, &in)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ps := validateRule(in, b.Currency)
	probe := in.Rule
	probe.NonMonotonicAccepted = true
	drops := pricing.NonMonotonic(probe, 0)
	if ps == nil {
		ps = []pricing.Problem{}
	}
	if drops == nil {
		drops = []int{}
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"valid": len(ps) == 0, "problems": ps, "points": pricing.Preview(probe), "non_monotonic_at": drops, "from_price_minor": fromPrice(probe)})
}

func (m *Module) publishPriceBook(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "price_book_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	m.rt.Command(w, r, "catalogue.price_book.publish", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		b, k, profile, o, err := m.book(ctx, tx, id, true)
		if err == nil {
			err = o.edit()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		v, err := scanPBV(tx.QueryRow(ctx, `SELECT `+pbvCols+` FROM price_book_versions WHERE price_book_id=$1 AND state='DRAFT' ORDER BY number DESC LIMIT 1`, id))
		if err != nil {
			return domainkit.Change{}, apperrors.Conflict("NO_DRAFT", "There is no draft price version to publish.")
		}
		var pkgVersion PackageVersion
		if pkgVersion, err = scanPV(tx.QueryRow(ctx, `SELECT `+pvCols+` FROM package_versions WHERE package_id=$1 AND state='PUBLISHED'`, k.ID)); err != nil || k.State != "PUBLISHED" {
			return domainkit.Change{}, apperrors.Conflict("PACKAGE_NOT_PUBLISHED", "Publish the package before its price book.")
		}
		if err = m.requireVerified(ctx, tx, o); err != nil {
			return domainkit.Change{}, err
		}
		if ps := validateRule(ruleInput{Rule: v.Rule, Addons: v.Addons, Tax: v.Tax}, b.Currency); len(ps) > 0 {
			return domainkit.Change{}, problemsError(ps)
		}
		var capacity bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM capacity_rules WHERE owner_type=$1 AND owner_id=$2 AND active AND service_code=$3 AND property_category=$4 AND region_code=$5)`,
			o.Type, o.ID, pkgVersion.ServiceCode, pkgVersion.PropertyCategory, b.RegionCode).Scan(&capacity); err != nil {
			return domainkit.Change{}, err
		}
		if !capacity {
			return domainkit.Change{}, apperrors.Conflict("NO_CAPACITY", "Publish capacity for this service, property category and region first.")
		}
		if _, err = tx.Exec(ctx, `UPDATE price_book_versions SET state='RETIRED' WHERE price_book_id=$1 AND state='PUBLISHED'`, id); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE price_book_versions SET state='PUBLISHED',published_at=now() WHERE id=$1`, v.ID); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE price_books SET state='PUBLISHED',version=version+1,updated_at=now() WHERE id=$1`, id); err != nil {
			return domainkit.Change{}, err
		}
		if err = m.log(ctx, tx, profile, "PRICE_BOOK", id, &v.ID, "PUBLISHED", ""); err != nil {
			return domainkit.Change{}, err
		}
		v.State = "PUBLISHED"
		ev, err := m.rt.Event(ctx, "property_manager.catalogue.published.v1", "price_book", id, map[string]any{"profile_id": profile, "package_id": k.ID,
			"package_version_id": pkgVersion.ID, "price_book_id": id, "price_book_version_id": v.ID, "service_code": pkgVersion.ServiceCode, "property_category": pkgVersion.PropertyCategory,
			"region_code": b.RegionCode, "currency": b.Currency, "model": string(v.Rule.Model), "interval": v.Rule.Interval, "from_price_minor": v.FromPriceMinor})
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: v, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "price_book.published", TargetType: "price_book", TargetID: id, Metadata: map[string]any{"price_book_version_id": v.ID}}}, nil
	})
}

func (m *Module) retireBook(ctx context.Context, tx pgx.Tx, profile, pkg, book ids.ID, reason string) (events.Envelope, error) {
	if _, err := tx.Exec(ctx, `UPDATE price_book_versions SET state='RETIRED' WHERE price_book_id=$1 AND state IN ('PUBLISHED','DRAFT')`, book); err != nil {
		return events.Envelope{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE price_books SET state='RETIRED',version=version+1,updated_at=now() WHERE id=$1`, book); err != nil {
		return events.Envelope{}, err
	}
	if err := m.log(ctx, tx, profile, "PRICE_BOOK", book, nil, "RETIRED", reason); err != nil {
		return events.Envelope{}, err
	}
	return m.rt.Event(ctx, "property_manager.catalogue.retired.v1", "price_book", book, map[string]any{"profile_id": profile, "package_id": pkg, "price_book_id": book, "reason": reason})
}

func (m *Module) retirePriceBook(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "price_book_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	m.rt.Command(w, r, "catalogue.price_book.retire", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		b, k, profile, o, err := m.book(ctx, tx, id, true)
		if err == nil {
			err = o.edit()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if b.State == "RETIRED" {
			return domainkit.Change{}, apperrors.Conflict("INVALID_TRANSITION", "The price book is already retired.")
		}
		ev, err := m.retireBook(ctx, tx, profile, k.ID, id, "MANAGER_RETIRED")
		if err != nil {
			return domainkit.Change{}, err
		}
		b.State = "RETIRED"
		return domainkit.Change{Body: b, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "price_book.retired", TargetType: "price_book", TargetID: id}}, nil
	})
}
