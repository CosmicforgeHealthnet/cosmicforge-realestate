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
// composing any module, including project grant reconciliation.
func Configure(rt *domainkit.Runtime) (domainkit.App, error) {
	raw := ""
	if rt.Cfg.Loader != nil {
		raw = rt.Cfg.Loader.String("PROPERTY_OPERATIONS_SERVICE_URL", "")
	}
	if raw != "" {
		if err := bindPropertyOperations(rt, raw); err != nil {
			return domainkit.App{}, err
		}
	}
	return newPractice(rt, raw != ""), nil
}

func bindPropertyOperations(rt *domainkit.Runtime, raw string) error {
	cfg := rt.Cfg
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
			return errors.New("use one Property Operations endpoint for both origins in Professional Services")
		}
	}
	if cfg.Service != platform.ProfessionalServicesService || cfg.Domain != platform.DomainProfessionalServices ||
		cfg.Identity == nil || cfg.Identity.Signer == nil || cfg.Identity.Signer.Service() != platform.ProfessionalServicesService {
		return errors.New("provide Professional Services service credentials for Property Operations")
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

// Only these project reads use the original project delegation. A grant
// lookup can be made from an authenticated professional or by the worker.
// A schedule check may also be relayed by the assigned provider or origin.
// The receiving source validates its own grant and the requested digest.
func (s propertySource) destination(method, path string, v requestcontext.Values) (string, bool) {
	prefix, view, origin := domainkit.BusinessPrefix, "business", platform.DomainBusinessOperations
	if s.personal {
		prefix, view, origin = domainkit.OwnerPrefix, "personal", platform.DomainIndividualOwner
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
	if businessOperations[op] {
		if s.personal || !noActor || v.OrganizationID.ValidateV7() != nil {
			return "", false
		}
	} else {
		if !v.OrganizationID.IsZero() && (s.personal || v.OrganizationID.ValidateV7() != nil) {
			return "", false
		}
		professional := v.Actor.Domain == string(platform.DomainProfessionalServices) && v.Actor.ID.ValidateV7() == nil
		switch op {
		case "GET /project-authorizations/{id}":
			if !noActor && !professional {
				return "", false
			}
		case "GET /project-authorizations/{id}/schedule":
			linked := (v.Actor.Domain == string(platform.DomainArtisan) || v.Actor.Domain == string(origin)) && v.Actor.ID.ValidateV7() == nil
			if !noActor && !professional && !linked {
				return "", false
			}
		case "GET /project-authorizations/{id}/defect-authority":
			if !noActor || !v.OrganizationID.IsZero() {
				return "", false
			}
		default:
			return "", false
		}
	}
	return propertyPrefix + view + "/" + suffix, true
}

var businessOperations = map[string]bool{
	"GET /data-room-grants/{id}/authorization":                        true,
	"POST /professional-appointments/{id}/findings":                   true,
	"POST /partner-records/professional_appointment/{id}/transitions": true,
	"POST /partner-records/progress_certification/{id}/transitions":   true,
}
