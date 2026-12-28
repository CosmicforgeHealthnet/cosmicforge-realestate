package centraladmin

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/catalogue"
	sharedcfg "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

const instanceID = "realestate-admin-test-1"

type vectors struct {
	Now           time.Time         `json:"now"`
	URI           string            `json:"uri"`
	Body          string            `json:"body"`
	ServiceKey    string            `json:"service_key"`
	DelegationKey string            `json:"delegation_key"`
	Headers       map[string]string `json:"headers"`
	Delegation    []string          `json:"delegation"` // header, claims, signature
	Canonical     string            `json:"canonical"`
	Digest        string            `json:"digest"`
}

func load(t *testing.T) (v vectors, services, delegations map[string]Key) {
	t.Helper()
	raw, err := os.ReadFile("testdata/vectors.json")
	if err == nil {
		err = json.Unmarshal(raw, &v)
	}
	if err != nil {
		t.Fatal(err)
	}
	s, d := sha256.Sum256([]byte(v.ServiceKey)), sha256.Sum256([]byte(v.DelegationKey))
	end := v.Now.Add(time.Hour)
	return v, map[string]Key{"svc-1": {ServiceID: Caller, Secret: s[:], NotAfter: end}}, map[string]Key{"del-1": {Secret: d[:], NotAfter: end}}
}

// The reference implementation made these; the same bytes must be accepted
// here, and any change to them refused.
func TestReferenceVectors(t *testing.T) {
	v, services, delegations := load(t)
	if raw, err := Canonical(json.RawMessage(v.Body)); err != nil || string(raw) != v.Canonical {
		t.Fatalf("canonical %s, want %s (%v)", raw, v.Canonical, err)
	}
	if d, _ := Digest(json.RawMessage(v.Body)); d != v.Digest {
		t.Fatal(d, v.Digest)
	}
	headers := func() http.Header {
		h := http.Header{}
		for k, x := range v.Headers {
			h.Set(k, x)
		}
		return h
	}
	verify := func(h http.Header, method, uri, body string, now time.Time) error {
		_, err := VerifyRequest(h, method, uri, []byte(body), services, now)
		return err
	}
	if err := verify(headers(), "POST", v.URI, v.Body, v.Now); err != nil {
		t.Fatal(err)
	}
	twice, renamed := headers(), headers()
	twice.Add("X-Cf-Nonce", v.Headers["x-cf-nonce"])
	renamed.Set("X-Cf-Service-Id", "another-service")
	for name, err := range map[string]error{
		"method": verify(headers(), "PUT", v.URI, v.Body, v.Now), "address": verify(headers(), "POST", v.URI+"1", v.Body, v.Now), "body": verify(headers(), "POST", v.URI, v.Body+" ", v.Now),
		"late": verify(headers(), "POST", v.URI, v.Body, v.Now.Add(31*time.Second)), "early": verify(headers(), "POST", v.URI, v.Body, v.Now.Add(-31*time.Second)),
		"ended key": verify(headers(), "POST", v.URI, v.Body, v.Now.Add(2*time.Hour)), "two nonces": verify(twice, "POST", v.URI, v.Body, v.Now), "other caller": verify(renamed, "POST", v.URI, v.Body, v.Now), "unsigned": verify(http.Header{}, "POST", v.URI, v.Body, v.Now),
	} {
		if err == nil {
			t.Error("accepted:", name)
		}
	}
	check := func(token, instance, uri string, now time.Time) error {
		_, err := VerifyDelegation(token, instance, "POST", uri, []byte(v.Body), delegations, now)
		return err
	}
	token := strings.Join(v.Delegation, ".")
	d, err := VerifyDelegation(token, instanceID, "POST", v.URI, []byte(v.Body), delegations, v.Now)
	if err != nil || d.Subject != "staff-42" || !d.Fresh(v.Now) || d.Fresh(v.Now.Add(RecentFactor)) {
		t.Fatal(d, err)
	}
	part := v.Delegation
	none := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"cf-product-delegation+jwt","kid":"del-1"}`))
	for name, err := range map[string]error{
		"instance": check(token, "realestate-admin-test-2", v.URI, v.Now), "address": check(token, instanceID, "/other", v.Now), "ended": check(token, instanceID, v.URI, v.Now.Add(31*time.Second)),
		"no algorithm": check(none+"."+part[1]+".", instanceID, v.URI, v.Now), "unsigned": check(part[0]+"."+part[1]+"."+strings.Repeat("A", 43), instanceID, v.URI, v.Now), "rubbish": check("a.b", instanceID, v.URI, v.Now),
	} {
		if err == nil {
			t.Error("accepted:", name)
		}
	}
}

func enrolled(t *testing.T) *Config {
	_, services, delegations := load(t)
	seed := sha256.Sum256([]byte("test signer"))
	return &Config{InstanceID: instanceID, Environment: "test", Market: "NG", Build: "0123456789abcdef", Revision: 3, SigningKeyID: "manifest-1", SigningKey: ed25519.NewKeyFromSeed(seed[:]), ServiceKeys: services, Delegations: delegations, Collector: ids.New()}
}

func TestManifest(t *testing.T) {
	c := enrolled(t)
	c.Commands = []string{"companies.decide", "payments.refund.request"}
	if _, ok := catalogue.Find("payments.refund.request"); !ok {
		c.Commands = c.Commands[:1]
	}
	if err := c.Check(); err != nil {
		t.Fatal(err)
	}
	signed, err := c.Manifest(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := Encode(signed)
	if err != nil || len(raw) > 1<<20 {
		t.Fatal(len(raw), err)
	}
	if path := os.Getenv("CF_CENTRAL_MANIFEST"); path != "" { // for the reference verifier
		if err = os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var got struct {
		Manifest  json.RawMessage
		Signature struct{ Value string }
	}
	if err = json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	body, _ := Canonical(got.Manifest)
	sig, _ := base64.RawURLEncoding.DecodeString(got.Signature.Value)
	if !ed25519.Verify(c.SigningKey.Public().(ed25519.PublicKey), body, sig) {
		t.Fatal("the signature does not cover what is sent")
	}
	var m struct {
		Capabilities []struct {
			ID, Kind, State string
			RequestSchema   json.RawMessage `json:"request_schema"`
			Blockers        []any
		}
	}
	if err = json.Unmarshal(got.Manifest, &m); err != nil {
		t.Fatal(err)
	}
	for _, x := range m.Capabilities {
		on := x.ID == "companies.decide" || len(c.Commands) == 2 && x.ID == c.Commands[1]
		if x.Kind == "COMMAND" && (on != (x.State == "AVAILABLE") || on == (string(x.RequestSchema) == "null") || on == (len(x.Blockers) > 0)) {
			t.Error(x.ID, x.State, string(x.RequestSchema), x.Blockers)
		}
	}
}

// Nothing is connected by default, and half an enrolment connects nothing.
func TestEnrolment(t *testing.T) {
	full := map[string]string{
		"CENTRALIZED_ADMIN_ENABLED": "true", "CENTRALIZED_ADMIN_INSTANCE_ID": instanceID, "CENTRALIZED_ADMIN_SIGNING_KEY_ID": "manifest-1", "CENTRALIZED_ADMIN_SIGNING_KEY": base64.StdEncoding.EncodeToString(make([]byte, 32)),
		"CENTRALIZED_ADMIN_SERVICE_KEYS":      `{"svc-1":{"service_id":"hq-product-integration-core","key_b64url":"` + base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("s", 32))) + `","not_after":"2030-01-01T00:00:00Z"}}`,
		"CENTRALIZED_ADMIN_DELEGATION_KEYS":   `{"del-1":{"key_b64url":"` + base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("d", 32))) + `","not_after":"2030-01-01T00:00:00Z"}}`,
		"CENTRALIZED_ADMIN_COLLECTOR_ACCOUNT": ids.New().String(), "CENTRALIZED_ADMIN_COMMANDS": "companies.decide",
	}
	try := func(change map[string]string) (*Config, error) {
		env := maps.Clone(full)
		maps.Copy(env, change)
		for k, v := range env {
			t.Setenv(k, v)
		}
		c, err := Load(sharedcfg.New(), "staging")
		if c != nil {
			c.Build = "0123456789abcdef"
			err = c.Check()
		}
		return c, err
	}
	if c, err := try(map[string]string{"CENTRALIZED_ADMIN_ENABLED": "false"}); c != nil || err != nil {
		t.Fatal("connected without being enabled", err)
	}
	if c, err := try(nil); c == nil || err != nil || c.Environment != "staging" {
		t.Fatal(c, err)
	}
	for _, change := range []map[string]string{
		{"CENTRALIZED_ADMIN_SIGNING_KEY": "nonsense"}, {"CENTRALIZED_ADMIN_SERVICE_KEYS": "{}"}, {"CENTRALIZED_ADMIN_INSTANCE_ID": ""}, {"CENTRALIZED_ADMIN_COLLECTOR_ACCOUNT": ""},
		{"CENTRALIZED_ADMIN_DELEGATION_KEYS": `{"del-1":{"key_b64url":"c2hvcnQ","not_after":"2030-01-01T00:00:00Z"}}`}, {"CENTRALIZED_ADMIN_DELEGATION_KEYS": strings.ReplaceAll(full["CENTRALIZED_ADMIN_SERVICE_KEYS"], "svc-1", "del-1")},
		{"CENTRALIZED_ADMIN_COMMANDS": "owners.account.view"}, {"CENTRALIZED_ADMIN_COMMANDS": "everything"},
	} {
		if _, err := try(change); err == nil {
			t.Error("accepted", change)
		}
	}
}
