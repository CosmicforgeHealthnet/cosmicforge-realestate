// Package webhooks implements Annex D.36 outbound partner webhook delivery:
// the supported event registry and authorized payload projections, HMAC
// signing, signing-secret resolution, an SSRF-safe HTTPS client, endpoint
// ownership verification, durable fan-out and the leased, fenced dispatcher.
package webhooks

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ErrSecretUnavailable is returned when a signing-secret reference cannot be
// resolved. It never carries the reference's value.
var ErrSecretUnavailable = errors.New("webhooks: signing secret unavailable")

// SecretReferencePattern is the accepted secret-manager reference shape. The
// same pattern guards subscription attributes.
var SecretReferencePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9/_.-]{0,199}$`)

const (
	minSecretBytes = 32
	maxSecretBytes = 4096
)

// SecretResolver resolves a secret-manager reference name to the signing
// secret bytes. Business never stores raw signing secrets in its database,
// events, logs or API responses; only reference names are persisted.
type SecretResolver interface {
	Resolve(ctx context.Context, reference string) ([]byte, error)
}

// FileSecrets resolves references to files below an explicitly configured
// directory (for example a mounted secret-manager volume). The reference is
// the relative path; traversal, absolute paths and symlink escapes are
// refused. Secrets must be at least 32 bytes.
type FileSecrets struct {
	Dir string
}

func (f FileSecrets) Resolve(_ context.Context, reference string) ([]byte, error) {
	if f.Dir == "" || !validReference(reference) {
		return nil, ErrSecretUnavailable
	}
	root, err := filepath.Abs(f.Dir)
	if err != nil {
		return nil, ErrSecretUnavailable
	}
	path := filepath.Join(root, filepath.FromSlash(reference))
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, ErrSecretUnavailable
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, ErrSecretUnavailable
	}
	if rel, err := filepath.Rel(realRoot, resolved); err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return nil, ErrSecretUnavailable
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxSecretBytes {
		return nil, ErrSecretUnavailable
	}
	raw, err := os.ReadFile(resolved)
	if err != nil {
		return nil, ErrSecretUnavailable
	}
	raw = bytes.TrimRight(raw, "\r\n")
	if len(raw) < minSecretBytes {
		return nil, ErrSecretUnavailable
	}
	return raw, nil
}

// StaticSecrets is an explicit in-process map, used by tests and by callers
// that inject secrets from their own secret-manager client.
type StaticSecrets map[string][]byte

func (s StaticSecrets) Resolve(_ context.Context, reference string) ([]byte, error) {
	v, ok := s[reference]
	if !ok || !validReference(reference) || len(v) < minSecretBytes || len(v) > maxSecretBytes {
		return nil, ErrSecretUnavailable
	}
	return append([]byte(nil), v...), nil
}

// UnavailableSecrets fails closed when no secret source is configured.
type UnavailableSecrets struct{}

func (UnavailableSecrets) Resolve(context.Context, string) ([]byte, error) {
	return nil, ErrSecretUnavailable
}

func validReference(reference string) bool {
	if !SecretReferencePattern.MatchString(reference) || strings.Contains(reference, "..") || strings.Contains(reference, "//") || strings.HasSuffix(reference, "/") {
		return false
	}
	return true
}

// redact removes any occurrence of secret material from a message.
func redact(message string, secrets ...[]byte) string {
	for _, s := range secrets {
		if len(s) > 0 {
			message = strings.ReplaceAll(message, string(s), "[REDACTED]")
		}
	}
	if len(message) > 300 {
		message = message[:300]
	}
	return message
}
