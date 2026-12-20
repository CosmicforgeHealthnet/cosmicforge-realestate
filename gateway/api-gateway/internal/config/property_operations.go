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
			return errors.New("configure the Property Operations upstream before enabling origin routing")
		}
		for _, issuer := range issuers {
			if issuer.Domain == platform.DomainPropertyOperations || issuer.Issuer == string(platform.PropertyOperationsService) {
				return errors.New("configure the upstream for the Property Operations issuer")
			}
		}
		return nil
	}
	if (target.Scheme != "http" && target.Scheme != "https") || target.Hostname() == "" || target.User != nil ||
		(target.EscapedPath() != "" && target.EscapedPath() != "/") || target.RawQuery != "" || target.ForceQuery || target.Fragment != "" {
		return errors.New("use an HTTP(S) origin without credentials, path, query or fragment for the Property Operations upstream")
	}
	trusted := make(map[platform.Service]bool)
	for _, issuer := range issuers {
		service, ok := platform.ServiceForDomain(issuer.Domain)
		if !ok {
			return errors.New("unknown issuer domain")
		}
		if propertyAuthority(service) || propertyAuthority(platform.Service(issuer.Issuer)) {
			if string(service) != issuer.Issuer {
				return errors.New("match the Property Operations and legacy issuers to their own domains")
			}
			trusted[service] = true
		}
	}
	if !trusted[platform.PropertyOperationsService] {
		return errors.New("configure a trusted Property Operations issuer for its upstream")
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
