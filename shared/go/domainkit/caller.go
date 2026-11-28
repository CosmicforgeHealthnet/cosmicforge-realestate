package domainkit

import (
	"context"
	"slices"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// RequireCaller admits an internal request only from one of the allowed
// services. The service-wide internal allow-list admits every service that
// may call any internal route; a route whose effect belongs to fewer callers
// narrows it here (a route's documented Callers are not enforced on their
// own).
func RequireCaller(ctx context.Context, allowed ...platform.Service) (serviceauth.Principal, error) {
	p, ok := serviceauth.PrincipalFrom(ctx)
	if !ok {
		return serviceauth.Principal{}, apperrors.AuthenticationRequired()
	}
	if !slices.Contains(allowed, p.Service) {
		return serviceauth.Principal{}, apperrors.PermissionDenied("This operation is not available to " + string(p.Service) + ".")
	}
	return p, nil
}
