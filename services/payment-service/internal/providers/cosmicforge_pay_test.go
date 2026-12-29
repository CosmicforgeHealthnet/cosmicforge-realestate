package providers

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// The header was made by the core's own webhook.Sign, during a rotation: the
// second signature is of our secret.
func TestCosmicForgePaySignatureVector(t *testing.T) {
	const body = `{"id":"evt_1","type":"payment.succeeded","livemode":false,"data":{"reference":"cf-1"}}`
	const header = "t=1798020247,v1=1c5941b2eb013072ff2857045e79b8b5d85e21d2041a21801d53349a7fe65b05,v1=2d2f05e9bc9b380461db493a924eb9db206ec8b819647634ce8f73089b33ec44"
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(time.Unix(1798020247, 0)))
		p := CosmicForgePay{webhook: security.NewSecret("whsec_vector")}
		if c, e := p.ReceiveWebhook([]byte(body), header); e != nil || c.EventType != "charge.success" || c.Reference != "cf-1" {
			t.Fatal(c, e)
		}
		p.webhook = security.NewSecret("whsec_third")
		if _, e := p.ReceiveWebhook([]byte(body), header); e == nil {
			t.Fatal("another secret's signature was accepted")
		}
		p.webhook = security.NewSecret("whsec_vector")
		time.Sleep(payTolerance + time.Second)
		if _, e := p.ReceiveWebhook([]byte(body), header); e == nil {
			t.Fatal("an old delivery was accepted")
		}
	})
}
