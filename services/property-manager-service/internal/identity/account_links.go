package identity

import (
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
)

// linkRoutes are the shared operations of the Ownesto ID and linked accounts.
func (m *Module) linkRoutes() []api.Route {
	var out []api.Route
	for _, o := range domainkit.LinkRoutes {
		r := api.Route{Method: o.Method, Path: o.Path, Audience: api.Actor, Tag: authTag, Status: o.Status, Req: o.In, NoIdempotencyKey: !o.Keyed && o.Method != http.MethodGet, Summary: strings.TrimSuffix(o.Summary, ".") + ".", Handler: http.NotFound}
		for _, q := range o.Query {
			r.Query = append(r.Query, api.Param{Name: q, Description: domainkit.LinkQuery[q]})
		}
		if m.rt != nil && m.rt.Links != nil {
			r.Handler = o.Serve(m.rt.Links, func(req *http.Request) (domainkit.LinkActor, error) {
				s, ok := SessionFrom(req.Context())
				if !ok {
					return domainkit.LinkActor{}, apperrors.AuthenticationRequired()
				}
				return domainkit.LinkActor{Account: s.AccountID, Session: s.ID}, nil
			})
		}
		out = append(out, r)
	}
	return out
}
