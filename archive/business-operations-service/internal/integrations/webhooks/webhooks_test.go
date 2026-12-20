package webhooks

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAllowedAddressRefusesEveryNonPublicRange(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "10.1.2.3", "172.16.0.9", "192.168.1.1", "100.64.0.1", "169.254.169.254", "169.254.1.1", "0.0.0.0", "224.0.0.1", "240.0.0.1", "255.255.255.255",
		"198.18.0.1", "192.0.2.10", "::1", "::", "fe80::1", "fd00:ec2::254", "fc00::1", "::ffff:127.0.0.1", "::ffff:93.184.216.34", "64:ff9b::a00:1", "2001:db8::1", "2002:a00:1::1", "ff02::1", "100.100.100.200"} {
		if AllowedAddress(netip.MustParseAddr(raw), false) {
			t.Fatalf("%s accepted", raw)
		}
	}
	for _, raw := range []string{"93.184.216.34", "8.8.8.8", "2606:4700:4700::1111"} {
		if !AllowedAddress(netip.MustParseAddr(raw), false) {
			t.Fatalf("%s refused", raw)
		}
	}
	// The test-only loopback allowance covers loopback only.
	if !AllowedAddress(netip.MustParseAddr("127.0.0.1"), true) || AllowedAddress(netip.MustParseAddr("10.0.0.1"), true) || AllowedAddress(netip.MustParseAddr("169.254.169.254"), true) {
		t.Fatal("loopback allowance widened")
	}
}

func TestCheckURLPolicy(t *testing.T) {
	for _, bad := range []string{"http://partner.example.com/h", "https://user:pw@partner.example.com/h", "https://localhost/h", "https://svc.internal/h", "https://10.0.0.1/h", "https://[::1]/h", "https://[::ffff:10.0.0.1]/h",
		"https://169.254.169.254/latest/meta-data", "https://[fd00:ec2::254]/", "https://partner.example.com:22/h", "https://partner.example.com/h#frag", "https://" + strings.Repeat("a", 500) + ".com/"} {
		if _, err := CheckURL(bad); err == nil {
			t.Fatalf("%s accepted", bad)
		}
	}
	for _, good := range []string{"https://hooks.partner.example.com/cf", "https://partner.example.com:8443/h?x=1", "https://93.184.216.34/h"} {
		if _, err := CheckURL(good); err != nil {
			t.Fatalf("%s refused: %v", good, err)
		}
	}
}

func TestNewClientRejectsLoopbackOutsideTest(t *testing.T) {
	for _, env := range []string{"production", "staging", "development", ""} {
		if _, err := NewClient(ClientConfig{Environment: env, AllowLoopbackForTests: true}); err == nil {
			t.Fatalf("loopback enabled in %q", env)
		}
	}
	if _, err := NewClient(ClientConfig{Environment: "test", AllowLoopbackForTests: true}); err != nil {
		t.Fatal(err)
	}
}

type fixedResolver map[string][]string

func (f fixedResolver) LookupIPAddr(_ context.Context, host string) ([]net.IPAddr, error) {
	out := []net.IPAddr{}
	for _, s := range f[host] {
		out = append(out, net.IPAddr{IP: net.ParseIP(s)})
	}
	if len(out) == 0 {
		return nil, errors.New("no such host")
	}
	return out, nil
}

func TestDialRefusesPrivateMixedAndConnectTimeAddresses(t *testing.T) {
	c, err := NewClient(ClientConfig{Resolver: fixedResolver{"private.example.com": {"10.0.0.8"}, "metadata.example.com": {"169.254.169.254"}, "mixed.example.com": {"93.184.216.34", "127.0.0.1"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"private.example.com", "metadata.example.com", "mixed.example.com"} {
		if _, err := c.dialContext(t.Context(), "tcp", host+":443"); !errors.Is(err, ErrUnsafeDestination) {
			t.Fatalf("%s dial %v", host, err)
		}
		if _, err := c.Post(t.Context(), "https://"+host+"/hook", nil, []byte(`{}`)); ClassOf(err) != ClassUnsafeDestination {
			t.Fatalf("%s post %v", host, err)
		}
	}
	public, err := NewClient(ClientConfig{Resolver: fixedResolver{"partner.example.com": {"93.184.216.34", "2606:4700:4700::1111"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := public.Vet(t.Context(), "https://partner.example.com/hook"); err != nil {
		t.Fatalf("public answer refused: %v", err)
	}
	// The socket-level control re-checks the address actually connected.
	for _, addr := range []string{"127.0.0.1:443", "10.0.0.1:443", "[::1]:443", "169.254.169.254:80", "[::ffff:10.0.0.1]:443"} {
		if err := c.control("tcp4", addr, nil); !errors.Is(err, ErrUnsafeDestination) {
			t.Fatalf("control accepted %s", addr)
		}
	}
	if err := c.control("tcp4", "93.184.216.34:443", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Post(t.Context(), "https://x.example.com/", nil, make([]byte, 300<<10)); ClassOf(err) != ClassPayloadTooLarge {
		t.Fatalf("oversized request %v", err)
	}
}

func TestSignatureIsHMACOverTimestampDotBodyWithReplayWindow(t *testing.T) {
	secret := []byte(strings.Repeat("s", 32))
	next := []byte(strings.Repeat("n", 32))
	body := []byte(`{"id":"x"}`)
	now := time.Now()
	header := SignatureHeader([][]byte{secret, next}, now.Unix(), body)
	if strings.Count(header, "v1=") != 2 {
		t.Fatal(header)
	}
	ts := strconv.FormatInt(now.Unix(), 10)
	if !VerifySignature(secret, header, ts, body, now) || !VerifySignature(next, header, ts, body, now) {
		t.Fatal("valid signature rejected")
	}
	if VerifySignature([]byte(strings.Repeat("x", 32)), header, ts, body, now) || VerifySignature(secret, header, ts, []byte(`{"id":"y"}`), now) {
		t.Fatal("forged signature accepted")
	}
	if VerifySignature(secret, header, ts, body, now.Add(6*time.Minute)) {
		t.Fatal("stale timestamp accepted")
	}
}

func TestProjectionAllowListDropsUnauthorizedFields(t *testing.T) {
	payload, _ := json.Marshal(map[string]any{"organisation_id": "o", "target_id": "t", "property_id": "p", "operation": "CREATED", "version": 2,
		"snapshot": map[string]any{"reservation_id": "r", "state": "CONFIRMED", "amount_minor": 1000, "reason": "guest phone +2348000000000", "guests": []any{map[string]any{"name": "Ada"}}, "risk_status": "REVIEW", "payment_reference": "card"}})
	out, err := Project("reservation.created.v1", payload)
	if err != nil {
		t.Fatal(err)
	}
	attrs := out["attributes"].(map[string]any)
	for _, forbidden := range []string{"reason", "guests", "risk_status", "payment_reference"} {
		if _, ok := attrs[forbidden]; ok {
			t.Fatalf("%s projected", forbidden)
		}
	}
	if attrs["state"] != "CONFIRMED" || attrs["reservation_id"] != "r" || out["resource_id"] != "t" {
		t.Fatalf("projection %v", out)
	}
	if _, err := Project("business.staff.updated.v1", payload); !errors.Is(err, ErrUnsupportedEvent) {
		t.Fatal("unsupported event projected")
	}
	if !Supported(KindFinance, "finance.obligation.updated.v1") || Supported(KindGuest, "reservation.created.v1") || SchemaVersion("reservation.created.v1") != 1 {
		t.Fatal("registry mapping")
	}
}

func TestBackoffHealthAndSecrets(t *testing.T) {
	d := &Dispatcher{BaseBackoff: 10 * time.Second, MaxBackoff: time.Minute}
	for attempt := 1; attempt <= 10; attempt++ {
		got := d.Backoff(attempt)
		ceiling := min(10*time.Second<<(attempt-1), time.Minute)
		if got < ceiling/2 || got > ceiling {
			t.Fatalf("attempt %d backoff %s outside [%s,%s]", attempt, got, ceiling/2, ceiling)
		}
	}
	for _, c := range []struct {
		in   []string
		want string
	}{{nil, "HEALTHY"}, {[]string{"DELIVERED", "DELIVERED"}, "HEALTHY"}, {[]string{"DELIVERED", "RETRY"}, "DEGRADED"}, {[]string{"QUARANTINED", "DELIVERED"}, "FAILING"}, {[]string{"RETRY", "RETRY", "RETRY"}, "FAILING"}} {
		if got, _ := HealthStatus(c.in); got != c.want {
			t.Fatalf("%v => %s", c.in, got)
		}
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "partners"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "partners", "hmac"), []byte(strings.Repeat("k", 40)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "partners", "short"), []byte("tiny"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := FileSecrets{Dir: dir}
	if v, err := f.Resolve(t.Context(), "partners/hmac"); err != nil || string(v) != strings.Repeat("k", 40) {
		t.Fatalf("resolve %q %v", v, err)
	}
	for _, ref := range []string{"partners/short", "../etc/passwd", "partners/../partners/hmac", "/abs", "missing", "Partners/HMAC"} {
		if _, err := f.Resolve(t.Context(), ref); !errors.Is(err, ErrSecretUnavailable) {
			t.Fatalf("%s resolved", ref)
		}
	}
	if _, err := (UnavailableSecrets{}).Resolve(t.Context(), "partners/hmac"); err == nil {
		t.Fatal("unconfigured secrets resolved")
	}
	s := &Sender{Secrets: StaticSecrets{"cur": []byte(strings.Repeat("c", 32)), "nxt": []byte(strings.Repeat("n", 32)), "old": []byte(strings.Repeat("o", 32))}}
	now := time.Now()
	if got, err := s.Resolve(t.Context(), SigningKeys{Current: "cur", Next: "nxt"}, now); err != nil || len(got) != 2 {
		t.Fatalf("rotation keys %d %v", len(got), err)
	}
	if got, _ := s.Resolve(t.Context(), SigningKeys{Current: "cur", Previous: "old", PreviousUntil: now.Add(-time.Second)}, now); len(got) != 1 {
		t.Fatal("expired predecessor still signs")
	}
	if _, err := s.Resolve(t.Context(), SigningKeys{Current: "cur", Next: "missing"}, now); err == nil {
		t.Fatal("unresolvable successor did not fail closed")
	}
}
