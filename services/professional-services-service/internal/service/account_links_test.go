package service

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
)

func TestProfessionalAccountLinks(t *testing.T) {
	w := newWorld(t)
	p := w.signUp("Remi")
	domaintest.AccountLinks(w.Kit, domainkit.LinkActor{Account: p.id, Session: p.session}, p.email, phoneOf(p.email))
}
