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
func init() { carrierFactory, insurerFactory = fixtureCarrier, fixtureInsurer }

func fixtureCarrier(rt *domainkit.Runtime) (CarrierPort, []byte) {
	if p := fixturePeer(rt, "CF_TEST_CARRIER"); p != nil {
		return localCarrier{p}, p.key
	}
	return nil, nil
}

func fixtureInsurer(rt *domainkit.Runtime) Insurer {
	if p := fixturePeer(rt, "CF_TEST_INSURER"); p != nil {
		return localInsurer{p}
	}
	return nil
}

func fixturePeer(rt *domainkit.Runtime, name string) *localPeer {
	cfg := rt.Cfg
	if cfg.Environment != "test" || cfg.Loader == nil {
		return nil
	}
	addr, err := netip.ParseAddrPort(cfg.Loader.String(name+"_ADDR", ""))
	if err != nil || !addr.Addr().IsLoopback() || addr.Addr().Zone() != "" || addr.Port() == 0 {
		return nil
	}
	key, err := base64.RawURLEncoding.DecodeString(cfg.Loader.Secret(name+"_KEY", false).Reveal())
	if err != nil || len(key) != 32 {
		return nil
	}
	return &localPeer{
		url: "http://" + addr.String() + "/exchange", key: key,
		client: &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

type localCarrier struct{ peer *localPeer }

func (c localCarrier) Exchange(ctx context.Context, in CarrierRequest) (CarrierStatus, string, error) {
	var out CarrierStatus
	signature, err := c.peer.exchange(ctx, in, &out)
	if err != nil {
		return CarrierStatus{}, "", err
	}
	return out, signature, nil
}

type localInsurer struct{ peer *localPeer }

func (c localInsurer) Reconcile(ctx context.Context, in Referral) (InsurerDecision, error) {
	var out InsurerDecision
	if _, err := c.peer.exchange(ctx, in, &out); err != nil {
		return InsurerDecision{}, err
	}
	return out, nil
}

type localPeer struct {
	url    string
	key    []byte
	client *http.Client
}

func (c *localPeer) exchange(ctx context.Context, in, out any) (string, error) {
	raw, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Contract-Signature", security.HMACSHA256Hex(c.key, raw))
	res, err := c.client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	const limit = 16384
	if res.StatusCode != http.StatusOK {
		return "", errors.New("contract fixture unavailable")
	}
	raw, err = io.ReadAll(io.LimitReader(res.Body, limit+1))
	signature := res.Header.Get("X-Contract-Signature")
	if err != nil || len(raw) > limit || !security.VerifyHMACSHA256Hex(c.key, raw, signature) || json.Unmarshal(raw, out) != nil {
		return "", errors.New("invalid contract fixture response")
	}
	return signature, nil
}
