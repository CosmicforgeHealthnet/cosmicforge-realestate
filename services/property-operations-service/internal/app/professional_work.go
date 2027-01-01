package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/legacyview"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/go-chi/chi/v5"
)

// Work with professionals reaches the selected workspace's own origin. This
// layer proves the canonical session, the workspace and every property the
// request names, and swaps canonical property IDs for the origin's. The
// origin keeps deciding permissions, second factors, company approvals and
// payments, and answers exactly as it answers its own clients.

// workBody is the limit of the origins' own professional routes.
const workBody = 1 << 20

type canonicalHandler = func(w http.ResponseWriter, r *http.Request, account, session, organization ids.ID)

type professionalView interface {
	CanonicalProfessionals(prefix string) canonicalHandler
}

// canonicalProperty marks a field that carries a canonical property ID. Any
// other kind is a record of the origin, whose property must be granted.
const canonicalProperty authority.Work = ""

type references map[string]authority.Work

var (
	professionalReferences = references{"property_ref": canonicalProperty, "project_ref": authority.ProjectRef, "sale_ref": authority.Sale}
	propertyReference      = references{"property_id": canonicalProperty}
	// The company's record lists take either name for the same scope.
	scopeReference = references{"scope_id": canonicalProperty, "property_id": canonicalProperty}
)

// workRule describes one reviewed family of origin routes.
type workRule struct {
	record authority.Work // the resource the path names after the family
	fields references     // property references in the query and body
	scoped bool           // scope_kind says whether scope_id is a property or a unit of the company
}

// The inventory of routes is closed and every template below was reviewed;
// TestProfessionalWorkInventory fails when a family gains a route.
var workRules = map[legacyview.Origin]map[string]workRule{
	legacyview.Personal: {
		"professional-appointments": {authority.Appointment, references{"property_id": canonicalProperty, "sale_id": authority.Sale}, false},
		"project-authorizations":    {authority.Project, propertyReference, false},
		"transactions/sales":        {authority.Sale, propertyReference, false},
	},
	legacyview.Business: {
		"professional-appointments": {authority.Appointment, scopeReference, false},
		"project-authorizations":    {authority.Project, propertyReference, false},
		"data-rooms":                {authority.DataRoom, scopeReference, false},
		"due-diligence":             {authority.DueDiligence, scopeReference, false},
		"approvals":                 {"", scopeReference, true},
		"approval-policies":         {"", scopeReference, true},
	},
}

// A sale has many routes of its own. Professionals work with these.
var saleWork = map[string]bool{
	"GET ": true, "GET /{sale_id}": true, "GET /{sale_id}/data-room": true, "POST /{sale_id}/data-room": true,
	"POST /{sale_id}/data-room/documents": true, "DELETE /{sale_id}/data-room/documents/{document_id}": true,
	"POST /{sale_id}/data-room/grants": true, "POST /{sale_id}/data-room/grants/{grant_id}/revoke": true,
	"POST /{sale_id}/due-diligence": true, "PATCH /{sale_id}/due-diligence/{item_id}": true,
}

func professionalRule(route legacyview.Route) (rule workRule, record string, ok bool) {
	if route.Internal {
		return rule, "", false
	}
	base := Prefix + "/" + string(route.Origin) + "/"
	template := strings.TrimPrefix(route.Template, base)
	// Queue reads name a canonical property. Answers must instead prove
	// the property of the stored request in the selected organisation.
	if route.Origin == legacyview.Business {
		// Both families share a table. Prove the stored kind on detail and
		// transition routes so a development offer cannot be opened as a sale.
		for _, family := range []struct {
			path         string
			place, offer authority.Work
		}{
			{"market-offers", authority.MarketScope, authority.MarketOffer},
			{"development-offers", authority.DevelopmentScope, authority.DevelopmentOffer},
		} {
			switch route.Method + " " + template {
			case "GET " + family.path, "POST " + family.path:
				return workRule{fields: references{"scope_id": family.place, "property_id": family.place}}, "", true
			case "GET " + family.path + "/{id}", "POST " + family.path + "/{id}/transitions":
				part, found := strings.CutPrefix(route.LegacyPath, "/api/v1/business/"+family.path+"/")
				if route.Method == "POST" && found {
					part, found = strings.CutSuffix(part, "/transitions")
				}
				if !found || part == "" || strings.Contains(part, "/") {
					return rule, "", false
				}
				return workRule{record: family.offer}, part, true
			}
		}
		switch route.Method + " " + template {
		case "GET stay-desk/requests":
			return workRule{fields: propertyReference}, "", true
		case "POST stay-desk/requests/{id}/answer":
			path, found := strings.CutPrefix(route.LegacyPath, "/api/v1/business/stay-desk/requests/")
			id, end := strings.CutSuffix(path, "/answer")
			if !found || !end || id == "" || strings.Contains(id, "/") {
				return rule, "", false
			}
			return workRule{record: authority.StayDeskRequest}, id, true
		}
	}
	for family, rule := range workRules[route.Origin] {
		rest, found := strings.CutPrefix(template, family)
		if !found || rest != "" && rest[0] != '/' {
			continue
		}
		if family == "transactions/sales" && !saleWork[route.Method+" "+rest] {
			return workRule{}, "", false
		}
		if strings.HasPrefix(rest, "/{") {
			_, path, _ := strings.Cut(route.LegacyPath, "/"+family+"/")
			record, _, _ = strings.Cut(path, "/")
		}
		return rule, record, true
	}
	return workRule{}, "", false
}

// work is one request on behalf of a proven workspace.
type work struct {
	store     *authority.Store
	session   authority.Session
	workspace ids.ID
	origin    authority.Origin
	scope     authority.OriginScope
	property  ids.ID // the canonical property, when the request has just one
	several   bool
}

func (s API) work(ctx context.Context, session authority.Session, workspace ids.ID, origin authority.Origin) (*work, error) {
	scope, err := s.store.WorkspaceScope(ctx, session, workspace, origin)
	return &work{store: s.store, session: session, workspace: workspace, origin: origin, scope: scope}, err
}

func (k *work) saw(property ids.ID) {
	k.several = k.several || !k.property.IsZero() && k.property != property
	k.property = property
}

// resolve proves one reference and returns the ID that the origin knows.
func (k *work) resolve(ctx context.Context, kind authority.Work, value string) (string, error) {
	id, err := ids.ParseV7(value)
	if err != nil || id.String() != value {
		return "", apperrors.InvalidRequest("Use the ID of a property in this workspace.")
	}
	switch kind {
	case authority.MarketScope, authority.DevelopmentScope, authority.MarketOffer, authority.DevelopmentOffer:
		if k.origin != authority.Business {
			return "", authority.ErrUnavailable
		}
		source, property, err := k.store.OfferReference(ctx, k.session, k.workspace, k.scope, kind, id)
		if err == nil && !property.IsZero() {
			k.saw(property)
		}
		return source.String(), err
	}
	if kind == canonicalProperty {
		scope, err := k.store.WorkProperty(ctx, k.session, k.workspace, id, k.origin, k.scope)
		if err == nil {
			k.saw(id)
		}
		return scope.PropertyID.String(), err
	}
	property, _, err := k.store.WorkRecord(ctx, k.session, k.workspace, kind, id, k.origin, k.scope)
	if err == nil {
		k.saw(property)
	}
	return value, err
}

// rewrite swaps the references of a request. Go matches JSON names without
// regard to case, so another spelling of a reference is refused, not ignored.
func (k *work) rewrite(w http.ResponseWriter, r *http.Request, fields references, scoped bool) error {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return apperrors.InvalidRequest("Send a valid query.")
	}
	changed := false
	if fields["scope_id"] == authority.MarketScope || fields["scope_id"] == authority.DevelopmentScope {
		// Reject the origin's secondary property_id alias. Otherwise the
		// selected place and the final filter could disagree.
		for key, vs := range query {
			if r.Method != "GET" || len(vs) != 1 || (key != "scope_id" && key != "state" && key != "limit" && key != "offset") {
				return apperrors.InvalidRequest("Use the documented company offer filters.")
			}
		}
		if r.Method == "GET" && query.Get("scope_id") == "" {
			return apperrors.InvalidRequest("Choose a company inventory record.")
		}
	}
	for name, values := range query {
		kind, exact, named := fields.find(name)
		if !named || scoped {
			continue
		}
		if !exact || len(values) != 1 {
			return apperrors.InvalidRequest("Name each property reference once.")
		}
		value, err := k.resolve(r.Context(), kind, values[0])
		if err != nil {
			return err
		}
		query.Set(name, value)
		changed = true
	}
	if changed {
		r.URL.RawQuery = query.Encode()
		r.RequestURI = r.URL.RequestURI()
	}
	if r.Method != http.MethodPost && r.Method != http.MethodPatch || r.Body == nil {
		return nil
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, workBody))
	if err != nil {
		return apperrors.InvalidRequest("The request body is too large or incomplete.")
	}
	raw, err = k.body(r.Context(), raw, fields, scoped)
	if err != nil {
		return err
	}
	r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(raw)), int64(len(raw))
	if r.Header.Get("Content-Length") != "" {
		r.Header.Set("Content-Length", strconv.Itoa(len(raw)))
	}
	return nil
}

func (k *work) body(ctx context.Context, raw []byte, fields references, scoped bool) ([]byte, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return raw, nil
	}
	var body map[string]json.RawMessage
	d := json.NewDecoder(bytes.NewReader(raw))
	if d.Decode(&body) != nil || !errors.Is(d.Decode(&struct{}{}), io.EOF) {
		return nil, apperrors.InvalidRequest("Send a single JSON object.")
	}
	if scoped {
		var kind string
		for name, value := range body {
			if strings.EqualFold(name, "scope_kind") && (name != "scope_kind" || json.Unmarshal(value, &kind) != nil) {
				return nil, apperrors.InvalidRequest("Send a valid scope_kind.")
			}
		}
		switch kind {
		case "PROPERTY":
		case "", "COMPANY", "BRANCH", "DEPARTMENT", "TEAM":
			return json.Marshal(body)
		default:
			// A room or phase would name its property only indirectly.
			return nil, apperrors.InvalidRequest("Use the property or a unit of the company as the scope.")
		}
	}
	for name, value := range body {
		kind, exact, named := fields.find(name)
		if !named || string(value) == "null" {
			continue
		}
		var id string
		if !exact || json.Unmarshal(value, &id) != nil {
			return nil, apperrors.InvalidRequest("Send " + strings.ToLower(name) + " as the ID of a property or record.")
		}
		if id == "" {
			continue
		}
		source, err := k.resolve(ctx, kind, id)
		if err != nil {
			return nil, err
		}
		if body[name], err = json.Marshal(source); err != nil {
			return nil, err
		}
	}
	return json.Marshal(body)
}

func (f references) find(name string) (kind authority.Work, exact, named bool) {
	if kind, exact = f[name]; exact {
		return kind, true, true
	}
	for known := range f {
		if strings.EqualFold(known, name) {
			return f[known], false, true
		}
	}
	return "", false, false
}

// response names the canonical property of an answer about one property.
func (k *work) response(w http.ResponseWriter) http.ResponseWriter {
	out := &workResponse{ResponseWriter: w}
	if !k.several {
		out.property = k.property
	}
	return out
}

type workResponse struct {
	http.ResponseWriter
	property ids.ID
}

func (w *workResponse) WriteHeader(status int) {
	w.Header().Del("X-Canonical-Property-ID")
	if status/100 == 2 && !w.property.IsZero() {
		w.Header().Set("X-Canonical-Property-ID", w.property.String())
	}
	w.Header().Set("Cache-Control", "no-store")
	w.ResponseWriter.WriteHeader(status)
}

func failWork(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, authority.ErrUnavailable) {
		err = apperrors.NotFound("RESOURCE_NOT_FOUND", "No accessible resource matched the request.")
	}
	domainkit.Fail(w, r, err)
}

// serveWork answers a reviewed origin route about professional work.
func (s API) serveWork(w http.ResponseWriter, r *http.Request, route legacyview.Route, rule workRule, record string, session authority.Session, workspace ids.ID, target originView, origin authority.Origin) {
	k, err := s.work(r.Context(), session, workspace, origin)
	if err == nil && record != "" && rule.record != "" {
		_, err = k.resolve(r.Context(), rule.record, record)
	}
	req := featureRequest(r, route)
	if err == nil {
		err = k.rewrite(w, req, rule.fields, rule.scoped)
	}
	if err != nil {
		failWork(w, r, err)
		return
	}
	target.ServeCanonical(k.response(w), req, k.scope.AccountID, k.scope.SessionID, k.scope.OrganizationID)
}

// mountProfessionalWork serves the origin's whole Professional Services
// client under the canonical prefix of the personal or company workspace.
func mountProfessionalWork(r chi.Router, rt *domainkit.Runtime, view professionalView, zone legacyview.Origin, origin authority.Origin) {
	s := API{store: authority.New(rt.Pool)}
	prefix := Prefix + "/" + string(zone) + professionalWork
	serve := view.CanonicalProfessionals(prefix)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != r.URL.Path {
			httpx.NotFoundHandler().ServeHTTP(w, r)
			return
		}
		session, workspace, ok := s.actor(w, r)
		if !ok {
			return
		}
		k, err := s.work(r.Context(), session, workspace, origin)
		req := r.Clone(context.WithValue(r.Context(), chi.RouteCtxKey, chi.NewRouteContext()))
		req.Header.Set(requestcontext.HeaderRequestID, requestcontext.RequestID(r.Context()))
		req.Header.Del(serviceauth.HeaderServiceAuthorization)
		req.Header.Del(serviceauth.HeaderAuthorization)
		if err == nil {
			err = k.rewrite(w, req, professionalReferences, false)
		}
		if err != nil {
			failWork(w, r, err)
			return
		}
		serve(k.response(w), req, k.scope.AccountID, k.scope.SessionID, k.scope.OrganizationID)
	})
	r.Handle(prefix+"/*", serviceauth.Authenticate(rt.Cfg.Identity.Verifier, serviceauth.HeaderServiceAuthorization)(
		serviceauth.RequireCaller(platform.APIGateway)(httpx.MaxBody(workBody)(handler))))
}
