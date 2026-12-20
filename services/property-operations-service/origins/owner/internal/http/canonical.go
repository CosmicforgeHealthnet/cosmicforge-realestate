package http

import (
	"context"
	"net/http"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

type canonicalKey struct{}

type canonicalBinding struct {
	account, session ids.ID
	internal         bool
}

func WithCanonicalSession(ctx context.Context, account, session ids.ID) context.Context {
	return context.WithValue(ctx, canonicalKey{}, canonicalBinding{account: account, session: session})
}

func WithCanonicalCaller(ctx context.Context) context.Context {
	return context.WithValue(ctx, canonicalKey{}, canonicalBinding{internal: true})
}

func canonicalFrom(ctx context.Context) (canonicalBinding, bool) {
	binding, ok := ctx.Value(canonicalKey{}).(canonicalBinding)
	return binding, ok
}

func authenticateGateway(v *serviceauth.Verifier) func(http.Handler) http.Handler {
	return authenticateCanonical(v, serviceauth.HeaderServiceAuthorization, false)
}

func authenticateInternal(v *serviceauth.Verifier) func(http.Handler) http.Handler {
	return authenticateCanonical(v, serviceauth.HeaderAuthorization, true)
}

func authenticateCanonical(v *serviceauth.Verifier, header string, internal bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		original := serviceauth.Authenticate(v, header)(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			binding, bridged := canonicalFrom(r.Context())
			if !bridged {
				original.ServeHTTP(w, r)
				return
			}
			p, ok := serviceauth.PrincipalFrom(r.Context())
			if !ok || p.TokenID == "" || binding.internal != internal ||
				internal && p.Service == platform.APIGateway ||
				!internal && (p.Service != platform.APIGateway || p.Delegation.ActorDomain != platform.DomainPropertyOperations ||
					p.Delegation.ActorID.ValidateV7() != nil || p.Delegation.ActorSessionID.ValidateV7() != nil ||
					binding.account.ValidateV7() != nil || binding.session.ValidateV7() != nil) {
				httpx.WriteError(w, r, apperrors.PermissionDenied("Origin authority is unavailable."))
				return
			}
			ctx := requestcontext.WithCallingService(r.Context(), string(p.Service))
			if internal && p.Delegation.HasActor() {
				ctx = requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(p.Delegation.ActorDomain), ID: p.Delegation.ActorID})
				ctx = requestcontext.WithOrganization(ctx, p.Delegation.OrganizationID)
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
