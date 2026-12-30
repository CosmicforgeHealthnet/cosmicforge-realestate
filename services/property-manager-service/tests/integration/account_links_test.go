package integration

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestManagerAccountLinks(t *testing.T) {
	k := newKit(t)
	d := k.SignUp("tola@links.test", "INDEPENDENT_MANAGER")
	who := domainkit.LinkActor{Account: ids.MustParse(d["account_id"].(string)), Session: ids.MustParse(d["session_id"].(string))}
	domaintest.AccountLinks(k.Kit, who, "tola@links.test", domaintest.Phone("tola@links.test"),
		func(who domainkit.LinkActor, method, path, key string, body any) domaintest.Response {
			if who.Account.IsZero() {
				return k.Public(method, path, body, nil)
			}
			return k.ActorWithHeaders(who.Account, method, path, key, body, map[string]string{"Authorization": "Bearer " + d["access_token"].(string)})
		})
}
