package reports

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Signer makes the platform integrity signature. It proves that a signed-in,
// currently licensed account signed exactly these bytes at that time. It is
// not a qualified electronic signature and never claims to be one.
type Signer struct {
	ID  string
	key ed25519.PrivateKey
}

// NewSigner reads the 32-byte seed from base64. Without a key nothing signs.
func NewSigner(id, seed string) (*Signer, error) {
	if seed == "" {
		return nil, nil
	}
	b, err := base64.StdEncoding.DecodeString(seed)
	if err != nil || len(b) != ed25519.SeedSize || id == "" {
		return nil, errors.New("PROFESSIONAL_REPORT_SIGNING_KEY must be 32 bytes in base64 with a PROFESSIONAL_REPORT_SIGNING_KEY_ID")
	}
	return &Signer{ID: id, key: ed25519.NewKeyFromSeed(b)}, nil
}

// register stores the public half, so old signatures stay verifiable after
// a key rotation. One id never names two keys.
func (s *Signer) register(c *core.C) error {
	pub := base64.StdEncoding.EncodeToString(s.key.Public().(ed25519.PublicKey))
	if _, err := c.Exec(`INSERT INTO signing_keys(id,algorithm,public_key) VALUES($1,'Ed25519',$2) ON CONFLICT DO NOTHING`, s.ID, pub); err != nil {
		return err
	}
	ok, err := c.Exists(`signing_keys WHERE id=$1 AND public_key=$2`, s.ID, pub)
	if err == nil && !ok {
		err = core.Unavailable("The signing key")
	}
	return err
}

func (s *Signer) sign(statement string) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(s.key, []byte(statement)))
}

// Verify checks one signature against a stored public key.
func Verify(public, statement, signature string) bool {
	k, e1 := base64.StdEncoding.DecodeString(public)
	sig, e2 := base64.StdEncoding.DecodeString(signature)
	return e1 == nil && e2 == nil && len(k) == ed25519.PublicKeySize && ed25519.Verify(k, []byte(statement), sig)
}

// canonical is JSON with sorted keys, no spaces and no HTML escaping, the
// exact bytes that are hashed, stored and exported.
func canonical(v any) (string, error) {
	first, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	d := json.NewDecoder(bytes.NewReader(first))
	d.UseNumber()
	var tree any
	if err = d.Decode(&tree); err != nil {
		return "", err
	}
	var out bytes.Buffer
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	if err = e.Encode(tree); err != nil {
		return "", err
	}
	return string(bytes.TrimSpace(out.Bytes())), nil
}

func hash(s string) string { return security.SHA256Hex([]byte(s)) }

// Seal is a signed statement about something other than a report.
type Seal struct {
	Statement string
	Algorithm string
	KeyID     string
	Signature string
}

// Seal signs v in its canonical form with the service's own key.
func (s *Signer) Seal(c *core.C, v any) (Seal, error) {
	if s == nil {
		return Seal{}, core.Unavailable("The signing key")
	}
	text, err := canonical(v)
	if err != nil {
		return Seal{}, err
	}
	return Seal{text, "Ed25519", s.ID, s.sign(text)}, s.register(c)
}

// Valid checks a seal against the stored public key.
func (s Seal) Valid(c *core.C) (bool, error) {
	var public string
	found, err := c.Scan([]any{&public}, `SELECT public_key FROM signing_keys WHERE id=$1`, s.KeyID)
	return err == nil && found && Verify(public, s.Statement, s.Signature), err
}
