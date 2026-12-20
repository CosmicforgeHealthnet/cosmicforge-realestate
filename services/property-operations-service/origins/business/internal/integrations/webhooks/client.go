package webhooks

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Failure classes recorded on deliveries and attempts. Only a 2xx response
// is an acknowledgement.
const (
	ClassHTTPPermanent      = "HTTP_4XX_PERMANENT"
	ClassHTTPRetryable      = "HTTP_RETRYABLE_STATUS"
	ClassHTTPServer         = "HTTP_5XX"
	ClassRedirect           = "REDIRECT_REFUSED"
	ClassTimeout            = "TIMEOUT"
	ClassNetwork            = "NETWORK"
	ClassTLS                = "TLS"
	ClassUnsafeDestination  = "UNSAFE_DESTINATION"
	ClassInvalidURL         = "INVALID_URL"
	ClassSecretUnavailable  = "SECRET_UNAVAILABLE"
	ClassPayloadTooLarge    = "PAYLOAD_TOO_LARGE"
	ClassSubscriptionClosed = "SUBSCRIPTION_INACTIVE"
	ClassMaxAttempts        = "MAX_ATTEMPTS_EXCEEDED"
)

// ErrUnsafeDestination is returned when an endpoint resolves to, or connects
// to, a non-public address.
var ErrUnsafeDestination = errors.New("webhooks: destination is not a public address")

// ErrInvalidURL is returned for URLs outside the accepted shape.
var ErrInvalidURL = errors.New("webhooks: invalid endpoint url")

// Resolver resolves hostnames. net.DefaultResolver satisfies it; tests inject
// stubs to exercise private, metadata and rebinding answers.
type Resolver interface {
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
}

// ClientConfig configures the SSRF-safe client. Zero values select the
// production defaults.
type ClientConfig struct {
	Resolver         Resolver
	ConnectTimeout   time.Duration // default 5s
	TotalTimeout     time.Duration // default 15s
	MaxRequestBytes  int           // default 256 KiB
	MaxResponseBytes int64         // default 64 KiB
	RootCAs          *x509.CertPool
	// Environment is APP_ENV. AllowLoopbackForTests permits loopback
	// addresses only (never private, link-local, metadata or other reserved
	// ranges) so an httptest TLS receiver can be used; NewClient rejects it in
	// every environment except "test", and LoadSender never sets it.
	Environment           string
	AllowLoopbackForTests bool
}

// Client delivers HTTPS requests only to vetted public addresses.
type Client struct {
	cfg      ClientConfig
	http     *http.Client
	loopback bool
}

// Response is the bounded acknowledgement of one request.
type Response struct {
	Status   int
	Body     []byte
	Duration time.Duration
}

// RequestError is a classified, redacted transport failure.
type RequestError struct {
	Class  string
	Detail string
	err    error
}

func (e *RequestError) Error() string { return e.Class + ": " + e.Detail }
func (e *RequestError) Unwrap() error { return e.err }

// NewClient builds the safe client.
func NewClient(cfg ClientConfig) (*Client, error) {
	if cfg.AllowLoopbackForTests && cfg.Environment != "test" {
		return nil, errors.New("webhooks: loopback delivery is only permitted when APP_ENV=test")
	}
	if cfg.Resolver == nil {
		cfg.Resolver = net.DefaultResolver
	}
	if cfg.ConnectTimeout <= 0 {
		cfg.ConnectTimeout = 5 * time.Second
	}
	if cfg.TotalTimeout <= 0 {
		cfg.TotalTimeout = 15 * time.Second
	}
	if cfg.MaxRequestBytes <= 0 {
		cfg.MaxRequestBytes = 256 << 10
	}
	if cfg.MaxResponseBytes <= 0 {
		cfg.MaxResponseBytes = 64 << 10
	}
	c := &Client{cfg: cfg, loopback: cfg.AllowLoopbackForTests}
	transport := &http.Transport{
		Proxy:                  nil, // never route through an environment proxy
		DialContext:            c.dialContext,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: cfg.RootCAs},
		TLSHandshakeTimeout:    cfg.ConnectTimeout,
		ResponseHeaderTimeout:  cfg.TotalTimeout,
		DisableKeepAlives:      true, // no connection reuse across tenants
		MaxResponseHeaderBytes: 16 << 10,
		ForceAttemptHTTP2:      false,
	}
	c.http = &http.Client{
		Transport: transport,
		Timeout:   cfg.TotalTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return c, nil
}

// reserved holds every non-public prefix. Loopback is listed separately so
// the test-only option can permit exactly that range.
var reserved = func() []netip.Prefix {
	out := []netip.Prefix{}
	for _, p := range []string{
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24",
		"192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4", "255.255.255.255/32",
		"::/128", "::ffff:0:0/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/32", "2001:db8::/32", "2002::/16",
		"fc00::/7", "fe80::/10", "fec0::/10", "ff00::/8",
	} {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}()

var loopbackPrefixes = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}

// metadataAddresses are cloud instance metadata endpoints (also covered by
// the link-local and ULA ranges; listed explicitly for clarity).
var metadataAddresses = []netip.Addr{netip.MustParseAddr("169.254.169.254"), netip.MustParseAddr("fd00:ec2::254"), netip.MustParseAddr("100.100.100.200")}

// AllowedAddress reports whether ip is a public unicast address.
func AllowedAddress(ip netip.Addr, allowLoopback bool) bool {
	if !ip.IsValid() || ip.Zone() != "" {
		return false
	}
	if ip.Is4In6() {
		// IPv4-mapped IPv6 is refused outright rather than unmapped.
		return false
	}
	for _, m := range metadataAddresses {
		if ip == m {
			return false
		}
	}
	for _, p := range loopbackPrefixes {
		if p.Contains(ip) {
			return allowLoopback
		}
	}
	if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsPrivate() {
		return false
	}
	for _, p := range reserved {
		if p.Contains(ip) {
			return false
		}
	}
	return ip.IsGlobalUnicast()
}

// CheckURL is the static endpoint policy: absolute https URL, no
// credentials or fragment, bounded length, public-looking host, port 443 or
// an unprivileged port, and no non-public IP literal.
func CheckURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 500 || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return nil, ErrInvalidURL
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".localdomain") || host == "metadata.google.internal" {
		return nil, ErrUnsafeDestination
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !AllowedAddress(ip, false) {
			return nil, ErrUnsafeDestination
		}
	} else if strings.ContainsAny(host, "[]%") {
		return nil, ErrInvalidURL
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 || n != 443 && n < 1024 {
			return nil, ErrInvalidURL
		}
	}
	return u, nil
}

// Vet statically checks raw and resolves its host, refusing the URL when any
// answer is not a public address. Delivery re-resolves and re-vets at dial
// time, so a later rebinding answer is refused too.
func (c *Client) Vet(ctx context.Context, raw string) error {
	u, err := CheckURL(raw)
	if err != nil {
		return err
	}
	_, err = c.resolve(ctx, u.Hostname())
	return err
}

func (c *Client) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		if !AllowedAddress(ip, c.loopback) {
			return nil, ErrUnsafeDestination
		}
		return []netip.Addr{ip}, nil
	}
	lookup, cancel := context.WithTimeout(ctx, c.cfg.ConnectTimeout)
	defer cancel()
	answers, err := c.cfg.Resolver.LookupIPAddr(lookup, host)
	if err != nil {
		return nil, &RequestError{Class: ClassNetwork, Detail: "endpoint hostname did not resolve", err: err}
	}
	if len(answers) == 0 {
		return nil, &RequestError{Class: ClassNetwork, Detail: "endpoint hostname has no addresses"}
	}
	out := make([]netip.Addr, 0, len(answers))
	for _, a := range answers {
		ip, ok := netip.AddrFromSlice(a.IP)
		if !ok || a.Zone != "" {
			return nil, ErrUnsafeDestination
		}
		// net.IP carries IPv4 answers in 16-byte form; judge them as IPv4.
		ip = ip.Unmap()
		// Any non-public answer refuses the whole name: a mixed answer set
		// is a rebinding/split-horizon signal.
		if !AllowedAddress(ip, c.loopback) {
			return nil, ErrUnsafeDestination
		}
		out = append(out, ip)
	}
	return out, nil
}

// dialContext resolves the request host itself and dials only the vetted IP
// literals; the transport never performs its own DNS lookup. control
// re-checks the actual socket address at connect time.
func (c *Client) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if network != "tcp" && network != "tcp4" && network != "tcp6" {
		return nil, ErrUnsafeDestination
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, ErrInvalidURL
	}
	ips, err := c.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: c.cfg.ConnectTimeout, Control: c.control}
	var last error
	for _, ip := range ips {
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		last = err
	}
	return nil, last
}

func (c *Client) control(_ string, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || !AllowedAddress(ap.Addr().Unmap(), c.loopback) {
		return ErrUnsafeDestination
	}
	return nil
}

// Post sends body to raw with the given headers. It never follows redirects,
// reads at most MaxResponseBytes of the response, and returns a classified,
// redacted error for transport failures. secrets are redacted from errors.
func (c *Client) Post(ctx context.Context, raw string, headers http.Header, body []byte, secrets ...[]byte) (Response, error) {
	start := time.Now()
	if len(body) > c.cfg.MaxRequestBytes {
		return Response{}, &RequestError{Class: ClassPayloadTooLarge, Detail: fmt.Sprintf("request body exceeds %d bytes", c.cfg.MaxRequestBytes)}
	}
	u, err := CheckURL(raw)
	if err != nil {
		return Response{}, classify(err, secrets)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return Response{}, &RequestError{Class: ClassInvalidURL, Detail: "request could not be built", err: err}
	}
	for k, v := range headers {
		req.Header[k] = v
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "CosmicForge-Webhooks/1.0")
	res, err := c.http.Do(req)
	if err != nil {
		return Response{Duration: time.Since(start)}, classify(err, secrets)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, c.cfg.MaxResponseBytes))
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
	return Response{Status: res.StatusCode, Body: data, Duration: time.Since(start)}, nil
}

func classify(err error, secrets [][]byte) error {
	var re *RequestError
	if errors.As(err, &re) {
		return &RequestError{Class: re.Class, Detail: redact(re.Detail, secrets...), err: err}
	}
	// url.Error carries the full URL (which may hold partner query tokens):
	// report only the class and the underlying cause.
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	switch {
	case errors.Is(err, ErrUnsafeDestination):
		return &RequestError{Class: ClassUnsafeDestination, Detail: "endpoint resolved or connected to a non-public address", err: err}
	case errors.Is(err, ErrInvalidURL):
		return &RequestError{Class: ClassInvalidURL, Detail: "endpoint url is not an accepted https url", err: err}
	}
	if errors.As(err, &re) {
		return &RequestError{Class: re.Class, Detail: redact(re.Detail, secrets...), err: err}
	}
	var certErr *tls.CertificateVerificationError
	var unknownAuthority x509.UnknownAuthorityError
	var hostnameErr x509.HostnameError
	var recordErr tls.RecordHeaderError
	if errors.As(err, &certErr) || errors.As(err, &unknownAuthority) || errors.As(err, &hostnameErr) || errors.As(err, &recordErr) {
		return &RequestError{Class: ClassTLS, Detail: "tls verification against the endpoint hostname failed", err: err}
	}
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout() {
		return &RequestError{Class: ClassTimeout, Detail: "endpoint did not respond within the delivery timeout", err: err}
	}
	return &RequestError{Class: ClassNetwork, Detail: redact("endpoint connection failed", secrets...), err: err}
}

// ClassOf returns the failure class of a Post error.
func ClassOf(err error) string {
	var re *RequestError
	if errors.As(err, &re) {
		return re.Class
	}
	return ClassNetwork
}

// DetailOf returns the redacted failure detail of a Post error.
func DetailOf(err error) string {
	var re *RequestError
	if errors.As(err, &re) {
		return re.Detail
	}
	return "delivery failed"
}
