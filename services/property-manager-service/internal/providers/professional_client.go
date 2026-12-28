package providers

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/commands"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/professionalclient"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A manager works with professionals only under a live mandate whose source
// delegated "professionals.appoint". The mandate is the signed organisation
// of every call, so the work belongs to it: a new manager of the mandate
// continues the work, and nobody reaches it once the mandate has ended.
//
// The mandate gives no money and binds nobody. Contracts, prices, tenders and
// payments stay with the owner, who is asked by the PROFESSIONAL_REQUEST
// command.
const appointCapability = "professionals.appoint"

const clientPath = "/professional-services/{mandate_source}/{mandate_id}"

func offered(o professionalclient.Operation) bool {
	if o.Kind == professionalclient.Discover || o.Kind == professionalclient.Commit {
		return false
	}
	for _, p := range []string{"/tenders", "/bids", "/my-data", "/passport-consents", "/portfolio-requests", "/mandates/{id}/review", "/mandates/{id}/handover", "/mandates/{id}/ai-consent"} {
		if strings.HasPrefix(o.Path, p) {
			return false
		}
	}
	return !strings.HasPrefix(o.Path, "/{id}")
}

// underMandate checks the mandate again on every call.
func (m *Module) underMandate(r *http.Request) (commands.Mandate, error) {
	source := chi.URLParam(r, "mandate_source")
	id, err := ids.ParseV7(chi.URLParam(r, "mandate_id"))
	if err != nil || source != "OWNER" && source != "BUSINESS" {
		return commands.Mandate{}, apperrors.InvalidRequest("mandate_source (OWNER or BUSINESS) and a canonical mandate_id are required.")
	}
	md, err := m.mandate(r.Context(), source, id)
	if err == nil && !slices.Contains(md.Capabilities, appointCapability) {
		err = apperrors.PermissionDenied("This mandate does not let you work with professionals.")
	}
	return md, err
}

// bind ties a request to the property of the mandate, whatever the body says.
func (m *Module) bind(r *http.Request, o professionalclient.Operation, body []byte) ([]byte, error) {
	if o.Method != http.MethodPost || o.Path != "/requests" {
		return body, nil
	}
	md, err := m.underMandate(r)
	if err != nil {
		return nil, err
	}
	in := map[string]any{}
	if json.Unmarshal(body, &in) != nil {
		return nil, apperrors.InvalidRequest("Send a JSON object.")
	}
	if p, ok := in["property_ref"]; ok && p != md.PropertyID.String() {
		return nil, apperrors.PermissionDenied("This mandate is for another property.")
	}
	in["property_ref"], in["party_role"], in["origin_type"], in["origin_id"] = md.PropertyID, "MANAGER", "MANAGEMENT_MANDATE", md.ID
	in["authority_reference"] = strings.ToLower(md.Source) + "-assignment:" + md.AssignmentID.String()
	return json.Marshal(in)
}

func (m *Module) gateway() professionalclient.Gateway {
	return professionalclient.Gateway{Professionals: m.professionals, Bind: m.bind,
		Authorize: func(r *http.Request, _ professionalclient.Kind) (professionalclient.Party, error) {
			md, err := m.underMandate(r)
			return professionalclient.Party{Domain: platform.DomainPropertyManager, Account: domainkit.ActorID(r.Context()), Organization: md.ID}, err
		}}
}

// ClientRoutes let a manager ask for quotes, arrange visits and read reports.
func (m *Module) ClientRoutes() []api.Route {
	g := m.gateway()
	var out []api.Route
	for _, o := range professionalclient.Operations {
		if offered(o) {
			out = append(out, api.Route{Method: o.Method, Path: clientPath + o.Path, Audience: api.Actor, Tag: "09 Professional services", Status: http.StatusOK, Handler: g.Handler(o),
				Summary: o.Summary + ". Only under a live mandate with professionals.appoint; the request and response are those of /internal/v1/professionals" + o.Path + " in the Professional Services contract."})
		}
	}
	return out
}
