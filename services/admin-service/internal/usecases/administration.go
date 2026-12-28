package usecases

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Platform administration over every service. The catalogue declares what
// exists; this file checks who asks, asks the owning service and keeps the
// record of it. No domain rule is repeated here: the owner decides.

// serviceURLs are where the owners of the records are configured.
var serviceURLs = map[platform.Service][]string{
	platform.PropertyOperationsService:   {"PROPERTY_OPERATIONS_SERVICE_URL", "INDIVIDUAL_OWNER_SERVICE_URL"},
	platform.IndividualOwnerService:      {"INDIVIDUAL_OWNER_SERVICE_URL"},
	platform.BusinessOperationsService:   {"BUSINESS_OPERATIONS_SERVICE_URL"},
	platform.MarketplaceService:          {"MARKETPLACE_SERVICE_URL"},
	platform.ArtisanService:              {"ARTISAN_SERVICE_URL"},
	platform.PropertyManagerService:      {"PROPERTY_MANAGER_SERVICE_URL"},
	platform.ProfessionalServicesService: {"PROFESSIONAL_SERVICES_SERVICE_URL"},
	platform.PaymentService:              {"PAYMENT_SERVICE_URL"},
	platform.VerificationService:         {"VERIFICATION_SERVICE_URL"},
	platform.MediaDocumentService:        {"MEDIA_SERVICE_URL"},
	platform.NotificationService:         {"NOTIFICATION_SERVICE_URL"},
}

// serviceClients connects to every configured service.
func serviceClients(rt *domainkit.Runtime) map[platform.Service]*httpx.Client {
	out := map[platform.Service]*httpx.Client{}
	for service, keys := range serviceURLs {
		for _, key := range keys {
			address := rt.Cfg.Loader.String(key, "")
			if address == "" {
				continue
			}
			if c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: address, Audience: string(service), Tokens: rt.Cfg.Identity.Signer, Timeout: 8 * time.Second, MaxAttempts: 3}); err == nil {
				out[service] = c
			}
			break
		}
	}
	return out
}

func (s *svc) administration(r chi.Router) {
	r.Get("/permissions", s.ownPermissions)
	for _, c := range catalogue.All {
		h := s.act(c)
		switch {
		case c.Kind == catalogue.Read:
			h = s.look(c)
		case c.TwoPeople:
			h = s.proposeMoney(c)
		}
		r.With(s.require(c.Permission)).Method(c.Method, c.Path, h)
	}
	r.Get("/records", s.recordLists)
	r.Get("/records/{service}/{view}", s.records(""))
	r.Get("/records/{service}/{view}/summary", s.records("/summary"))
	r.Get("/records/{service}/{view}/{id}", s.records("/{id}"))
	r.Get("/reports/{module}", s.report)
	r.With(s.require("operations.read")).Get("/platform/health", s.platformHealth)
	r.With(s.require("audit.read")).Get("/audit-events", s.ownAudit)

	r.With(s.require("payments.read")).Get("/money-operations", s.listMoney)
	r.With(s.require("payments.read")).Get("/money-operations/{id}", s.getMoney)
	r.With(s.require("payments.approve")).Post("/money-operations/{id}/approve", s.approveMoney)
	r.With(s.require("payments.approve")).Post("/money-operations/{id}/reject", s.rejectMoney)

	r.With(s.require("fraud.read")).Get("/investigations", s.listInvestigations)
	r.With(s.require("fraud.read")).Get("/investigations/{id}", s.getInvestigation)
	r.With(s.require("fraud.investigate")).Post("/investigations", s.openInvestigation)
	r.With(s.require("fraud.investigate")).Post("/investigations/{id}/entries", s.recordInvestigation)
	r.With(s.require("fraud.investigate")).Post("/investigations/{id}/conclusion", s.concludeInvestigation)

	r.With(s.require("staff.read")).Get("/roles", s.listRoles)
	r.With(s.require("staff.read")).Get("/staff", s.listStaff)
	r.With(s.require("staff.read")).Get("/staff/{id}", s.getStaff)
	r.With(s.require("staff.manage")).Post("/accounts/{id}/roles", s.grantRoles)
	r.With(s.require("staff.manage")).Post("/staff/{id}/suspend", s.staffStatus("SUSPENDED"))
	r.With(s.require("staff.manage")).Post("/staff/{id}/reinstate", s.staffStatus("ACTIVE"))
	r.With(s.require("staff.manage")).Post("/staff/{id}/sign-out", s.staffSignOut)
	r.With(s.require("staff.manage")).Post("/staff/{id}/second-factor/reset", s.resetFactor)
	r.With(s.require("staff.manage")).Post("/staff/{id}/permissions", s.setPermission)
	r.With(s.require("staff.manage")).Post("/staff/{id}/central-identity", s.linkCentral)
}

// permissionsOf is what an account may do now: its roles, plus what it was
// allowed, less what it was refused.
func (s *svc) permissionsOf(ctx context.Context, q database.Querier, id ids.ID, roles []string) ([]string, error) {
	have := map[string]bool{}
	for _, role := range roles {
		for _, p := range catalogue.Roles[role] {
			have[p] = true
		}
	}
	rows, err := q.Query(ctx, `SELECT permission,effect FROM (SELECT DISTINCT ON (permission) permission,effect,expires_at FROM staff_permissions WHERE account_id=$1 ORDER BY permission,id DESC) p WHERE expires_at IS NULL OR expires_at>$2`, id, s.rt.Now())
	if err != nil {
		return nil, err
	}
	var permission, effect string
	if _, err = pgx.ForEachRow(rows, []any{&permission, &effect}, func() error {
		switch effect {
		case "ALLOW":
			have[permission] = true
		case "DENY":
			delete(have, permission)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	out := []string{}
	for _, p := range catalogue.Permissions {
		if have[p] {
			out = append(out, p)
		}
	}
	return out, nil
}

func (s *svc) mine(ctx context.Context) ([]string, error) {
	a, ok := domainkit.AccountFrom(ctx)
	if !ok {
		return nil, apperrors.AuthenticationRequired()
	}
	return s.permissionsOf(ctx, s.rt.Pool, a.ID, a.Roles)
}

// may refuses a person who does not hold permission.
func (s *svc) may(ctx context.Context, permission string) error {
	have, err := s.mine(ctx)
	if err != nil {
		return err
	}
	if !slices.Contains(have, permission) {
		return apperrors.PermissionDenied("Your account does not have the permission " + permission + ".")
	}
	return nil
}

func (s *svc) require(permission string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := s.may(r.Context(), permission); err != nil {
				domainkit.Fail(w, r, err)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (s *svc) ownPermissions(w http.ResponseWriter, r *http.Request) {
	have, err := s.mine(r.Context())
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	a, _ := domainkit.AccountFrom(r.Context())
	var factor bool
	if err = s.rt.Pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM admin_mfa WHERE account_id=$1 AND confirmed_at IS NOT NULL)`, a.ID).Scan(&factor); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"account_id": a.ID, "roles": a.Roles, "permissions": have, "second_factor": factor})
}

func (s *svc) service(name platform.Service) (*httpx.Client, error) {
	if c := s.deps.Services[name]; c != nil {
		return c, nil
	}
	return nil, apperrors.Unavailable(string(name) + " is not configured.")
}

// fill puts the path parameters of the request into target. Every parameter
// is an identifier, except the key of a message text.
func fill(r *http.Request, target string) (string, map[string]string, ids.ID, error) {
	found, first := map[string]string{}, ids.Nil
	for {
		before, rest, ok := strings.Cut(target, "{")
		if !ok {
			return target, found, first, nil
		}
		name, after, _ := strings.Cut(rest, "}")
		value := chi.URLParam(r, name)
		if name != "template_key" {
			id, err := ids.ParseV7(value)
			if err != nil {
				return "", nil, first, apperrors.InvalidRequest("A valid identifier is required.")
			}
			if value = id.String(); first.IsZero() {
				first = id
			}
		}
		found[name] = value
		target = before + url.PathEscape(value) + after
	}
}

// seen records that a person looked, before they are answered.
func (s *svc) seen(ctx context.Context, what string, id ids.ID, changes map[string]any) error {
	if id.IsZero() {
		id = domainkit.ActorID(ctx)
	}
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		_, err := s.rt.Audit.Record(ctx, tx, audit.Event{Action: "records.viewed", TargetType: what, TargetID: id, Metadata: changes})
		return err
	})
}

func (s *svc) fetch(ctx context.Context, service platform.Service, path string, query url.Values) (json.RawMessage, error) {
	c, err := s.service(service)
	if err != nil {
		return nil, err
	}
	var out passed
	if err = c.Do(ctx, httpx.Request{Method: http.MethodGet, Path: path, Query: query}, &out); err != nil {
		return nil, httpx.ToAppError(err)
	}
	return out.Data, nil
}

func private(w http.ResponseWriter, data any) {
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.WriteData(w, http.StatusOK, data)
}

// look reads one record or queue of its owner.
func (s *svc) look(c catalogue.Capability) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, _, id, err := fill(r, c.Target)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		data, err := s.fetch(r.Context(), c.Service, path, r.URL.Query())
		if err == nil {
			err = s.seen(r.Context(), "administration", id, map[string]any{"operation": c.ID})
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		private(w, data)
	}
}

// grounds are the parts of a decision that are kept in the audit history.
var grounds = []string{"decision", "action", "status", "state", "outcome", "reason", "reason_code", "reason_ref", "reference", "resolution_reference", "decision_reference", "authority_ref", "evidence_ref", "case_id", "case_ref", "admin_case_ref", "legal_approval_ref", "target_status"}

func groundsOf(body map[string]json.RawMessage) map[string]any {
	out := map[string]any{}
	for _, key := range grounds {
		var v string
		if raw, ok := body[key]; ok && json.Unmarshal(raw, &v) == nil && v != "" {
			if len(v) > 300 {
				v = strings.ToValidUTF8(v[:300], "")
			}
			out[key] = v
		}
	}
	return out
}

// act sends one action of a permitted person to the owner of the record,
// after a fresh second factor. The owner applies its own rules.
func (s *svc) act(c catalogue.Capability) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, _, id, err := fill(r, c.Target)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		body := map[string]json.RawMessage{}
		var in, send any
		if !c.NoBody {
			in, send = &body, body
		}
		var out passed
		pre := func(ctx context.Context) error {
			client, err := s.service(c.Service)
			if err != nil {
				return err
			}
			if send != nil {
				if err := s.name(ctx, c, body); err != nil {
					return err
				}
				send = body
			}
			if err = s.stepUp(ctx, r); err != nil {
				return err
			}
			if err = client.Do(ctx, httpx.Request{Method: c.Method, Path: path, IdempotencyKey: "admin:" + domainkit.ActorID(ctx).String() + ":" + r.Header.Get("Idempotency-Key"), Body: send}, &out); err != nil {
				return httpx.ToAppError(err)
			}
			return nil
		}
		s.rt.CommandWithPre(w, r, "administration."+c.ID+":"+path, in, pre, func(context.Context, pgx.Tx) (domainkit.Change, error) {
			target := id
			if target.IsZero() { // the action makes something new
				var made struct {
					ID ids.ID `json:"id"`
				}
				if _ = json.Unmarshal(out.Data, &made); made.ID.IsZero() {
					made.ID = ids.New()
				}
				target = made.ID
			}
			return domainkit.Change{Body: out.Data, Audit: &audit.Event{Action: "administration.acted", TargetType: strings.ReplaceAll(c.Module, ".", "_"), TargetID: target, Changes: groundsOf(body), Metadata: map[string]any{"operation": c.ID, "service": string(c.Service)}}}, nil
		})
	}
}

// name puts the acting person into a body that must say who acts, so nobody
// can act in another person's name.
func (s *svc) name(ctx context.Context, c catalogue.Capability, body map[string]json.RawMessage) error {
	if body == nil {
		return apperrors.InvalidRequest("A JSON object is required.")
	}
	if c.ID != "payments.case.fact" {
		return nil
	}
	if _, given := body["actor_ref"]; given {
		return apperrors.InvalidRequest("Leave out actor_ref: it is you.")
	}
	body["actor_ref"], _ = json.Marshal(domainkit.ActorID(ctx).String())
	return nil
}

// recordLists shows the lists this person may open.
func (s *svc) recordLists(w http.ResponseWriter, r *http.Request) {
	have, err := s.mine(r.Context())
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	out := []catalogue.View{}
	for _, v := range catalogue.Views {
		if slices.Contains(have, v.Permission) {
			out = append(out, v)
		}
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

func viewPath(v catalogue.View) string { return "/internal/v1/oversight/" + v.Name }

// records shows a list, its totals or one record of a service.
func (s *svc) records(suffix string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, ok := catalogue.FindView(chi.URLParam(r, "service"), chi.URLParam(r, "view"))
		if !ok {
			domainkit.Fail(w, r, apperrors.NotFound("VIEW_NOT_FOUND", "There is no such list."))
			return
		}
		if err := s.may(r.Context(), v.Permission); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		path, _, id, err := fill(r, viewPath(v)+suffix)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		data, err := s.fetch(r.Context(), v.Service, path, r.URL.Query())
		if err == nil && suffix != "/summary" {
			err = s.seen(r.Context(), "record_list", id, map[string]any{"service": string(v.Service), "list": v.Name})
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		private(w, data)
	}
}

// report adds up every list of a module. A service that does not answer is
// said to be missing, never counted as nothing.
func (s *svc) report(w http.ResponseWriter, r *http.Request) {
	module := chi.URLParam(r, "module")
	type part struct {
		catalogue.View
		Summary json.RawMessage `json:"summary,omitempty"`
		Error   string          `json:"error,omitempty"`
	}
	var parts []part
	for _, v := range catalogue.Views {
		if v.Module == module {
			parts = append(parts, part{View: v})
		}
	}
	if len(parts) == 0 {
		domainkit.Fail(w, r, apperrors.NotFound("REPORT_NOT_FOUND", "There is no such report."))
		return
	}
	if err := s.may(r.Context(), parts[0].Permission); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	complete := true
	var mu sync.Mutex
	each(len(parts), func(i int) {
		data, err := s.fetch(r.Context(), parts[i].Service, viewPath(parts[i].View)+"/summary", nil)
		if parts[i].Summary = data; err != nil {
			parts[i].Error = "UNAVAILABLE"
			mu.Lock()
			complete = false
			mu.Unlock()
		}
	})
	private(w, map[string]any{"module": module, "at": s.rt.Now(), "complete": complete, "lists": parts})
}

// each runs f for 0..n-1, a few at a time.
func each(n int, f func(i int)) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, 6)
	for i := range n {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			f(i)
		}()
	}
	wg.Wait()
}

// platformHealth asks every service whether it is ready to work.
func (s *svc) platformHealth(w http.ResponseWriter, r *http.Request) {
	type state struct {
		Service platform.Service `json:"service"`
		Status  string           `json:"status"`
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	out := make([]state, len(catalogue.Services))
	each(len(out), func(i int) {
		out[i] = state{catalogue.Services[i], "READY"}
		c := s.deps.Services[catalogue.Services[i]]
		if c == nil {
			out[i].Status = "NOT_CONFIGURED"
			return
		}
		if err := c.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/ready"}, nil); err != nil {
			out[i].Status = "NOT_READY"
		}
	})
	ready := !slices.ContainsFunc(out, func(x state) bool { return x.Status != "READY" })
	private(w, map[string]any{"at": s.rt.Now(), "ready": ready, "services": out})
}

// ownAudit searches what administration itself did.
func (s *svc) ownAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var after, actor, target *ids.ID
	for key, to := range map[string]**ids.ID{"cursor": &after, "actor_id": &actor, "target_id": &target} {
		if raw := q.Get(key); raw != "" {
			id, err := ids.Parse(raw)
			if err != nil {
				domainkit.Fail(w, r, apperrors.InvalidRequest(key+" must be an identifier."))
				return
			}
			*to = &id
		}
	}
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT audit_id,to_jsonb(x) FROM (SELECT audit_id,occurred_at,action,actor_type,actor_domain,actor_id,calling_service,target_type,target_id,request_id,result,changes,metadata FROM audit_events
		WHERE ($1::uuid IS NULL OR audit_id<$1) AND ($2::uuid IS NULL OR actor_id=$2) AND ($3::uuid IS NULL OR target_id=$3) AND ($4='' OR action=$4) ORDER BY audit_id DESC LIMIT 101) x`, after, actor, target, q.Get("action"))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items, next := []json.RawMessage{}, ""
	var id, last ids.ID
	var row json.RawMessage
	if _, err = pgx.ForEachRow(rows, []any{&id, &row}, func() error {
		if len(items) == 100 {
			next = last.String()
			return nil
		}
		items, last = append(items, slices.Clone(row)), id
		return nil
	}); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	private(w, map[string]any{"items": items, "next_cursor": next})
}
