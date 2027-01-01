// Package market is the property side of Marketplace: finding a place, the
// customer's own lists and alerts, and the way from a request to a tenancy or
// a purchase. Owners and companies stay the authority for what they offer and
// decide; this package shows their current answer and carries the customer's.
package market

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/apischema"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Service serves the property side of Marketplace.
type Service struct {
	RT *domainkit.Runtime
	// Properties is a signed client of Property Operations (nil: only what
	// Marketplace already knows can be read, and nothing can be requested).
	Properties *httpx.Client
	// Notifications sends the pushes that go with alerts (nil: alerts stay in
	// the application).
	Notifications *httpx.Client
	// Verification checks identities and companies (nil: no check can start).
	Verification *httpx.Client
	// Payments moves money (nil: a project can be planned, not paid).
	Payments *httpx.Client
	// Cashier knows the customer's wallet and the fees in force.
	Cashier Cashier
	// Partners are the connected finance and insurance partners by name. There
	// is none until credentials are configured.
	Partners map[string]Partner
}

const (
	personalPrefix = "/internal/v1/property-operations/personal"
	companyPrefix  = "/internal/v1/property-operations/business"
	deskPrefix     = "/internal/v1/property-operations/desk"
)

func pathID(r *http.Request, name string) (ids.ID, error) {
	id, err := ids.ParseV7(chi.URLParam(r, name))
	if err != nil {
		return id, apperrors.InvalidRequest("A valid identifier is required.")
	}
	return id, nil
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func inTx(ctx context.Context, s *Service, fn func(ctx context.Context, tx pgx.Tx) error) error {
	return database.WithTx(ctx, s.RT.Pool, database.TxOptions{}, fn)
}

func private(w http.ResponseWriter) { w.Header().Set("Cache-Control", "private, no-store") }

func (s *Service) reply(w http.ResponseWriter, r *http.Request, v any, err error) {
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, apischema.Filled(v))
}

// call reads or changes something at Property Operations for a customer. A
// company call names the company too; a public read names nobody.
func (s *Service) call(ctx context.Context, actor, org ids.ID, method, path, key string, body, out any) error {
	if s.Properties == nil {
		return apperrors.Unavailable("Property Operations is not configured.")
	}
	v := requestcontext.From(ctx)
	v.Actor, v.OrganizationID = requestcontext.Actor{}, org
	if !actor.IsZero() {
		v.Actor = requestcontext.Actor{Domain: string(platform.DomainMarketplace), ID: actor}
	}
	req := httpx.Request{Method: method, Path: path, Body: body, IdempotencyKey: key}
	if u, err := url.Parse(path); err == nil && u.RawQuery != "" {
		req.Path, req.Query = u.Path, u.Query()
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := s.Properties.Do(requestcontext.With(ctx, v), req, &env); err != nil {
		return httpx.ToAppError(err)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(env.Data, out); err != nil {
		return apperrors.Unavailable("Property Operations gave an answer that cannot be read.")
	}
	return nil
}

// refused tells a final answer from an outage. Only a final answer may
// change what customers see.
func refused(err error) bool {
	var e *apperrors.Error
	return errors.As(err, &e) && (e.Status == http.StatusNotFound || e.Status == http.StatusConflict || e.Status == http.StatusForbidden || e.Status == http.StatusUnprocessableEntity)
}

// remoteKey gives the same key for a repeated request and never reveals the
// customer's own key to another service.
func remoteKey(account ids.ID, scope, path, key string) string {
	return "mk-" + security.SHA256Hex([]byte(account.String() + "\x00" + scope + "\x00" + path + "\x00" + key))[:48]
}
