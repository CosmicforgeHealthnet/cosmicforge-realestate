package usecases

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

const propertyPrefix = "/internal/v1/property-operations/"

// Configure is shared by the API and worker. Select one destination before
// composing any module, including assignment and grant reconciliation.
func Configure(rt *domainkit.Runtime) (domainkit.App, error) {
	if err := BindPropertyOperations(rt); err != nil {
		return domainkit.App{}, err
	}
	return New(rt), nil
}

// BindPropertyOperations selects both scoped source clients at composition time.
// An absent opt-in preserves the original clients and their audiences.
func BindPropertyOperations(rt *domainkit.Runtime) error {
	cfg := rt.Cfg
	if cfg.Loader == nil {
		return nil
	}
	raw := cfg.Loader.String("PROPERTY_OPERATIONS_SERVICE_URL", "")
	if raw == "" {
		return nil
	}
	endpoint, err := url.Parse(raw)
	if err != nil || endpoint.Hostname() == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") ||
		endpoint.User != nil || endpoint.ForceQuery || endpoint.RawQuery != "" || strings.Contains(raw, "#") || strings.HasSuffix(endpoint.Host, ":") ||
		(endpoint.EscapedPath() != "" && endpoint.EscapedPath() != "/") {
		return errors.New("PROPERTY_OPERATIONS_SERVICE_URL must be an HTTP(S) origin without credentials, path, query or fragment")
	}
	if endpoint.Port() != "" {
		if port, err := strconv.ParseUint(endpoint.Port(), 10, 16); err != nil || port == 0 {
			return errors.New("invalid Property Operations port")
		}
	}
	for _, old := range []string{cfg.OwnerURL, cfg.BusinessURL} {
		if old != "" && strings.TrimSuffix(old, "/") != strings.TrimSuffix(raw, "/") {
			return errors.New("use one Property Operations endpoint for both origins in Vendor & Artisan")
		}
	}
	if cfg.Service != platform.ArtisanService || cfg.Domain != platform.DomainArtisan ||
		cfg.Identity == nil || cfg.Identity.Signer == nil || cfg.Identity.Signer.Service() != platform.ArtisanService {
		return errors.New("provide Vendor & Artisan service credentials for Property Operations")
	}
	transport := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 2 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: 8 * time.Second, MaxIdleConnsPerHost: 32,
		IdleConnTimeout: 90 * time.Second, ForceAttemptHTTP2: true,
	}
	client := func(personal bool) (*httpx.Client, error) {
		source := propertySource{personal: personal, transport: transport}
		return httpx.NewClient(httpx.ClientConfig{BaseURL: raw, Audience: string(platform.PropertyOperationsService),
			Tokens: cfg.Identity.Signer, Transport: source, Timeout: 8 * time.Second, MaxAttempts: 3, MaxResponseBytes: 1 << 20})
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
	rt.Projects, err = httpx.NewClient(httpx.ClientConfig{BaseURL: raw, Audience: string(platform.PropertyOperationsService),
		Tokens: cfg.Identity.Signer, Transport: transport, Timeout: 8 * time.Second, MaxAttempts: 3, MaxResponseBytes: 1 << 20})
	return err
}

// The two typed clients keep their domainkit DTOs, error handling, retries
// and delegation. Only the explicitly selected receiver and path change.
type propertySource struct {
	personal  bool
	transport http.RoundTripper
}

func (s propertySource) RoundTrip(req *http.Request) (*http.Response, error) {
	target, ok := s.destination(req.Method, req.URL.EscapedPath(), requestcontext.From(req.Context()))
	if !ok {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, serviceauth.ErrBadDelegation
	}
	next := req.Clone(req.Context())
	next.URL.Path, next.URL.RawPath = target, ""
	return s.transport.RoundTrip(next)
}

// Scope belongs to the individual operation, not just the origin. A
// resident authority check retains the marketplace actor. A signed managed
// command or procurement grant uses a service-only principal instead.
func (s propertySource) destination(method, path string, v requestcontext.Values) (string, bool) {
	prefix, view := domainkit.BusinessPrefix, "business"
	if s.personal {
		prefix, view = domainkit.OwnerPrefix, "personal"
	}
	suffix, ok := strings.CutPrefix(path, prefix+"/")
	if !ok {
		return "", false
	}
	parts := strings.Split(suffix, "/")
	for i, part := range parts {
		if id, err := ids.ParseV7(part); err == nil && id.String() == part {
			parts[i] = "{id}"
		} else if strings.ContainsAny(part, "{}%") {
			return "", false
		}
	}
	op := method + " /" + strings.Join(parts, "/")
	noActor := v.Actor.Domain == "" && v.Actor.ID.IsZero()
	if s.personal {
		scope, registered := personalOperations[op]
		if !registered || !v.OrganizationID.IsZero() {
			return "", false
		}
		if scope == "" {
			if !noActor {
				return "", false
			}
		} else if v.Actor.Domain != string(scope) || v.Actor.ID.ValidateV7() != nil {
			return "", false
		}
	} else if !businessOperations[op] || !noActor || v.OrganizationID.ValidateV7() != nil {
		return "", false
	}
	return propertyPrefix + view + "/" + suffix, true
}

var personalOperations = map[string]platform.Domain{
	"GET /project-authorizations/{id}/charges/{id}": "",
	"GET /maintenance-jobs/{id}/provider-payment":   platform.DomainArtisan,
	"GET /maintenance-jobs/{id}/asset-service":      platform.DomainArtisan,
	"POST /maintenance-jobs/{id}/asset-service":     platform.DomainArtisan,
	"GET /resident-visits/{id}/authority":           platform.DomainMarketplace,
	"GET /managed-supply/{id}":                      "",
	"GET /procurement/requests/{id}":                "",
}

var businessOperations = map[string]bool{
	"GET /project-authorizations/{id}/charges/{id}":              true,
	"GET /provider-assignments/{id}/payment":                     true,
	"GET /provider-assignments/{id}/asset-service":               true,
	"POST /provider-assignments/{id}/asset-service":              true,
	"GET /managed-supply/{id}":                                   true,
	"GET /procurement/requests/{id}":                             true,
	"GET /partner-records/provider_assignment/{id}":              true,
	"POST /partner-records/provider_assignment/{id}/transitions": true,
	"POST /partner-records/vendor_quote/{id}/transitions":        true,
}
