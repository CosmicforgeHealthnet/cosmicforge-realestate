package app

import (
	"context"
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
// composing any module, including scheduled reconciliation and fee collection.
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
			return errors.New("use one Property Operations endpoint for both origins in Property Manager")
		}
	}
	if cfg.Service != platform.PropertyManagerService || cfg.Domain != platform.DomainPropertyManager ||
		cfg.Identity == nil || cfg.Identity.Signer == nil || cfg.Identity.Signer.Service() != platform.PropertyManagerService {
		return errors.New("provide Property Manager service credentials for Property Operations")
	}
	transport := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 2 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: 8 * time.Second, MaxIdleConnsPerHost: 32,
		IdleConnTimeout: 90 * time.Second, ForceAttemptHTTP2: true,
	}
	client := func(personal bool) (*httpx.Client, error) {
		source := sourceBinding{personal: personal, signer: cfg.Identity.Signer, transport: transport}
		return httpx.NewClient(httpx.ClientConfig{BaseURL: raw, Audience: string(platform.PropertyOperationsService),
			Tokens: source, Transport: source, Timeout: 8 * time.Second, MaxAttempts: 3, MaxResponseBytes: 1 << 20})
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

// The two existing typed domainkit methods own DTOs, error handling,
// idempotency, retries and delegation. Bind their distinct scopes and route
// families to the canonical receiver without reserializing any command.
type sourceBinding struct {
	personal  bool
	signer    *serviceauth.Signer
	transport http.RoundTripper
}

func (s sourceBinding) Token(ctx context.Context, audience string) (string, error) {
	v := requestcontext.From(ctx)
	if audience != string(platform.PropertyOperationsService) || s.signer.Service() != platform.PropertyManagerService {
		return "", serviceauth.ErrWrongAudience
	}
	if s.personal {
		if v.Actor.Domain != string(platform.DomainPropertyManager) || v.Actor.ID.ValidateV7() != nil || !v.OrganizationID.IsZero() {
			return "", serviceauth.ErrBadDelegation
		}
	} else if v.Actor.Domain != "" || !v.Actor.ID.IsZero() || v.OrganizationID.ValidateV7() != nil {
		return "", serviceauth.ErrBadDelegation
	}
	return s.signer.Token(ctx, audience)
}

func (s sourceBinding) RoundTrip(req *http.Request) (*http.Response, error) {
	target, ok := s.destination(req.Method, req.URL.EscapedPath())
	if !ok {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, errors.New("unsupported Property Manager source operation")
	}
	next := req.Clone(req.Context())
	next.URL.Path, next.URL.RawPath = target, ""
	return s.transport.RoundTrip(next)
}

func (s sourceBinding) destination(method, path string) (string, bool) {
	prefix, view, scoped := domainkit.BusinessPrefix, "business", businessOperations
	if s.personal {
		prefix, view, scoped = domainkit.OwnerPrefix, "personal", personalOperations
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
	operation := method + " /" + strings.Join(parts, "/")
	if !commonOperations[operation] && !scoped[operation] {
		return "", false
	}
	return propertyPrefix + view + "/" + suffix, true
}

// Only registered Property Manager operations, never an arbitrary caller path.
var commonOperations = map[string]bool{
	"GET /manager-authorizations/{id}":              true,
	"GET /manager-agreements/{id}/verified-revenue": true,
	"POST /delegated-commands":                      true,
	"GET /delegated-commands/{id}":                  true,
	"POST /manager-approval-requests":               true,
	"GET /manager-approval-requests/{id}":           true,
	"POST /manager-approval-requests/{id}/withdraw": true,
}

var personalOperations = map[string]bool{
	"GET /manager-assignments/{id}/hospitality-kpis":         true,
	"GET /managed/maintenance/{id}":                          true,
	"GET /managed/properties/{id}/applications":              true,
	"GET /managed/properties/{id}/commercial":                true,
	"GET /managed/properties/{id}/deposit-obligations":       true,
	"GET /managed/properties/{id}/land":                      true,
	"GET /managed/properties/{id}/listings":                  true,
	"GET /managed/properties/{id}/maintenance":               true,
	"GET /managed/properties/{id}/professional-appointments": true,
	"GET /managed/properties/{id}/rent-obligations":          true,
	"GET /managed/properties/{id}/reservations":              true,
	"GET /managed/properties/{id}/sales":                     true,
	"GET /managed/properties/{id}/supply-handovers":          true,
	"GET /managed/properties/{id}/tenancies":                 true,
	"GET /managed/properties/{id}/viewings":                  true,
}
var businessOperations = map[string]bool{
	"GET /partner-records/manager_assignment/{id}":        true,
	"GET /manager-kpis/{id}":                              true,
	"GET /manager-records/{id}":                           true,
	"POST /manager-assignments/{id}/maintenance-requests": true,
}
