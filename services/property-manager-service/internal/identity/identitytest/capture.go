// Package identitytest provides a capturing identity.Mailer for tests. It
// stands in for notification-service at the HTTP boundary only; the real
// notification-service process is exercised by the e2e suite.
package identitytest

import (
	"context"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Capture records mail and can be told to fail.
type Capture struct {
	mu   sync.Mutex
	msgs []identity.Mail
	// Fail, when set, is returned by Send (simulates a notification outage).
	Fail error
}

// Send implements identity.Mailer.
func (c *Capture) Send(_ context.Context, m identity.Mail) (ids.ID, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Fail != nil {
		return ids.Nil, c.Fail
	}
	c.msgs = append(c.msgs, m)
	return ids.New(), nil
}

// SetFail sets or clears the simulated failure.
func (c *Capture) SetFail(err error) {
	c.mu.Lock()
	c.Fail = err
	c.mu.Unlock()
}

// Messages returns the mail sent to an address or number with template (all when empty).
func (c *Capture) Messages(destination, template string) []identity.Mail {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []identity.Mail
	for _, m := range c.msgs {
		if m.Destination == destination && (template == "" || m.Template == template) {
			out = append(out, m)
		}
	}
	return out
}

var codeRE = regexp.MustCompile(`^[0-9]{6}$`)

// Code waits for the n-th (1-based) verification code sent to email and
// returns it. Delivery is asynchronous, so it polls briefly.
func (c *Capture) Code(t testing.TB, email string, n int) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if msgs := c.Messages(email, identity.TemplateVerificationCode); len(msgs) >= n {
			code := msgs[n-1].Variables["code"]
			if !codeRE.MatchString(code) {
				t.Fatalf("malformed code %q", code)
			}
			return code
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no verification code #%d for %s", n, email)
	return ""
}
