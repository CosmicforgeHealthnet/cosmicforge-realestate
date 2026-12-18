//go:build cf_carrier_e2e

package usecases

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// The controlled contract double is deliberately absent from normal builds.
// Use a literal loopback socket, no DNS, proxy or redirects, and a per-test key.
func init() { carrierFactory = fixtureCarrier }

func fixtureCarrier(rt *domainkit.Runtime) (CarrierPort, []byte) {
	cfg := rt.Cfg
	if cfg.Environment != "test" || cfg.Loader == nil {
		return nil, nil
	}
	addr, err := netip.ParseAddrPort(cfg.Loader.String("CF_TEST_CARRIER_ADDR", ""))
	if err != nil || !addr.Addr().IsLoopback() || addr.Addr().Zone() != "" || addr.Port() == 0 {
		return nil, nil
	}
	key, err := base64.RawURLEncoding.DecodeString(cfg.Loader.Secret("CF_TEST_CARRIER_KEY", false).Reveal())
	if err != nil || len(key) != 32 {
		return nil, nil
	}
	return &localCarrier{
		url: "http://" + addr.String() + "/exchange", key: key,
		client: &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, key
}

type localCarrier struct {
	url    string
	key    []byte
	client *http.Client
}

func (c *localCarrier) Exchange(ctx context.Context, in CarrierRequest) (CarrierStatus, string, error) {
	var out CarrierStatus
	raw, err := json.Marshal(in)
	if err != nil {
		return out, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(raw))
	if err != nil {
		return out, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Contract-Signature", security.HMACSHA256Hex(c.key, raw))
	res, err := c.client.Do(req)
	if err != nil {
		return out, "", err
	}
	defer res.Body.Close()
	const limit = 16384
	if res.StatusCode != http.StatusOK {
		return out, "", errors.New("carrier fixture unavailable")
	}
	raw, err = io.ReadAll(io.LimitReader(res.Body, limit+1))
	signature := res.Header.Get("X-Contract-Signature")
	if err != nil || len(raw) > limit || !security.VerifyHMACSHA256Hex(c.key, raw, signature) || json.Unmarshal(raw, &out) != nil {
		return CarrierStatus{}, "", errors.New("invalid carrier fixture response")
	}
	return out, signature, nil
}
