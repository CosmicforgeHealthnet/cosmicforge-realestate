package commands

import (
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/totp"
)

// API and worker share a purpose-specific key ring. The first key protects
// new arrivals. Older keys allow a pending receipt to survive rotation.
// Never substitute a JWT key or a per-process random fallback.
type visitorKey struct {
	box    *totp.Sealer
	replay []byte
}

func loadVisitorKeys(l *config.Loader) []visitorKey {
	raw := l.Secret("PM_VISITOR_KEYS", false)
	if l.Err() != nil || raw.Reveal() == "" {
		return nil
	}
	var keys []visitorKey
	for _, token := range strings.Split(raw.Reveal(), ",") {
		secret, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(token))
		if err != nil || len(secret) != 32 {
			return nil
		}
		data, err := hkdf.Key(sha256.New, secret, nil, "property-manager/visitor/v1", 64)
		if err != nil {
			return nil
		}
		id := security.SHA256Hex(secret)[:24]
		box, err := totp.NewSealer(id, data[:32])
		if err != nil {
			return nil
		}
		keys = append(keys, visitorKey{box: box, replay: data[32:]})
	}
	return keys
}

func visitorBinding(c Command) []byte {
	return []byte(strings.Join([]string{"visitor-v1", c.ID.String(), c.ActorAccountID.String(), c.ManagerAccountID.String(), c.MandateSource, c.MandateID.String(), c.SourceAssignmentID.String(), c.PropertyID.String(), c.Action, c.Digest}, "|"))
}
func (m *Module) visitorKey(kid string) (visitorKey, error) {
	for _, key := range m.visitorKeys {
		if key.box.KeyID() == kid {
			return key, nil
		}
	}
	return visitorKey{}, apperrors.Unavailable("Visitor confirmation is unavailable. Check the original receipt before retrying.")
}

// Protect the command before the first database write. A keyed fingerprint
// prevents a short code from being checked against the PM database digest.
// Only the signed source receives the original canonical digest.
func (m *Module) protectVisitor(c Command) (Command, error) {
	if c.Action != "VIEWING_ATTEND" {
		return c, nil
	}
	var fields map[string]any
	if json.Unmarshal(c.Payload, &fields) != nil {
		return c, apperrors.InvalidRequest("Check the viewing details.")
	}
	if _, ok := fields["access_code"]; !ok {
		return c, nil
	}
	code, ok := fields["access_code"].(string)
	if !ok || len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return c, apperrors.InvalidRequest("Enter the six-digit visitor code.")
	}
	if len(m.visitorKeys) == 0 {
		return c, apperrors.Unavailable("Visitor confirmation is unavailable.")
	}
	k := m.visitorKeys[0]
	c.Digest = security.HMACSHA256Hex(k.replay, []byte(c.ID.String()+"|"+c.Digest))
	fields["visitor_key_id"] = k.box.KeyID()
	fields["access_code"] = base64.RawURLEncoding.EncodeToString(k.box.Seal([]byte(code), visitorBinding(c)))
	c.Payload, _ = json.Marshal(fields)
	return c, nil
}

func (m *Module) matchesDigest(c Command, digest string) bool {
	if c.Action == "VIEWING_ATTEND" {
		var tag struct {
			Key string `json:"visitor_key_id"`
		}
		if json.Unmarshal(c.Payload, &tag) != nil {
			return false
		}
		if tag.Key != "" {
			k, err := m.visitorKey(tag.Key)
			if err != nil {
				return false
			}
			digest = security.HMACSHA256Hex(k.replay, []byte(c.ID.String()+"|"+digest))
		}
	}
	return security.ConstantTimeEqual(c.Digest, digest)
}

// Existing unmarked receipts (and Business arrivals without a visitor code)
// remain readable. Authentication failure must never send a substituted code.
func (m *Module) visitorForSource(c Command) (Command, error) {
	if c.Action != "VIEWING_ATTEND" {
		return c, nil
	}
	failed := apperrors.Unavailable("Refresh the original viewing receipt.")
	var fields map[string]any
	if json.Unmarshal(c.Payload, &fields) != nil {
		return c, failed
	}
	if id, present := fields["visitor_key_id"]; present {
		kid, _ := id.(string)
		k, err := m.visitorKey(kid)
		if err != nil {
			return c, err
		}
		encoded, _ := fields["access_code"].(string)
		cipher, err := base64.RawURLEncoding.DecodeString(encoded)
		if err != nil {
			return c, failed
		}
		plain, err := k.box.Open(kid, cipher, visitorBinding(c))
		if err != nil {
			return c, failed
		}
		delete(fields, "visitor_key_id")
		fields["access_code"] = string(plain)
	}
	digest := Digest(c.Action, c.SourceAssignmentID, fields)
	if !m.matchesDigest(c, digest) {
		return c, failed
	}
	c.Digest = digest
	c.Payload, _ = json.Marshal(fields)
	return c, nil
}
