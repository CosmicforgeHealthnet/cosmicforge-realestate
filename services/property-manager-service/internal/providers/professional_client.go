package providers

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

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
	if o.Kind == professionalclient.Discover {
		return o.Method == http.MethodGet && (o.Path == "/offerings" || o.Path == "/offerings/{id}")
	}
	if o.Kind == professionalclient.Commit {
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
	if err == nil {
		err = m.confirmAppointmentPower(r, md)
	}
	return md, err
}

// A fresh projection can still precede a revocation event. Ask the source on
// every request, including downloads, upload completion and conversation reads.
func (m *Module) confirmAppointmentPower(r *http.Request, md commands.Mandate) error {
	denied := apperrors.PermissionDenied("This mandate does not let you work with professionals.")
	if !slices.Contains(md.Capabilities, appointCapability) {
		return denied
	}
	var decision struct {
		Assignment ids.ID    `json:"assignment_id"`
		Allowed    bool      `json:"allowed"`
		State      string    `json:"state"`
		Expires    time.Time `json:"expires_at"`
		Version    int64     `json:"permission_version"`
	}
	path := "/manager-authorizations/" + md.AssignmentID.String() + "?property_id=" + md.PropertyID.String() + "&capability=" + appointCapability
	var err error
	switch {
	case md.Source == "OWNER" && md.PermissionVersion != nil:
		err = m.rt.CallOwner(r.Context(), md.ManagerAccountID, http.MethodGet, path, "", nil, &decision)
	case md.Source == "BUSINESS" && md.OrganisationID != nil:
		err = m.rt.CallBusiness(r.Context(), *md.OrganisationID, http.MethodGet, path, "", nil, &decision)
	default:
		return denied
	}
	if err != nil {
		return err
	}
	if !decision.Allowed || decision.Assignment != md.AssignmentID || !decision.Expires.After(m.rt.Now()) ||
		(decision.State != "ACTIVE" && decision.State != "EXPIRING") {
		return denied
	}
	if md.Source == "OWNER" && decision.Version != *md.PermissionVersion {
		return apperrors.Conflict("MANDATE_STALE", "The owner changed your permissions. Refresh your mandate.")
	}
	return nil
}

// bind ties a request to the property of the mandate, whatever the body says.
func bind(md commands.Mandate, o professionalclient.Operation, body []byte) ([]byte, error) {
	if o.Method == http.MethodPost && o.Path == "/bookings/{id}/answer" {
		var fields map[string]json.RawMessage
		if json.Unmarshal(body, &fields) != nil || fields == nil {
			return nil, apperrors.InvalidRequest("Send a booking response.")
		}
		for field, value := range fields {
			if strings.EqualFold(field, "scope") || strings.EqualFold(field, "allows_access") && string(value) != "false" {
				return nil, apperrors.PermissionDenied("Confirm the visit separately from permission to enter the property.")
			}
		}
	}
	if o.Method != http.MethodPost || o.Path != "/requests" {
		return body, nil
	}
	in := map[string]any{}
	if json.Unmarshal(body, &in) != nil || in == nil {
		return nil, apperrors.InvalidRequest("Send a JSON object.")
	}
	if p, ok := in["property_ref"]; ok && p != md.PropertyID.String() {
		return nil, apperrors.PermissionDenied("This mandate is for another property.")
	}
	// Only the property is attested by this mandate. A project or sale
	// needs its own authority, which the proxy cannot attest.
	for key := range in {
		switch strings.ToLower(key) {
		case "project_ref", "sale_ref":
			return nil, apperrors.PermissionDenied("Project and sale references require separate authority.")
		case "origin_id", "origin_type", "party_role", "authority_reference", "property_ref":
			delete(in, key)
		}
	}
	in["property_ref"], in["party_role"], in["origin_type"], in["origin_id"] = md.PropertyID, "MANAGER", "MANAGEMENT_MANDATE", md.ID
	in["authority_reference"] = strings.ToLower(md.Source) + "-assignment:" + md.AssignmentID.String()
	return json.Marshal(in)
}

const waiveConflict = "/requests/{id}/conflict/waive"

// Use one source decision per HTTP request. The gateway gets its actor,
// organisation and request facts from the same verified mandate.
func (m *Module) scopedHandler(o professionalclient.Operation) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if o.Path == waiveConflict {
			if m.stepUp == nil {
				domainkit.Fail(w, r, apperrors.PermissionDenied("Confirm your identity before waiving a conflict."))
				return
			}
			if err := m.stepUp(r.Context()); err != nil {
				domainkit.Fail(w, r, err)
				return
			}
		}
		md, err := m.underMandate(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if o.Path == "/timeline" {
			q := r.URL.Query()
			if q.Has("project_ref") || (q.Has("property_ref") && (len(q["property_ref"]) != 1 || q.Get("property_ref") != md.PropertyID.String())) {
				domainkit.Fail(w, r, apperrors.PermissionDenied("This mandate is for another property."))
				return
			}
			r.URL.RawQuery = "property_ref=" + md.PropertyID.String()
		}
		g := professionalclient.Gateway{Professionals: m.professionals,
			Bind: func(_ *http.Request, op professionalclient.Operation, body []byte) ([]byte, error) {
				return bind(md, op, body)
			},
			Authorize: func(r *http.Request, _ professionalclient.Kind) (professionalclient.Party, error) {
				return professionalclient.Party{Domain: platform.DomainPropertyManager, Account: domainkit.ActorID(r.Context()), Organization: md.ID}, nil
			},
		}
		g.Handler(o)(w, r)
	}
}

// ClientRoutes let a manager ask for quotes, arrange visits and read reports.
func (m *Module) ClientRoutes() []api.Route {
	var out []api.Route
	for _, o := range professionalclient.Operations {
		if offered(o) {
			if o.Path == waiveConflict {
				o.Summary += " after step-up on this session"
			}
			out = append(out, api.Route{Method: o.Method, Path: clientPath + o.Path, Audience: api.Actor, Tag: "09 Professional services", Status: http.StatusOK, Handler: m.scopedHandler(o),
				Summary: o.Summary + ". Only under a live mandate with professionals.appoint; the request and response are those of /internal/v1/professionals" + o.Path + " in the Professional Services contract."})
		}
	}
	return out
}
