package originfixture

import (
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Read mounts only the canonical user reads under test. The separate process
// suite exercises the production bridges with the pinned database name.
type Read func(http.ResponseWriter, *http.Request, ids.ID, ids.ID, ids.ID)

func (v Read) ServeCanonical(w http.ResponseWriter, r *http.Request, account, session, org ids.ID) {
	if r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	v(w, r, account, session, org)
}

func (Read) ServeInternal(w http.ResponseWriter, r *http.Request) {
	http.NotFound(w, r)
}
