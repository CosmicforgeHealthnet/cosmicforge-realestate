//go:build cf_carrier_e2e

package usecases

import (
	"encoding/base64"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// The insurer double follows the isolation of the carrier double: only a
// loopback peer with a key of its own, and never outside the test environment.
func TestCarrierFixtureIsolationOfInsurer(t *testing.T) {
	key := base64.RawURLEncoding.EncodeToString(security.RandomBytes(32))
	build := func(environment, name, addr, secret string) Insurer {
		loader := config.FromMap(map[string]string{name + "_ADDR": addr, name + "_KEY": secret})
		return fixtureInsurer(&domainkit.Runtime{Cfg: &domainkit.Config{Environment: environment, Loader: loader}})
	}
	const name, peer = "CF_TEST_INSURER", "127.0.0.1:4444"
	if build("test", name, peer, key) == nil {
		t.Fatal("no insurer in the isolated stack")
	}
	for _, other := range []Insurer{build("production", name, peer, key), build("staging", name, peer, key), build("test", name, "192.0.2.1:4444", key), build("test", name, peer, ""), build("test", "CF_TEST_CARRIER", peer, key)} {
		if other != nil {
			t.Fatal("an insurer that nobody activated")
		}
	}
}
