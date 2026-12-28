package domaintest

import (
	"net/http/httptest"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// NewRecorder starts a signed recording contract double of svc on this kit's
// key registry and returns it with its base URL. It proves request shape and
// failure handling only; cross-service certification runs real processes.
func (k *Kit) NewRecorder(svc platform.Service, reply func(Call) (int, any)) (*FakeBusiness, string) {
	f := &FakeBusiness{t: k.T, verifier: verifierFor(k.T, k.registry, svc), Reply: reply}
	f.server = httptest.NewServer(f)
	k.T.Cleanup(f.server.Close)
	return f, f.server.URL
}

// LastCode returns the newest one-time code sent to email.
func LastCode(calls []Call, email string) string {
	for i := len(calls) - 1; i >= 0; i-- {
		d, _ := calls[i].Body["destinations"].(map[string]any)
		v, _ := calls[i].Body["variables"].(map[string]any)
		if to, _ := d["email"].(string); strings.EqualFold(to, email) {
			if code, _ := v["code"].(string); code != "" {
				return code
			}
		}
	}
	return ""
}
