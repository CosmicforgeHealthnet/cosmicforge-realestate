package customer

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func Configure(rt *domainkit.Runtime) (domainkit.App, error) {
	if err := bindPropertyOperations(rt); err != nil {
		return domainkit.App{}, err
	}
	bound := rt.Cfg.Loader != nil && strings.TrimSuffix(rt.Cfg.Loader.String("PROPERTY_OPERATIONS_SERVICE_URL", ""), "/") != ""
	return newCustomer(rt, bound), nil
}

func bindPropertyOperations(rt *domainkit.Runtime) error {
	cfg := rt.Cfg
	if cfg.Loader == nil {
		return nil
	}
	endpoint := strings.TrimSuffix(cfg.Loader.String("PROPERTY_OPERATIONS_SERVICE_URL", ""), "/")
	if endpoint == "" {
		return nil
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.ForceQuery || strings.Contains(endpoint, "#") {
		return errors.New("configure an HTTP(S) Property Operations origin for Marketplace")
	}
	for _, old := range []string{cfg.OwnerURL, cfg.BusinessURL} {
		if old != "" && strings.TrimSuffix(old, "/") != endpoint {
			return errors.New("use matching Property Operations and legacy endpoints in Marketplace")
		}
	}
	if cfg.Service != platform.MarketplaceService || cfg.Domain != platform.DomainMarketplace ||
		cfg.Identity == nil || cfg.Identity.Signer == nil || cfg.Identity.Signer.Service() != platform.MarketplaceService {
		return errors.New("provide Marketplace service credentials for source binding")
	}
	transport := &http.Transport{DialContext: (&net.Dialer{Timeout: 2 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: 8 * time.Second, MaxIdleConnsPerHost: 32,
		IdleConnTimeout: 90 * time.Second, ForceAttemptHTTP2: true}
	client := func(personal bool) (*httpx.Client, error) {
		binding := sourceBinding{personal: personal, signer: cfg.Identity.Signer, transport: transport}
		return httpx.NewClient(httpx.ClientConfig{BaseURL: endpoint, Audience: string(platform.PropertyOperationsService),
			Tokens: binding, Transport: binding, Timeout: 8 * time.Second, MaxAttempts: 3, MaxResponseBytes: 1 << 20})
	}
	owner, err := client(true)
	if err != nil {
		return err
	}
	business, err := client(false)
	if err != nil {
		return err
	}
	rt.Owner, rt.Business = owner, business
	return nil
}

type sourceBinding struct {
	personal  bool
	signer    *serviceauth.Signer
	transport http.RoundTripper
}

func (s sourceBinding) Token(ctx context.Context, audience string) (string, error) {
	if audience != string(platform.PropertyOperationsService) {
		return "", serviceauth.ErrWrongAudience
	}
	v := requestcontext.From(ctx)
	if listing, ok := ctx.Value(ownerListingReadKey{}).(ids.ID); ok {
		if !s.personal || listing.ValidateV7() != nil || !v.Actor.IsZero() || !v.OrganizationID.IsZero() {
			return "", serviceauth.ErrBadDelegation
		}
	} else if s.personal {
		if v.Actor.Domain != string(platform.DomainMarketplace) || v.Actor.ID.ValidateV7() != nil || !v.OrganizationID.IsZero() {
			return "", serviceauth.ErrBadDelegation
		}
	} else if v.Actor.Domain != "" || !v.Actor.ID.IsZero() || v.OrganizationID.ValidateV7() != nil {
		return "", serviceauth.ErrBadDelegation
	}
	return s.signer.Token(ctx, audience)
}

func (s sourceBinding) RoundTrip(req *http.Request) (*http.Response, error) {
	target, ok := s.destination(req.Method, req.URL.EscapedPath())
	if id, public := req.Context().Value(ownerListingReadKey{}).(ids.ID); public {
		path := "/listings/" + id.String()
		ok = s.personal && req.Method == http.MethodGet && req.URL.EscapedPath() == domainkit.OwnerPrefix+path && req.URL.RawQuery == "" && req.Body == nil
		target = "/internal/v1/property-operations/personal" + path
	}
	if !ok {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, errors.New("unsupported Marketplace property source operation")
	}
	next := req.Clone(req.Context())
	next.URL.Path, next.URL.RawPath = target, ""
	return s.transport.RoundTrip(next)
}

var personalOperations = map[string]bool{
	"GET /listings/{id}/shortlet/customer-calendar": true,
	"POST /listings/{id}/cost-preview":              true,
	"POST /customer-shortlet-bookings":              true,
	"GET /customer-shortlet-bookings/{id}":          true,
	"POST /customer-shortlet-bookings/{id}/action":  true,
	"POST /resident-issues/{id}":                    true,
	"GET /resident-issues/{id}/cost-share":          true,
	"POST /resident-issues/{id}/cost-share":         true,
}

var companyOperations = map[string]bool{
	"POST /channel-quotes": true, "POST /channel-receipts": true, "POST /guest-assertions": true,
	"POST /funnel-observations": true, "POST /reviews": true,
	"GET /reservations/{id}": true, "POST /reservations/{id}/collections": true,
}

func (s sourceBinding) destination(method, path string) (string, bool) {
	prefix, origin, operations := domainkit.BusinessPrefix, "business", companyOperations
	if s.personal {
		prefix, origin, operations = domainkit.OwnerPrefix, "personal", personalOperations
	}
	suffix, ok := strings.CutPrefix(path, prefix+"/")
	if !ok {
		return "", false
	}
	segments := strings.Split(suffix, "/")
	for i, part := range segments {
		id, err := ids.ParseV7(part)
		if err == nil && id.String() == part {
			segments[i] = "{id}"
		}
	}
	if !operations[method+" /"+strings.Join(segments, "/")] {
		return "", false
	}
	return "/internal/v1/property-operations/" + origin + "/" + suffix, true
}
