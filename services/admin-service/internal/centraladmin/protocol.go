// Package centraladmin speaks the Universal Product Admin Protocol v1 of
// CosmicForge Centralized Admin: signed manifest, signed service requests and
// short-lived staff delegations. It holds no business rule and opens nothing
// by itself; admin-service mounts it only when an operator enables it.
//
// Every byte that is signed follows the reference implementation; testdata
// holds vectors made with it.
package centraladmin

import (
	"bytes"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Protocol constants.
const (
	BasePath         = "/internal/product-admin/v1"
	ProductID        = "cosmicforge-realestate"
	ContractVersion  = "1.0"
	Caller           = "hq-product-integration-core"
	DelegationIssuer = "product-integration-core"
	serviceVersion   = "cf-svc-v1"
	delegationType   = "cf-product-delegation+jwt"
	skew             = 30 * time.Second
	maxDelegation    = 60 * time.Second
	// RecentFactor is how fresh the second factor of a delegated person is.
	RecentFactor = 5 * time.Minute
)

var (
	serviceID   = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{2,63}$`)
	keyID       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)
	nonce       = regexp.MustCompile(`^[0-9a-f]{32}$`)
	seconds     = regexp.MustCompile(`^[0-9]{1,12}$`)
	hexDigest   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	opaque      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:@-]{0,127}$`)
	instance    = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{2,63}$`)
	catalogID   = regexp.MustCompile(`^[a-z][a-z0-9_.-]{1,95}$`)
	build       = regexp.MustCompile(`^[0-9a-f]{7,64}$`)
	correlation = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{7,127}$`)
)

// Canonical is JSON with sorted keys and no white space.
func Canonical(v any) ([]byte, error) {
	raw, err := Encode(v)
	if err != nil {
		return nil, err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var tree any
	if err = d.Decode(&tree); err != nil {
		return nil, err
	}
	return Encode(tree) // encoding/json sorts the keys of maps
}

// Encode is JSON as the reference implementation writes it.
func Encode(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

func sum(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// Digest labels the SHA-256 of the canonical form of v.
func Digest(v any) (string, error) {
	b, err := Canonical(v)
	return "sha256:" + sum(b), err
}

// Error is a refusal in the words of the protocol.
type Error struct {
	Code, Reason string
	Retryable    bool
	OperationID  string
}

func (e *Error) Error() string { return e.Code + ":" + e.Reason }

var statuses = map[string]int{
	"UNAUTHENTICATED": 401, "FORBIDDEN": 403, "NOT_FOUND": 404, "METHOD_NOT_ALLOWED": 405, "CONFLICT": 409, "PAYLOAD_TOO_LARGE": 413,
	"INVALID_REQUEST": 400, "DISABLED": 403, "BLOCKED_POLICY": 403, "UNAVAILABLE": 503, "CONTRACT_MISMATCH": 502, "INTERNAL": 500,
}

// Refuse makes an Error.
func Refuse(code, reason string) *Error {
	return &Error{Code: code, Reason: reason, Retryable: code == "UNAVAILABLE" || code == "INTERNAL"}
}

// Status is the HTTP status of the refusal.
func (e *Error) Status() int { return statuses[e.Code] }

// Answer is what an endpoint returns. A figure is only fresh or complete with
// the time it was observed.
type Answer struct {
	AsOf      *time.Time
	Freshness string
	Coverage  string
	Result    any
}

// Envelope is the standard response.
func Envelope(correlationID string, a Answer, refusal *Error) ([]byte, error) {
	out := map[string]any{"contract_version": ContractVersion, "product_id": ProductID, "correlation_id": correlationID, "as_of": nil, "freshness": "UNKNOWN", "coverage": "UNKNOWN", "result": nil, "error": nil}
	if refusal != nil {
		e := map[string]any{"code": refusal.Code, "reason": refusal.Reason, "retryable": refusal.Retryable}
		if refusal.OperationID != "" {
			e["operation_id"] = refusal.OperationID
		}
		out["error"] = e
		return Encode(out)
	}
	if a.Result == nil {
		return nil, errors.New("centraladmin: an answer needs a result")
	}
	out["result"] = a.Result
	if a.AsOf != nil {
		out["as_of"], out["freshness"], out["coverage"] = Time(*a.AsOf), a.Freshness, a.Coverage
	} else if a.Coverage == "NONE" {
		out["coverage"] = "NONE"
	}
	return Encode(out)
}

// Time is a protocol timestamp.
func Time(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// Key is a shared secret of one caller.
type Key struct {
	ServiceID string
	Secret    []byte
	NotAfter  time.Time
	Revoked   bool
}

func (k Key) usable(now time.Time) bool { return !k.Revoked && now.Before(k.NotAfter) }

// ParseKeys reads the operator's key file: {"key id": {service_id, key_b64url,
// not_after, revoked}}. Every key ends.
func ParseKeys(raw string, delegation bool) (map[string]Key, error) {
	var in map[string]struct {
		ServiceID string    `json:"service_id"`
		Secret    string    `json:"key_b64url"`
		NotAfter  time.Time `json:"not_after"`
		Revoked   bool      `json:"revoked"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil || len(in) == 0 {
		return nil, errors.New("not a file of keys")
	}
	out := map[string]Key{}
	for id, k := range in {
		secret, err := base64.RawURLEncoding.DecodeString(k.Secret)
		if err != nil || len(secret) < 32 || !keyID.MatchString(id) || k.NotAfter.IsZero() || !delegation && k.ServiceID != Caller {
			return nil, fmt.Errorf("key %q is not usable: 32 random bytes, an end date and the caller's name are needed", id)
		}
		out[id] = Key{k.ServiceID, secret, k.NotAfter, k.Revoked}
	}
	return out, nil
}

func one(h http.Header, name string) (string, error) {
	v := h.Values(name)
	if len(v) != 1 || v[0] == "" || strings.TrimSpace(v[0]) != v[0] {
		return "", errors.New("header " + name)
	}
	return v[0], nil
}

func mac(key, message []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(message)
	return m.Sum(nil)
}

// Request identifies a signed service request; its nonce must still be claimed.
type Request struct {
	ServiceID, Nonce string
	NonceUntil       time.Time
}

// VerifyRequest checks the cf-svc-v1 signature of a request.
func VerifyRequest(h http.Header, method, uri string, body []byte, keys map[string]Key, now time.Time) (Request, error) {
	var v [6]string
	for i, name := range []string{"X-Cf-Service-Id", "X-Cf-Key-Id", "X-Cf-Timestamp", "X-Cf-Nonce", "X-Cf-Signature-Version", "X-Cf-Signature"} {
		var err error
		if v[i], err = one(h, name); err != nil {
			return Request{}, err
		}
	}
	service, kid, stamp, once, version, signature := v[0], v[1], v[2], v[3], v[4], v[5]
	if version != serviceVersion || !serviceID.MatchString(service) || !keyID.MatchString(kid) || !seconds.MatchString(stamp) || !nonce.MatchString(once) || !hexDigest.MatchString(signature) {
		return Request{}, errors.New("malformed signature headers")
	}
	k, ok := keys[kid]
	if !ok || service != Caller || k.ServiceID != service || !k.usable(now) {
		return Request{}, errors.New("unknown caller or key")
	}
	at, _ := strconv.ParseInt(stamp, 10, 64)
	if d := now.Unix() - at; d > int64(skew/time.Second) || -d > int64(skew/time.Second) {
		return Request{}, errors.New("request time")
	}
	supplied, _ := hex.DecodeString(signature)
	message := strings.Join([]string{serviceVersion, service, kid, strings.ToUpper(method), uri, stamp, once, sum(body)}, "\n")
	if !hmac.Equal(supplied, mac(k.Secret, []byte(message))) {
		return Request{}, errors.New("signature")
	}
	return Request{service, once, time.Unix(at, 0).Add(2 * skew)}, nil
}

// Delegation is the member of central staff a request is made for.
type Delegation struct {
	Issuer    string          `json:"iss"`
	Audience  string          `json:"aud"`
	Subject   string          `json:"sub"`
	Session   string          `json:"sid"`
	IssuedAt  int64           `json:"iat"`
	Expires   int64           `json:"exp"`
	ID        string          `json:"jti"`
	AuthTime  int64           `json:"auth_time"`
	FactorAt  *int64          `json:"mfa_at"`
	Binding   string          `json:"bnd"`
	ProductID string          `json:"product_id"`
	Action    string          `json:"action"`
	DatasetID *string         `json:"dataset_id"`
	Scope     json.RawMessage `json:"scope"`
	Role      *string         `json:"role"`
	GrantID   *string         `json:"grant_id"`
}

// Strict decodes exactly the documented fields.
func Strict(raw []byte, into any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		return err
	}
	if d.More() {
		return errors.New("trailing data")
	}
	return nil
}

// VerifyDelegation checks a delegation token against the exact request. Its ID
// must still be claimed.
func VerifyDelegation(token, instanceID, method, uri string, body []byte, keys map[string]Key, now time.Time) (Delegation, error) {
	var d Delegation
	parts := strings.Split(token, ".")
	if len(token) > 8192 || len(parts) != 3 {
		return d, errors.New("malformed")
	}
	var raw [3][]byte
	for i, p := range parts {
		var err error
		if raw[i], err = base64.RawURLEncoding.DecodeString(p); err != nil {
			return d, errors.New("malformed")
		}
	}
	var head struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
		Kid string `json:"kid"`
	}
	if Strict(raw[0], &head) != nil || head.Alg != "HS256" || head.Typ != delegationType {
		return d, errors.New("header")
	}
	k, ok := keys[head.Kid]
	if !ok || !k.usable(now) || !hmac.Equal(raw[2], mac(k.Secret, []byte(parts[0]+"."+parts[1]))) {
		return d, errors.New("key or signature")
	}
	if err := Strict(raw[1], &d); err != nil {
		return d, errors.New("claims")
	}
	at := now.Unix()
	bound := sum([]byte(strings.Join([]string{strings.ToUpper(method), uri, sum(body)}, "\n")))
	switch {
	case d.Issuer != DelegationIssuer || d.Audience != ProductID+":"+instanceID || d.ProductID != ProductID:
		return d, errors.New("audience")
	case !opaque.MatchString(d.Subject) || !opaque.MatchString(d.Session) || !opaque.MatchString(d.ID):
		return d, errors.New("subject")
	case d.IssuedAt > at+5 || d.Expires <= at || d.Expires <= d.IssuedAt || d.Expires-d.IssuedAt > int64(maxDelegation/time.Second):
		return d, errors.New("lifetime")
	case d.AuthTime <= 0 || d.AuthTime > d.IssuedAt || d.FactorAt != nil && *d.FactorAt > d.IssuedAt+5:
		return d, errors.New("sign-in time")
	case d.Binding != bound:
		return d, errors.New("binding")
	}
	return d, nil
}

// Fresh reports whether the person proved a second factor recently.
func (d Delegation) Fresh(now time.Time) bool {
	return d.FactorAt != nil && now.Sub(time.Unix(*d.FactorAt, 0)) <= RecentFactor
}

// Sign signs a manifest with the product's Ed25519 key.
func Sign(manifest map[string]any, key ed25519.PrivateKey, kid string) (map[string]any, error) {
	manifest["signing_key_id"] = kid
	raw, err := Canonical(manifest)
	if err != nil {
		return nil, err
	}
	return map[string]any{"manifest": manifest, "signature": map[string]any{
		"alg": "EdDSA", "kid": kid, "signed_revision": manifest["manifest_revision"], "signed_digest": "sha256:" + sum(raw),
		"value": base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, raw))}}, nil
}

// Correlation keeps a well-formed correlation ID of the caller.
func Correlation(supplied, own string) string {
	if correlation.MatchString(supplied) {
		return supplied
	}
	return own
}

// Known reports whether v is one of the listed query parameters, each once.
func Known(q map[string][]string, names ...string) error {
	for k, v := range q {
		if !slices.Contains(names, k) || len(v) != 1 || len(v[0]) > 512 {
			return Refuse("INVALID_REQUEST", "INVALID_PARAMETER")
		}
	}
	return nil
}
