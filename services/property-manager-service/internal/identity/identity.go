// Package identity owns property manager accounts: registration, sign-in,
// sessions, account status and verification references. Accounts live only
// in property_manager_db; other domains never hold PM accounts.
package identity

import (
	"context"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

const authTag = "00 Auth & Security"

// Module is the identity bounded context.
type Module struct{ rt *domainkit.Runtime }

// New builds the module.
func New(rt *domainkit.Runtime) *Module { return &Module{rt: rt} }

// Routes declares the module's HTTP operations. The account routes are
// currently served by the shared domainkit account authority and are listed
// here (Handler nil) so they stay documented.
func (m *Module) Routes() []api.Route {
	return []api.Route{
		{Method: http.MethodPost, Path: "/auth/register", Audience: api.Public, Tag: authTag, Summary: "Register an account of this domain (no privileged role is self-granted).", Req: legacyRegister{}, Status: 201},
		{Method: http.MethodPost, Path: "/auth/login", Audience: api.Public, Tag: authTag, Summary: "Log in; returns access and refresh tokens.", Req: legacyLogin{}, Status: 200, NoIdempotencyKey: true},
		{Method: http.MethodPost, Path: "/auth/refresh", Audience: api.Public, Tag: authTag, Summary: "Rotate the refresh token (reuse revokes the session).", Req: refreshInput{}, Status: 200, NoIdempotencyKey: true},
		{Method: http.MethodGet, Path: "/me", Audience: api.Actor, Tag: authTag, Summary: "The authenticated account of this domain.", Status: 200},
		{Method: http.MethodPost, Path: "/auth/logout", Audience: api.Actor, Tag: authTag, Summary: "Revoke the current session.", Status: 200},
		{Method: http.MethodPost, Path: "/accounts/{id}/status", Audience: api.Internal, Tag: "_Internal", Summary: "Suspend or reactivate a manager account (business-operations-service, admin-service).", Req: statusInput{}, Status: 200, Handler: m.internalAccountStatus, Callers: "business-operations-service, admin-service"},
	}
}

// Events declares the event types the module produces.
func (m *Module) Events() []api.Event {
	return []api.Event{
		{Type: "property_manager.account.registered.v1", Aggregate: "account", Payload: map[string]any{"account_id": api.UUID, "roles": api.Strs()}, Required: []string{"account_id", "roles"}},
	}
}

type legacyRegister struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
}

type legacyLogin struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type refreshInput struct {
	RefreshToken string `json:"refresh_token"`
}

type statusInput struct {
	Status string `json:"status" schema:"required,enum=ACTIVE|SUSPENDED"`
	Reason string `json:"reason" schema:"required,min=5"`
}

func (m *Module) internalAccountStatus(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A canonical identifier is required."))
		return
	}
	var in statusInput
	m.rt.Command(w, r, "accounts.status", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if len(strings.TrimSpace(in.Reason)) < 5 {
			return domainkit.Change{}, apperrors.InvalidRequest("A reason is required.")
		}
		if err := m.rt.Accounts.SetStatus(ctx, tx, id, in.Status); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: map[string]any{"account_id": id, "status": in.Status}, Audit: &audit.Event{Action: "account.status_changed", TargetType: "account", TargetID: id, Changes: map[string]any{"status": in.Status}, Metadata: map[string]any{"reason": in.Reason}}}, nil
	})
}
