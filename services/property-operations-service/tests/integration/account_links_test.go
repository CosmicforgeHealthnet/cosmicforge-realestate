package integration

import (
	"encoding/json"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func TestOwnerAccountLinks(t *testing.T) {
	f, _ := canonicalFixture(t)
	p := &person{email: "fola@links.invalid", phone: "+2348030000079"}
	me := f.join(p)
	(&domaintest.Links{T: t, Service: f.rt.Links, Self: platform.PropertyOperationsService, Key: testkit.SigningKey(t, "property-operations-service-links"),
		Who: domainkit.LinkActor{Account: me.ActorID, Session: me.ActorSessionID}, Email: p.email, Phone: p.phone,
		Call: func(who domainkit.LinkActor, method, path, key string, body any) domaintest.Response {
			actor := serviceauth.Delegation{}
			if !who.Account.IsZero() {
				actor = me
			}
			c := f.keyed(actor, key, method, path, body)
			out := domaintest.Response{Status: c.status, Raw: []byte(c.raw)}
			_ = json.Unmarshal(out.Raw, &out.Body)
			return out
		},
		Suspend: func() {
			f.exec(`UPDATE po_owner.owner_accounts SET status='RESTRICTED',status_reason='TEST',updated_at=now() WHERE account_id=(SELECT source_account_id FROM property_operations.account_origins WHERE account_id=$1 AND origin='OWNER')`, me.ActorID)
		}}).Run()
}
