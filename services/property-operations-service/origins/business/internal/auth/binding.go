package auth

import (
	"context"
	"errors"
	"net/http"
	"time"

	sharedauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/jackc/pgx/v5"
)

type bindingKey struct{}
type binding struct {
	caller                serviceauth.Principal
	method, path, header  string
	account, session, org ids.ID
	signIn                bool
}

// BindGateway and BindInternal are available only inside the Business origin.
// A binding survives one dispatch to the same method, path and caller.
func BindGateway(r *http.Request, account, session, org ids.ID) (context.Context, bool) {
	p, ok := serviceauth.PrincipalFrom(r.Context())
	d := p.Delegation
	if !ok || p.Service != platform.APIGateway || d.ActorDomain != platform.DomainPropertyOperations ||
		d.ActorID.ValidateV7() != nil || d.ActorSessionID.ValidateV7() != nil || d.OrganizationID.ValidateV7() != nil ||
		account.ValidateV7() != nil || session.ValidateV7() != nil || org.ValidateV7() != nil {
		return nil, false
	}
	b := binding{caller: p, method: r.Method, path: r.URL.Path, header: serviceauth.HeaderServiceAuthorization, account: account, session: session, org: org}
	return context.WithValue(r.Context(), bindingKey{}, b), true
}

// BindSignIn carries canonical sign-in and account set-up to this origin's own
// account routes. The session is empty until the person has proven a password;
// it needs no company, and it reaches none of the company routes.
func BindSignIn(r *http.Request, account, session ids.ID) (context.Context, bool) {
	p, ok := serviceauth.PrincipalFrom(r.Context())
	if !ok || p.Service != platform.APIGateway || account.IsZero() != session.IsZero() ||
		!account.IsZero() && (account.ValidateV7() != nil || session.ValidateV7() != nil) {
		return nil, false
	}
	b := binding{caller: p, method: r.Method, path: r.URL.Path, header: serviceauth.HeaderServiceAuthorization, account: account, session: session, signIn: true}
	return context.WithValue(r.Context(), bindingKey{}, b), true
}

func BindInternal(r *http.Request) (context.Context, bool) {
	p, ok := serviceauth.PrincipalFrom(r.Context())
	if !ok || !platform.KnownService(string(p.Service)) || p.Service == platform.APIGateway {
		return nil, false
	}
	b := binding{caller: p, method: r.Method, path: r.URL.Path, header: serviceauth.HeaderAuthorization}
	return context.WithValue(r.Context(), bindingKey{}, b), true
}

// InternalBinding reports a private, already authenticated origin bridge.
// No request parameter or unverified caller can create this marker.
func InternalBinding(ctx context.Context) bool {
	b, ok := ctx.Value(bindingKey{}).(binding)
	p, signed := serviceauth.PrincipalFrom(ctx)
	return ok && signed && b.header == serviceauth.HeaderAuthorization && p == b.caller
}

// GatewayBinding is available only after private in-process dispatch from
// the canonical actor bridge. Network requests cannot set this marker.
func GatewayBinding(ctx context.Context) bool {
	b, ok := ctx.Value(bindingKey{}).(binding)
	return ok && b.header == serviceauth.HeaderServiceAuthorization && !b.signIn
}

func AuthenticateService(v *serviceauth.Verifier, header string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		network := serviceauth.Authenticate(v, header)(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, present := r.Context().Value(bindingKey{}).(binding)
			if !present {
				network.ServeHTTP(w, r)
				return
			}
			p, ok := serviceauth.PrincipalFrom(r.Context())
			if !ok || p != b.caller || p.TokenID == "" || !p.ExpiresAt.After(time.Now()) || header != b.header || r.Method != b.method || r.URL.Path != b.path {
				httpx.WriteError(w, r, apperrors.AuthenticationRequired())
				return
			}
			ctx := requestcontext.WithCallingService(r.Context(), string(p.Service))
			if b.signIn {
				// A canonical actor or workspace has no meaning to this origin.
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
			if p.Delegation.HasActor() {
				ctx = requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(p.Delegation.ActorDomain), ID: p.Delegation.ActorID})
			}
			ctx = requestcontext.WithOrganization(ctx, p.Delegation.OrganizationID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// canonicalActor retains the exact source identity. The regular tenant and
// workforce checks downstream enforce the capability, property and step-up.
func (h *Handler) canonicalActor(w http.ResponseWriter, r *http.Request, next http.Handler) bool {
	b, present := r.Context().Value(bindingKey{}).(binding)
	if !present {
		return false
	}
	if b.header != serviceauth.HeaderServiceAuthorization {
		httpx.WriteError(w, r, apperrors.AuthenticationRequired())
		return true
	}
	if b.signIn {
		h.signInActor(w, r, next, b)
		return true
	}
	var live bool
	err := h.Service.Pool.QueryRow(r.Context(), `SELECT EXISTS (
        SELECT FROM business_sessions s
        JOIN business_accounts a ON a.id=s.account_id
        JOIN staff_memberships m ON m.account_id=s.account_id AND m.organisation_id=s.organisation_id
        JOIN organisations o ON o.id=s.organisation_id
        WHERE s.account_id=$1 AND s.id=$2 AND s.organisation_id=$3 AND a.status='ACTIVE'
        AND s.revoked_at IS NULL AND s.expires_at>statement_timestamp() AND o.state<>'CLOSED'
        AND m.status='ACTIVE' AND m.effective_at<=statement_timestamp()
        AND (m.expires_at IS NULL OR m.expires_at>statement_timestamp())
        AND ((s.mfa_at IS NOT NULL AND s.mfa_at<=statement_timestamp()) OR NOT EXISTS (
            SELECT FROM business_mfa_methods mfa WHERE mfa.account_id=a.id AND mfa.status='ACTIVE'))
        )`, b.account, b.session, b.org).Scan(&live)
	if err != nil {
		httpx.WriteError(w, r, apperrors.Internal(err))
		return true
	}
	if !live {
		httpx.WriteError(w, r, apperrors.PermissionDenied("Business session or membership unavailable."))
		return true
	}
	actor := sharedauth.Principal{Domain: platform.DomainBusinessOperations, Issuer: string(platform.BusinessOperationsService), ActorID: b.account, SessionID: b.session, OrganizationID: b.org}
	ctx := context.WithValue(r.Context(), principalKey{}, actor)
	ctx = requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(actor.Domain), ID: actor.ActorID})
	ctx = requestcontext.WithOrganization(ctx, actor.OrganizationID)
	next.ServeHTTP(w, r.WithContext(ctx))
	return true
}

// signInActor admits the person's own account session, whatever company it is
// for, so that they can finish set-up or confirm their second factor.
func (h *Handler) signInActor(w http.ResponseWriter, r *http.Request, next http.Handler, b binding) {
	if b.account.IsZero() {
		httpx.WriteError(w, r, apperrors.AuthenticationRequired())
		return
	}
	var org *ids.ID
	err := h.Service.Pool.QueryRow(r.Context(), `SELECT s.organisation_id FROM business_sessions s JOIN business_accounts a ON a.id=s.account_id
        WHERE s.account_id=$1 AND s.id=$2 AND a.status='ACTIVE' AND s.revoked_at IS NULL AND s.expires_at>statement_timestamp()`, b.account, b.session).Scan(&org)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteError(w, r, apperrors.AuthenticationRequired())
		return
	}
	if err != nil {
		httpx.WriteError(w, r, apperrors.Internal(err))
		return
	}
	actor := sharedauth.Principal{Domain: platform.DomainBusinessOperations, Issuer: string(platform.BusinessOperationsService), ActorID: b.account, SessionID: b.session}
	if org != nil {
		actor.OrganizationID = *org
	}
	ctx := context.WithValue(r.Context(), principalKey{}, actor)
	ctx = requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(actor.Domain), ID: actor.ActorID})
	ctx = requestcontext.WithOrganization(ctx, actor.OrganizationID)
	next.ServeHTTP(w, r.WithContext(ctx))
}
