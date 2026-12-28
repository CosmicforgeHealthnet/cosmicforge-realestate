package originfixture

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Canonical adds the canonical schema to an origin database, as the hosted
// service has it.
func Canonical(t *testing.T, db *testkit.Database) {
	t.Helper()
	u, err := url.Parse(db.URL)
	if err != nil {
		t.Fatal("invalid fixture database URL")
	}
	q := u.Query()
	q.Set("search_path", "public")
	u.RawQuery = q.Encode()
	m, err := migrate.Open(u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = migrate.Up(t.Context(), m, migrations.FS); err != nil {
		t.Fatal(err)
	}
}

// Professionals is a LOCAL DOUBLE of the Professional Services passport
// contract. The real process answers the same calls in tests/e2e.
type Professionals struct {
	t          *testing.T
	mu         sync.Mutex
	Components map[ids.ID]passport.Component
	Down       bool
	Client     *httpx.Client
}

// NewProfessionals starts the double.
func NewProfessionals(t *testing.T, tokens httpx.TokenSource) *Professionals {
	p := &Professionals{t: t, Components: map[ids.ID]passport.Component{}}
	srv := httptest.NewServer(p)
	t.Cleanup(srv.Close)
	var err error
	p.Client, err = httpx.NewClient(httpx.ClientConfig{BaseURL: srv.URL, Audience: string(platform.ProfessionalServicesService), Tokens: tokens})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Offer adds a signed record that waits for the holder.
func (p *Professionals) Offer(property passport.Property, kind string, signed time.Time) ids.ID {
	p.mu.Lock()
	defer p.mu.Unlock()
	c := passport.Component{ID: ids.New(), Version: 1, Source: string(property.Source), PropertyRef: property.ID, ReportID: ids.New(), Revision: 1, Kind: kind, Title: "Private title " + kind,
		PublicSummary: "A lawyer searched the title.", Visibility: "OWNER", ManifestDigest: strings.Repeat("ab", 32), State: "PROPOSED", Standing: "CURRENT", Issuer: "Private Chambers", Disciplines: []string{"LAWYER"}, SignedAt: &signed, UpdatedAt: signed}
	p.Components[c.ID] = c
	return c.ID
}

// Change edits a record and returns the event that the real service sends.
func (p *Professionals) Change(id ids.ID, edit func(*passport.Component)) events.Envelope {
	p.mu.Lock()
	defer p.mu.Unlock()
	c := p.Components[id]
	edit(&c)
	c.Version++
	p.Components[id] = c
	e, err := events.New(p.t.Context(), platform.ProfessionalServicesService, passport.Changed, "passport_component", c.ID, map[string]any{"component_id": c.ID, "component_version": c.Version, "source": c.Source, "property_ref": c.PropertyRef, "kind": c.Kind, "state": c.State, "standing": c.Standing})
	if err != nil {
		p.t.Fatal(err)
	}
	return e
}

func (p *Professionals) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/internal/v1/professionals/property-passports/"), "/")
	if p.Down || len(parts) < 2 || r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	if len(parts) == 2 && parts[1] != "offers" && parts[1] != "components" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	reply := func(v any) { _ = json.NewEncoder(w).Encode(map[string]any{"data": v}) }
	list := []passport.Component{}
	for _, c := range p.Components {
		if parts[1] == "offers" && c.State == "PROPOSED" && c.PropertyRef.String() == parts[0] || parts[1] == "components" && c.State != "PROPOSED" && c.Source == r.URL.Query().Get("source") && c.PropertyRef.String() == parts[0] {
			list = append(list, c)
		}
	}
	if len(parts) == 2 {
		reply(map[string]any{"items": list})
		return
	}
	id, _ := ids.ParseV7(parts[2])
	c, ok := p.Components[id]
	if !ok || c.PropertyRef.String() != parts[0] || r.Header.Get("Idempotency-Key") == "" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if parts[3] == "report" {
		reply(map[string]any{"report_id": c.ReportID, "title": c.Title})
		return
	}
	var in passport.Decision
	if json.NewDecoder(r.Body).Decode(&in) != nil || in.Version != c.Version {
		w.WriteHeader(http.StatusConflict)
		return
	}
	c.State = map[string]string{"ACCEPT": "ACCEPTED", "REJECT": "REJECTED", "REVOKE": "REVOKED"}[in.Action]
	c.Visibility = in.Visibility
	c.Version++
	p.Components[id] = c
	reply(c)
}

// Policy sets a publication policy that also covers public listings.
func Policy(t *testing.T, db database.Beginner, p passport.Policy, now time.Time) passport.Policy {
	t.Helper()
	p.Reason, p.DecidedBy, p.DecisionReference = "Test policy for the publication gate", ids.New(), ids.New().String()
	p.EffectiveFrom, p.AppliesToLiveFrom = now, now
	var out passport.Policy
	err := database.WithTx(t.Context(), db, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = passport.SetPolicy(ctx, tx, p, now)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Deliver runs the worker's handler for one event.
func Deliver(t *testing.T, db database.Beginner, e events.Envelope) {
	t.Helper()
	if err := database.WithTx(t.Context(), db, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error { return passport.Handle(ctx, tx, e) }); err != nil {
		t.Fatal(err)
	}
}
