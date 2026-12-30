package market

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// mediaLink asks Media for a short-lived link to a file this service may read.
func (s *Service) mediaLink(ctx context.Context, id ids.ID, purpose string) (json.RawMessage, error) {
	if s.RT.Media == nil {
		return nil, apperrors.Unavailable("Media is not configured.")
	}
	v := requestcontext.From(ctx)
	v.Actor, v.OrganizationID = requestcontext.Actor{}, ids.Nil
	var out struct{ Data json.RawMessage }
	if err := s.RT.Media.Do(requestcontext.With(ctx, v), httpx.Request{Method: http.MethodPost, Path: "/internal/v1/media/" + id.String() + "/download-url", Body: map[string]string{"purpose": purpose}}, &out); err != nil {
		return nil, httpx.ToAppError(err)
	}
	return out.Data, nil
}

// remember keeps the last places and searches of a person who allows it.
func (s *Service) remember(ctx context.Context, account ids.ID, kind string, property ids.ID, f map[string]string) error {
	key := property.String()
	var filters []byte
	var ref *ids.ID
	if kind == "SEARCH" {
		filters, _ = json.Marshal(f)
		key = security.SHA256Hex(filters)[:32]
	} else {
		ref = &property
	}
	_, err := s.RT.Pool.Exec(ctx, `WITH allowed AS (SELECT 1 FROM domain_accounts a LEFT JOIN market_preferences p ON p.account_id=a.id WHERE a.id=$1 AND coalesce(p.personalisation,true)),
 kept AS (INSERT INTO market_recent(account_id,kind,key,property_id,filters) SELECT $1,$2,$3,$4,$5 FROM allowed ON CONFLICT (account_id,kind,key) DO UPDATE SET seen_at=now() RETURNING 1)
 DELETE FROM market_recent WHERE account_id=$1 AND kind=$2 AND seen_at<=(SELECT seen_at FROM market_recent WHERE account_id=$1 AND kind=$2 ORDER BY seen_at DESC OFFSET 49 LIMIT 1)`, account, kind, key, ref, filters)
	return err
}

func (s *Service) recent(w http.ResponseWriter, r *http.Request) {
	private(w)
	account := domainkit.ActorID(r.Context())
	viewed, err := cards(r.Context(), s.RT.Pool, `SELECT `+cardFields+` FROM market_recent v JOIN market_properties p ON p.id=v.property_id WHERE v.account_id=$1 AND v.kind='VIEW' ORDER BY v.seen_at DESC LIMIT 50`, account)
	var searches []json.RawMessage
	if err == nil {
		var rows pgx.Rows
		if rows, err = s.RT.Pool.Query(r.Context(), `SELECT jsonb_build_object('filters',filters,'at',seen_at) FROM market_recent WHERE account_id=$1 AND kind='SEARCH' ORDER BY seen_at DESC LIMIT 50`, account); err == nil {
			searches, err = pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
		}
	}
	if searches == nil {
		searches = []json.RawMessage{}
	}
	s.reply(w, r, map[string]any{"viewed": viewed, "searches": searches}, err)
}

func (s *Service) forgetRecent(w http.ResponseWriter, r *http.Request) {
	s.RT.Command(w, r, "market.recent.forget", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		account := domainkit.ActorID(ctx)
		_, err := tx.Exec(ctx, `DELETE FROM market_recent WHERE account_id=$1`, account)
		return domainkit.Change{Body: map[string]any{"forgotten": true}, Audit: &audit.Event{Action: "market.recent.forgotten", TargetType: "account", TargetID: account}}, err
	})
}

// ---------------------------------------------------------------- preferences

// Preferences are what a person says they look for, and whether Marketplace
// may use it and their recent views to suggest places.
type Preferences struct {
	Personalisation bool              `json:"personalisation"`
	LowData         bool              `json:"low_data"`
	Preferences     map[string]string `json:"preferences"`
	Version         int64             `json:"version"`
}

func (s *Service) loadPreferences(ctx context.Context, account ids.ID) (Preferences, error) {
	p := Preferences{Personalisation: true, Preferences: map[string]string{}}
	err := s.RT.Pool.QueryRow(ctx, `SELECT personalisation,low_data,preferences,version FROM market_preferences WHERE account_id=$1`, account).Scan(&p.Personalisation, &p.LowData, &p.Preferences, &p.Version)
	if err != nil && err != pgx.ErrNoRows {
		return p, err
	}
	return p, nil
}

func (s *Service) preferences(w http.ResponseWriter, r *http.Request) {
	private(w)
	p, err := s.loadPreferences(r.Context(), domainkit.ActorID(r.Context()))
	s.reply(w, r, p, err)
}

func (s *Service) setPreferences(w http.ResponseWriter, r *http.Request) {
	var in Preferences
	s.RT.Command(w, r, "market.preferences.set", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.Preferences == nil {
			in.Preferences = map[string]string{}
		}
		if _, err := build(in.Preferences); err != nil {
			return domainkit.Change{}, err
		}
		account := domainkit.ActorID(ctx)
		var version int64
		err := tx.QueryRow(ctx, `INSERT INTO market_preferences(account_id,personalisation,low_data,preferences) SELECT $1,$2,$3,$4 WHERE $5=0
 ON CONFLICT (account_id) DO NOTHING RETURNING version`, account, in.Personalisation, in.LowData, in.Preferences, in.Version).Scan(&version)
		if err == pgx.ErrNoRows {
			err = tx.QueryRow(ctx, `UPDATE market_preferences SET personalisation=$2,low_data=$3,preferences=$4,version=version+1,updated_at=now() WHERE account_id=$1 AND version=$5 RETURNING version`, account, in.Personalisation, in.LowData, in.Preferences, in.Version).Scan(&version)
		}
		if err == pgx.ErrNoRows {
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "Your preferences changed on another device. Read them again.")
		}
		if err == nil && !in.Personalisation {
			_, err = tx.Exec(ctx, `DELETE FROM market_recent WHERE account_id=$1`, account)
		}
		in.Version = version
		return domainkit.Change{Body: in, Audit: &audit.Event{Action: "market.preferences.changed", TargetType: "account", TargetID: account, Metadata: map[string]any{"personalisation": in.Personalisation}}}, err
	})
}

// recommended suggests places by fixed rules that are told to the reader.
func (s *Service) recommended(w http.ResponseWriter, r *http.Request) {
	private(w)
	ctx, account := r.Context(), domainkit.ActorID(r.Context())
	p, err := s.loadPreferences(ctx, account)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if !p.Personalisation {
		domainkit.Data(w, http.StatusOK, map[string]any{"personalised": false, "items": []Card{}, "basis": []string{}, "note": "You switched suggestions off."})
		return
	}
	basis := []string{}
	items := []Card{}
	if len(p.Preferences) > 0 {
		if items, _, _, err = s.find(ctx, p.Preferences, "", "", 20, nil); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		basis = append(basis, "YOUR_PREFERENCES")
	}
	if len(items) < 20 {
		more, err := cards(ctx, s.RT.Pool, `WITH seen AS (SELECT p.journey,p.deal,p.currency,lower(p.city) city,avg(p.price_minor) price,count(*) n FROM market_recent v JOIN market_properties p ON p.id=v.property_id WHERE v.account_id=$1 AND v.kind='VIEW' GROUP BY 1,2,3,4 ORDER BY n DESC LIMIT 3)
 SELECT `+cardFields+` FROM market_properties p JOIN seen ON seen.journey=p.journey AND seen.deal=p.deal AND seen.currency=p.currency AND seen.city=lower(p.city) WHERE `+live+` AND p.price_minor<=seen.price*1.2 AND NOT EXISTS (SELECT 1 FROM market_recent v WHERE v.account_id=$1 AND v.property_id=p.id)
 ORDER BY seen.n DESC,p.published_at DESC NULLS LAST,p.id DESC LIMIT 20`, account)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		for _, c := range more {
			if len(items) < 20 && !slices.ContainsFunc(items, func(x Card) bool { return x.ID == c.ID }) {
				c.Reasons = []string{"similar_to_viewed"}
				items = append(items, c)
			}
		}
		if len(more) > 0 {
			basis = append(basis, "PLACES_YOU_VIEWED")
		}
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"personalised": true, "items": items, "basis": basis, "note": "Chosen by your preferences and recent views with fixed rules. You can forget the views or switch this off."})
}

// ---------------------------------------------------------------- saved places

// SavedPlace is a place a person keeps, as it is offered now.
type SavedPlace struct {
	Card
	Note      string    `json:"note" db:"note"`
	Alerts    []string  `json:"alerts" db:"alerts"`
	SavedAt   time.Time `json:"saved_at" db:"saved_at"`
	PriceThen *int64    `json:"price_when_saved_minor" db:"price_then"`
}

// SaveInput keeps a place.
type SaveInput struct {
	Note   string   `json:"note" schema:"max=1000"`
	Alerts []string `json:"alerts" schema:"enum=PRICE_DROP|AVAILABLE_AGAIN|NEWLY_VERIFIED"`
}

// ReadInput marks alerts as read.
type ReadInput struct {
	Alerts []ids.ID `json:"alert_ids"`
	All    bool     `json:"all"`
}

var propertyAlerts = []string{"PRICE_DROP", "AVAILABLE_AGAIN", "NEWLY_VERIFIED"}
var searchAlerts = []string{"NEW", "PRICE_DROP", "AVAILABLE_AGAIN", "NEWLY_VERIFIED"}

func validAlerts(v, allowed []string) ([]string, error) {
	out := []string{}
	for _, x := range v {
		if !slices.Contains(allowed, x) {
			return nil, bad("alerts", "alerts may be "+strings.Join(allowed, ", ")+".")
		}
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out, nil
}

func (s *Service) savedProperties(w http.ResponseWriter, r *http.Request) {
	private(w)
	rows, err := s.RT.Pool.Query(r.Context(), `SELECT `+cardFields+`,v.note,v.alerts,v.created_at AS saved_at,v.price_minor AS price_then FROM market_saved_properties v JOIN market_properties p ON p.id=v.property_id WHERE v.account_id=$1 ORDER BY v.created_at DESC,p.id DESC LIMIT 200`, domainkit.ActorID(r.Context()))
	out := []SavedPlace{}
	if err == nil {
		out, err = pgx.CollectRows(rows, pgx.RowToStructByNameLax[SavedPlace])
	}
	if out == nil {
		out = []SavedPlace{}
	}
	s.reply(w, r, map[string]any{"items": out}, err)
}

func (s *Service) saveProperty(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in SaveInput
	s.RT.Command(w, r, "market.property.save", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.Alerts == nil {
			in.Alerts = []string{"PRICE_DROP", "AVAILABLE_AGAIN"}
		}
		alerts, err := validAlerts(in.Alerts, propertyAlerts)
		if err != nil || len(in.Note) > 1000 {
			return domainkit.Change{}, apperrors.InvalidRequest("Keep the note under 1000 characters and choose known alerts.")
		}
		p, err := s.load(ctx, tx, id)
		if err != nil {
			return domainkit.Change{}, err
		}
		account := domainkit.ActorID(ctx)
		var n int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM market_saved_properties WHERE account_id=$1 AND property_id<>$2`, account, id).Scan(&n); err != nil {
			return domainkit.Change{}, err
		}
		if n >= 200 {
			return domainkit.Change{}, apperrors.Conflict("LIST_FULL", "Remove a place before you save another.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO market_saved_properties(account_id,property_id,note,alerts,price_minor) VALUES($1,$2,$3,$4,$5) ON CONFLICT (account_id,property_id) DO UPDATE SET note=excluded.note,alerts=excluded.alerts`, account, id, in.Note, alerts, p.PriceMinor)
		return domainkit.Change{Body: map[string]any{"property_id": id, "note": in.Note, "alerts": alerts}, Audit: &audit.Event{Action: "market.property.saved", TargetType: "market_property", TargetID: id}}, err
	})
}

func (s *Service) unsaveProperty(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	s.RT.Command(w, r, "market.property.unsave", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		_, err := tx.Exec(ctx, `DELETE FROM market_saved_properties WHERE account_id=$1 AND property_id=$2`, domainkit.ActorID(ctx), id)
		return domainkit.Change{Body: map[string]any{"removed": true}, Audit: &audit.Event{Action: "market.property.unsaved", TargetType: "market_property", TargetID: id}}, err
	})
}

// ---------------------------------------------------------------- saved searches

// SavedSearch is a search that a person keeps, with the alerts they want.
type SavedSearch struct {
	ID        ids.ID            `json:"id"`
	Name      string            `json:"name"`
	Filters   map[string]string `json:"filters"`
	Alerts    []string          `json:"alerts"`
	Version   int64             `json:"version"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
}

const searchFields = `id,name,filters,alerts,version,created_at,updated_at`

func (s *Service) savedSearches(w http.ResponseWriter, r *http.Request) {
	private(w)
	rows, err := s.RT.Pool.Query(r.Context(), `SELECT `+searchFields+` FROM market_saved_searches WHERE account_id=$1 ORDER BY id DESC`, domainkit.ActorID(r.Context()))
	out := []SavedSearch{}
	if err == nil {
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[SavedSearch])
	}
	if out == nil {
		out = []SavedSearch{}
	}
	s.reply(w, r, map[string]any{"items": out}, err)
}

// SearchInput is a search to keep. Dates cannot be combined with alerts.
type SearchInput struct {
	Name    string            `json:"name" schema:"required,max=120"`
	Filters map[string]string `json:"filters"`
	Alerts  []string          `json:"alerts" schema:"enum=NEW|PRICE_DROP|AVAILABLE_AGAIN|NEWLY_VERIFIED"`
	Version int64             `json:"version"`
}

func (in *SearchInput) check() error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 120 || len(in.Filters) == 0 {
		return apperrors.InvalidRequest("A name of up to 120 characters and at least one filter are required.")
	}
	var err error
	if in.Alerts, err = validAlerts(in.Alerts, searchAlerts); err != nil {
		return err
	}
	if in.Filters["check_in"] != "" && len(in.Alerts) > 0 {
		return bad("alerts", "Alerts do not work with fixed dates. Save the search without dates.")
	}
	_, err = build(in.Filters)
	return err
}

func (s *Service) saveSearch(w http.ResponseWriter, r *http.Request) {
	var in SearchInput
	s.RT.Command(w, r, "market.search.save", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if err := in.check(); err != nil {
			return domainkit.Change{}, err
		}
		account := domainkit.ActorID(ctx)
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM market_saved_searches WHERE account_id=$1`, account).Scan(&n); err != nil {
			return domainkit.Change{}, err
		}
		if n >= 50 {
			return domainkit.Change{}, apperrors.Conflict("LIST_FULL", "Delete a saved search before you add another.")
		}
		rows, err := tx.Query(ctx, `INSERT INTO market_saved_searches(id,account_id,name,filters,alerts,seen_change) VALUES($1,$2,$3,$4,$5,(SELECT coalesce(max(id),0) FROM market_property_changes)) RETURNING `+searchFields, ids.New(), account, in.Name, in.Filters, in.Alerts)
		if err != nil {
			return domainkit.Change{}, err
		}
		out, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[SavedSearch])
		return domainkit.Change{Status: http.StatusCreated, Body: out, Audit: &audit.Event{Action: "market.search.saved", TargetType: "saved_search", TargetID: out.ID}}, err
	})
}

func (s *Service) changeSearch(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in SearchInput
	s.RT.Command(w, r, "market.search.change", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if err := in.check(); err != nil {
			return domainkit.Change{}, err
		}
		rows, err := tx.Query(ctx, `UPDATE market_saved_searches SET name=$3,filters=$4,alerts=$5,seen_change=CASE WHEN alerts='{}' OR filters<>$4 THEN (SELECT coalesce(max(id),0) FROM market_property_changes) ELSE seen_change END,version=version+1,updated_at=now() WHERE id=$1 AND account_id=$2 AND version=$6 RETURNING `+searchFields,
			id, domainkit.ActorID(ctx), in.Name, in.Filters, in.Alerts, in.Version)
		if err != nil {
			return domainkit.Change{}, err
		}
		out, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[SavedSearch])
		if err == pgx.ErrNoRows {
			return domainkit.Change{}, s.missing(ctx, tx, "market_saved_searches", id)
		}
		return domainkit.Change{Body: out, Audit: &audit.Event{Action: "market.search.changed", TargetType: "saved_search", TargetID: id}}, err
	})
}

// missing tells a changed record of this person from one that is not theirs.
func (s *Service) missing(ctx context.Context, tx pgx.Tx, table string, id ids.ID) error {
	var there bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM `+table+` WHERE id=$1 AND account_id=$2)`, id, domainkit.ActorID(ctx)).Scan(&there); err != nil {
		return err
	}
	if there {
		return apperrors.Conflict("VERSION_CONFLICT", "This changed since you read it. Read it again.")
	}
	return apperrors.NotFound("NOT_FOUND", "This does not exist.")
}

func (s *Service) deleteSearch(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	s.RT.Command(w, r, "market.search.delete", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		tag, err := tx.Exec(ctx, `DELETE FROM market_saved_searches WHERE id=$1 AND account_id=$2`, id, domainkit.ActorID(ctx))
		if err == nil && tag.RowsAffected() == 0 {
			err = apperrors.NotFound("NOT_FOUND", "This does not exist.")
		}
		return domainkit.Change{Body: map[string]any{"removed": true}, Audit: &audit.Event{Action: "market.search.deleted", TargetType: "saved_search", TargetID: id}}, err
	})
}

// ---------------------------------------------------------------- alerts

// Alert is one thing a customer should know.
type Alert struct {
	ID          ids.ID          `json:"id"`
	Kind        string          `json:"kind"`
	PropertyID  *ids.ID         `json:"property_id"`
	SubjectKind string          `json:"subject_kind"`
	SubjectID   *ids.ID         `json:"subject_id"`
	Title       string          `json:"title"`
	Detail      json.RawMessage `json:"detail"`
	Delivery    string          `json:"push_state"`
	ReadAt      *time.Time      `json:"read_at"`
	CreatedAt   time.Time       `json:"created_at"`
}

func (s *Service) alerts(w http.ResponseWriter, r *http.Request) {
	private(w)
	q := r.URL.Query()
	limit, err := limitOf(q.Get("limit"), 50, 100)
	var before *ids.ID
	if v := q.Get("cursor"); err == nil && v != "" {
		id, bad := ids.ParseV7(v)
		if bad != nil {
			err = apperrors.InvalidRequest("This cursor cannot be read.")
		}
		before = &id
	}
	out := []Alert{}
	var unread int64
	if err == nil {
		var rows pgx.Rows
		if rows, err = s.RT.Pool.Query(r.Context(), `SELECT id,kind,property_id,subject_kind,subject_id,title,detail,push_state,read_at,created_at FROM market_alerts WHERE account_id=$1 AND ($2::uuid IS NULL OR id<$2) AND (NOT $3 OR read_at IS NULL) ORDER BY id DESC LIMIT $4`, domainkit.ActorID(r.Context()), before, q.Get("unread") == "true", limit); err == nil {
			out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Alert])
		}
	}
	if err == nil {
		err = s.RT.Pool.QueryRow(r.Context(), `SELECT count(*) FROM market_alerts WHERE account_id=$1 AND read_at IS NULL`, domainkit.ActorID(r.Context())).Scan(&unread)
	}
	next := ""
	if len(out) == limit {
		next = out[limit-1].ID.String()
	}
	if out == nil {
		out = []Alert{}
	}
	s.reply(w, r, map[string]any{"items": out, "unread": unread, "next_cursor": next}, err)
}

func (s *Service) readAlerts(w http.ResponseWriter, r *http.Request) {
	var in ReadInput
	s.RT.Command(w, r, "market.alerts.read", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if len(in.Alerts) > 200 || !in.All && len(in.Alerts) == 0 {
			return domainkit.Change{}, apperrors.InvalidRequest("Name up to 200 alerts, or all.")
		}
		tag, err := tx.Exec(ctx, `UPDATE market_alerts SET read_at=now() WHERE account_id=$1 AND read_at IS NULL AND ($2 OR id=ANY($3))`, domainkit.ActorID(ctx), in.All, in.Alerts)
		return domainkit.Change{Body: map[string]any{"read": tag.RowsAffected()}}, err
	})
}

// raise stores an alert once. push says whether it also goes to the phone.
func raise(ctx context.Context, tx pgx.Tx, account ids.ID, kind, key string, property *ids.ID, subject string, record *ids.ID, title string, detail map[string]any, push bool) error {
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO market_alerts(id,account_id,kind,dedupe_key,property_id,subject_kind,subject_id,title,detail,push_state,next_attempt) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,CASE WHEN $10 THEN 'PENDING' ELSE 'SKIPPED' END,CASE WHEN $10 THEN now() END) ON CONFLICT (account_id,dedupe_key) DO NOTHING`,
		ids.New(), account, kind, key, property, subject, record, title, raw, push)
	return err
}

type change struct {
	ID       int64
	Property ids.ID
	Kinds    []string
	Title    string
	Currency string
	Price    *int64
	Before   *int64
}

const changeFields = `c.id,c.property_id,c.kinds,p.title,c.currency,c.price_minor,c.price_before`

// SweepAlerts turns changes of places into alerts for the people who saved
// the place or a search that it fits. A person gets one alert per change.
func (s *Service) SweepAlerts(ctx context.Context) error {
	if err := s.alertSaved(ctx); err != nil {
		return err
	}
	return s.alertSearches(ctx)
}

func (s *Service) alertSaved(ctx context.Context) error {
	return inTx(ctx, s, func(ctx context.Context, tx pgx.Tx) error {
		var done bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended('market.saved.alerts',0))`).Scan(&done); err != nil || !done {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+changeFields+` FROM market_property_changes c JOIN market_properties p ON p.id=c.property_id WHERE c.id>(SELECT last_change FROM market_alert_progress) ORDER BY c.id LIMIT 200`)
		if err != nil {
			return err
		}
		due, err := pgx.CollectRows(rows, pgx.RowToStructByPos[change])
		if err != nil || len(due) == 0 {
			return err
		}
		for _, c := range due {
			for _, kind := range c.Kinds {
				if !slices.Contains(propertyAlerts, kind) {
					continue
				}
				rows, err := tx.Query(ctx, `SELECT account_id FROM market_saved_properties v JOIN domain_accounts a ON a.id=v.account_id WHERE v.property_id=$1 AND $2=ANY(v.alerts) AND a.status='ACTIVE'`, c.Property, kind)
				if err != nil {
					return err
				}
				people, err := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
				if err != nil {
					return err
				}
				for _, person := range people {
					if err = raise(ctx, tx, person, kind, c.key(kind), &c.Property, "saved_property", &c.Property, c.Title, c.detail(), true); err != nil {
						return err
					}
				}
			}
		}
		_, err = tx.Exec(ctx, `UPDATE market_alert_progress SET last_change=$1,updated_at=now()`, due[len(due)-1].ID)
		return err
	})
}

func (c change) key(kind string) string {
	return "change:" + c.Property.String() + ":" + kind + ":" + itoa(c.ID)
}

func (c change) detail() map[string]any {
	return map[string]any{"currency": c.Currency, "price_minor": c.Price, "price_before_minor": c.Before}
}

func (s *Service) alertSearches(ctx context.Context) error {
	rows, err := s.RT.Pool.Query(ctx, `SELECT v.id FROM market_saved_searches v JOIN domain_accounts a ON a.id=v.account_id WHERE v.alerts<>'{}' AND a.status='ACTIVE' AND v.seen_change<(SELECT coalesce(max(id),0) FROM market_property_changes) ORDER BY v.seen_change,v.id LIMIT 200`)
	if err != nil {
		return err
	}
	due, err := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if err != nil {
		return err
	}
	for _, id := range due {
		if err = inTx(ctx, s, func(ctx context.Context, tx pgx.Tx) error { return s.alertSearch(ctx, tx, id) }); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) alertSearch(ctx context.Context, tx pgx.Tx, id ids.ID) error {
	var account ids.ID
	var filters map[string]string
	var alerts []string
	var name string
	var seen, top int64
	err := tx.QueryRow(ctx, `SELECT account_id,name,filters,alerts,seen_change,(SELECT coalesce(max(id),0) FROM (SELECT id FROM market_property_changes WHERE id>v.seen_change ORDER BY id LIMIT 500) x) FROM market_saved_searches v WHERE id=$1 FOR UPDATE SKIP LOCKED`, id).Scan(&account, &name, &filters, &alerts, &seen, &top)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil || top <= seen {
		return err
	}
	w, err := build(filters)
	if err == nil {
		w.add("c.id>%s AND c.id<=%s AND c.kinds&&%s::text[]", seen, top, alerts)
		rows, err := tx.Query(ctx, `SELECT `+changeFields+` FROM market_property_changes c JOIN market_properties p ON p.id=c.property_id WHERE `+w.sql()+` ORDER BY c.id LIMIT 20`, w.args...)
		if err != nil {
			return err
		}
		found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[change])
		if err != nil {
			return err
		}
		for _, c := range found {
			for _, kind := range c.Kinds {
				if slices.Contains(alerts, kind) {
					d := c.detail()
					d["search"] = name
					if err = raise(ctx, tx, account, kind, c.key(kind), &c.Property, "saved_search", &id, c.Title, d, true); err != nil {
						return err
					}
					break
				}
			}
		}
	}
	// A filter that no longer exists must not stop the others.
	_, err = tx.Exec(ctx, `UPDATE market_saved_searches SET seen_change=$2 WHERE id=$1`, id, top)
	return err
}

// SweepPushes hands alerts to Notifications and follows their delivery.
func (s *Service) SweepPushes(ctx context.Context) error {
	if _, err := s.RT.Pool.Exec(ctx, `UPDATE market_alerts SET next_attempt=NULL,push_state=CASE WHEN push_state='ACCEPTED' THEN 'UNKNOWN' ELSE 'EXPIRED' END WHERE next_attempt<=now() AND (created_at<now()-interval '24 hours' OR attempts>=20)`); err != nil {
		return err
	}
	if s.Notifications == nil {
		return nil
	}
	rows, err := s.RT.Pool.Query(ctx, `WITH due AS (SELECT id FROM market_alerts WHERE next_attempt<=now() ORDER BY next_attempt,id LIMIT 50 FOR UPDATE SKIP LOCKED)
 UPDATE market_alerts a SET attempts=attempts+1,next_attempt=now()+CASE WHEN push_state='ACCEPTED' THEN interval '1 minute' ELSE interval '30 seconds'*power(2,least(attempts,7)) END FROM due WHERE a.id=due.id RETURNING a.id,a.account_id,a.subject_kind,a.kind,a.notification_id`)
	if err != nil {
		return err
	}
	type push struct {
		ID, Account   ids.ID
		Subject, Kind string
		Notification  *ids.ID
	}
	due, err := pgx.CollectRows(rows, pgx.RowToStructByPos[push])
	if err != nil {
		return err
	}
	for _, p := range due {
		template, category := "marketplace.property_update", "TRANSACTIONAL"
		if p.Subject == "saved_property" || p.Subject == "saved_search" {
			template, category = "marketplace.property_match", "ACTIVITY"
		}
		state, id := domainkit.PushReceipt(requestcontext.WithRequestID(ctx, ids.New().String()), s.Notifications, platform.MarketplaceService, p.Account, "market-alert:"+p.ID.String(), template, category, p.Notification)
		if state == "" {
			continue
		}
		if _, err = s.RT.Pool.Exec(ctx, `UPDATE market_alerts SET push_state=$2,notification_id=$3,next_attempt=CASE WHEN $2='ACCEPTED' THEN coalesce(next_attempt,now()) END WHERE id=$1`, p.ID, state, id); err != nil {
			return err
		}
	}
	return nil
}
