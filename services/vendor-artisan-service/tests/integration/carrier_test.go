package integration

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

type testCarrier struct {
	contract   *usecases.CarrierContract
	t          *testing.T
	calls      int
	key        []byte
	quote, job ids.ID
	digest     string
	expires    time.Time
}

func (d *testCarrier) Exchange(_ context.Context, in usecases.CarrierRequest) (usecases.CarrierStatus, string, error) {
	d.calls++
	if d.calls == 1 {
		d.digest = in.Digest
		d.expires = time.Now().UTC().Truncate(time.Microsecond).Add(10 * time.Minute)
	}
	if d.digest != in.Digest || in.Key != in.Terms.ID.String()+":"+in.Operation || in.Terms.Mode != "KARRYAM" || in.Terms.Destination.IsZero() {
		d.t.Fatal("incorrect transport identity")
	}
	r := usecases.CarrierStatus{Contract: d.contract, ID: in.Terms.ID, Digest: d.digest, Quote: &d.quote, Fee: 2500, Expires: d.expires}
	switch d.calls {
	case 1:
		return r, "", errors.New("outage")
	case 2:
		r.State = "QUOTED"
		r.Version = 1
		return r, "bad signature", nil
	case 3:
		r.State = "QUOTED"
		r.Version = 1
	case 4:
		if in.Operation != "BOOK" || in.Quote == nil || *in.Quote != d.quote {
			d.t.Fatal("missing quote")
		}
		r.State = "BOOKED"
		r.Version = 2
		r.Job = &d.job
	case 5, 6:
		if in.Operation != "STATUS" || in.Job == nil || *in.Job != d.job {
			d.t.Fatal("missing transport job")
		}
		r.State = "DISPATCHED"
		r.Version = 3
		r.Job = &d.job
	case 7:
		proof := ids.New()
		r.State = "DELIVERED"
		r.Version = 4
		r.Job = &d.job
		r.Proof = &proof
	default:
		d.t.Fatal("unexpected carrier request")
	}
	raw, _ := json.Marshal(r)
	return r, security.HMACSHA256Hex(d.key, raw), nil
}
