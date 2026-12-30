package integration

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func signedIn(k *domaintest.Kit, email string) domainkit.LinkActor {
	d := k.Session(email).Data()
	return domainkit.LinkActor{Account: ids.MustParse(d["account_id"].(string)), Session: ids.MustParse(d["session_id"].(string))}
}

func TestProviderAccountLinks(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	domaintest.AccountLinks(k, signedIn(k, "ada@links.test"), "ada@links.test", domaintest.Phone("ada@links.test"))
}
