package config

import (
	"errors"
	"net/url"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// propertyOperations binds transport addresses only. The original domain,
// signer audience and webhook receiver remain distinct for each origin.
func propertyOperations(upstreams map[platform.Service]*url.URL, issuers []auth.TrustedIssuer, routeOrigins bool) error {
	target := upstreams[platform.PropertyOperationsService]
	if target == nil {
		if routeOrigins {
			return errors.New("Property Operations origin routing requires the Property Operations upstream")
		}
		for _, issuer := range issuers {
			if issuer.Domain == platform.DomainPropertyOperations || issuer.Issuer == string(platform.PropertyOperationsService) {
				return errors.New("Property Operations issuer requires its upstream")
			}
		}
		return nil
	}
	if (target.Scheme != "http" && target.Scheme != "https") || target.Hostname() == "" || target.User != nil ||
		(target.EscapedPath() != "" && target.EscapedPath() != "/") || target.RawQuery != "" || target.ForceQuery || target.Fragment != "" {
		return errors.New("Property Operations upstream must be an HTTP(S) origin without credentials, path, query or fragment")
	}
	trusted := make(map[platform.Service]bool)
	for _, issuer := range issuers {
		service, ok := platform.ServiceForDomain(issuer.Domain)
		if !ok {
			return errors.New("unknown issuer domain")
		}
		if propertyAuthority(service) || propertyAuthority(platform.Service(issuer.Issuer)) {
			if string(service) != issuer.Issuer {
				return errors.New("Property Operations and legacy issuers must match their own domains")
			}
			trusted[service] = true
		}
	}
	if !trusted[platform.PropertyOperationsService] {
		return errors.New("Property Operations upstream requires its own trusted issuer")
	}
	for _, service := range []platform.Service{platform.IndividualOwnerService, platform.BusinessOperationsService} {
		if current := upstreams[service]; current != nil && (!routeOrigins || current.String() != target.String()) {
			return errors.New("legacy property upstreams require explicit origin routing to the same Property Operations URL")
		}
		if routeOrigins {
			if !trusted[service] {
				return errors.New("retained property paths require both origin issuers")
			}
			upstreams[service] = target
		}
	}
	return nil
}

func propertyAuthority(service platform.Service) bool {
	return service == platform.IndividualOwnerService || service == platform.BusinessOperationsService || service == platform.PropertyOperationsService
}
