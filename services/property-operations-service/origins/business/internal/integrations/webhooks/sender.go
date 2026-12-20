package webhooks

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// VerificationEventType names the ownership challenge. It is not a Business
// domain event and is never fanned out.
const VerificationEventType = "cf.webhook.verification"

// Sender pairs the safe client with the signing-secret resolver. The API
// uses it for endpoint ownership verification; the worker for delivery.
type Sender struct {
	Client  *Client
	Secrets SecretResolver
	Now     func() time.Time
}

func (s *Sender) clock() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// SigningKeys are the secret-manager references a subscription signs with.
type SigningKeys struct {
	Current       string
	Next          string    // rotation in progress: receivers may switch early
	Previous      string    // rotation completed: predecessor still accepted
	PreviousUntil time.Time // predecessor signatures stop after this instant
}

// KeysFromAttributes reads signing references from subscription attributes.
func KeysFromAttributes(attrs map[string]any) SigningKeys {
	str := func(k string) string { v, _ := attrs[k].(string); return v }
	k := SigningKeys{Current: str("signing_secret_reference"), Next: str("next_signing_secret_reference"), Previous: str("previous_signing_secret_reference")}
	if t, err := time.Parse(time.RFC3339Nano, str("previous_signing_valid_until")); err == nil {
		k.PreviousUntil = t
	}
	return k
}

// Resolve returns the active secrets in signing order: current, then the
// rotation successor, then a predecessor that is still inside its window.
// Any unresolvable active reference fails closed.
func (s *Sender) Resolve(ctx context.Context, k SigningKeys, now time.Time) ([][]byte, error) {
	if s == nil || s.Secrets == nil || k.Current == "" {
		return nil, ErrSecretUnavailable
	}
	refs := []string{k.Current}
	if k.Next != "" && k.Next != k.Current {
		refs = append(refs, k.Next)
	}
	if k.Previous != "" && k.Previous != k.Current && now.Before(k.PreviousUntil) {
		refs = append(refs, k.Previous)
	}
	out := make([][]byte, 0, len(refs))
	for _, ref := range refs {
		secret, err := s.Secrets.Resolve(ctx, ref)
		if err != nil {
			return nil, ErrSecretUnavailable
		}
		out = append(out, secret)
	}
	return out, nil
}

// Headers builds the signed delivery headers.
func Headers(id ids.ID, eventType string, schemaVersion int, secrets [][]byte, timestamp int64, body []byte) http.Header {
	h := http.Header{}
	h.Set(HeaderID, id.String())
	h.Set(HeaderTimestamp, strconv.FormatInt(timestamp, 10))
	h.Set(HeaderSignature, SignatureHeader(secrets, timestamp, body))
	h.Set(HeaderEventType, eventType)
	h.Set(HeaderSchemaVersion, strconv.Itoa(schemaVersion))
	return h
}

// ErrVerificationFailed means the endpoint did not prove ownership.
var ErrVerificationFailed = errors.New("webhooks: endpoint did not echo the signed challenge")

// Verify proves endpoint ownership: a fresh random challenge is POSTed,
// signed exactly like deliveries, through the same SSRF-safe client, and the
// endpoint must answer 2xx with {"challenge": "<the same value>"}. It returns
// the SHA-256 of the challenge as non-secret evidence.
func (s *Sender) Verify(ctx context.Context, subscription ids.ID, endpoint string, keys SigningKeys) (string, error) {
	if s == nil || s.Client == nil {
		return "", errors.New("webhooks: endpoint verification is not configured")
	}
	now := s.clock()
	secrets, err := s.Resolve(ctx, keys, now)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, 32)
	if _, err = rand.Read(nonce); err != nil {
		return "", err
	}
	challenge := hex.EncodeToString(nonce)
	body, err := json.Marshal(map[string]any{"type": VerificationEventType, "subscription_id": subscription, "challenge": challenge, "issued_at": now.Format(time.RFC3339)})
	if err != nil {
		return "", err
	}
	res, err := s.Client.Post(ctx, endpoint, Headers(ids.New(), VerificationEventType, 1, secrets, now.Unix(), body), body, secrets...)
	if err != nil {
		return "", err
	}
	if res.Status < 200 || res.Status > 299 {
		return "", ErrVerificationFailed
	}
	var echo struct {
		Challenge string `json:"challenge"`
	}
	if json.Unmarshal(res.Body, &echo) != nil || subtle.ConstantTimeCompare([]byte(echo.Challenge), []byte(challenge)) != 1 {
		return "", ErrVerificationFailed
	}
	sum := sha256.Sum256([]byte(challenge))
	return hex.EncodeToString(sum[:]), nil
}

// LoadSender builds the production sender. Secrets resolve from the
// explicitly configured WEBHOOK_SIGNING_SECRETS_DIR (a mounted secret-manager
// volume); when unset, every resolution fails closed. Loopback delivery can
// never be enabled from configuration.
func LoadSender(l *config.Loader) (*Sender, error) {
	var secrets SecretResolver = UnavailableSecrets{}
	if dir := l.String("WEBHOOK_SIGNING_SECRETS_DIR", ""); dir != "" {
		secrets = FileSecrets{Dir: dir}
	}
	if err := l.Err(); err != nil {
		return nil, err
	}
	client, err := NewClient(ClientConfig{Environment: l.Environment()})
	if err != nil {
		return nil, err
	}
	return &Sender{Client: client, Secrets: secrets}, nil
}
