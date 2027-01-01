package engagements

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"net/http/httptest"
	"testing"
)

func TestClientTransferIntent(t *testing.T) {
	c := &core.C{R: httptest.NewRequest("POST", "/files", nil)}
	c.R.Header.Set("Idempotency-Key", "upload-one")
	p := Party{Domain: platform.DomainPropertyManager, ID: ids.New(), Org: ids.New()}
	key := mediaIntent(c, p, "client-upload")
	if key != mediaIntent(c, p, "client-upload") {
		t.Fatal("request retry changed media key")
	}
	complete := "client-complete:" + ids.New().String()
	finish := mediaIntent(c, p, complete)
	if key == finish || finish != mediaIntent(c, p, complete) || finish == mediaIntent(c, p, "client-complete:"+ids.New().String()) {
		t.Fatal("completion not bound to exact file")
	}
	other := p
	other.Org = ids.New()
	if key == mediaIntent(c, other, "client-upload") {
		t.Fatal("cross-mandate replay")
	}
	other = p
	other.ID = ids.New()
	if key == mediaIntent(c, other, "client-upload") {
		t.Fatal("cross-actor replay")
	}
	c.R.Header.Set("Idempotency-Key", "upload-two")
	if key == mediaIntent(c, p, "client-upload") {
		t.Fatal("separate request inherited existing upload")
	}
}
