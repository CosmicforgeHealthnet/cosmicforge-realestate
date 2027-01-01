package businesshttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/professionalclient"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/idempotency"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/observability"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// The company is the client of a professional. Staff act under company-wide
// permissions; the independent approval of the company, bound to one exact
// charge and amount, comes before Professional Services hears a yes.

const answerCharge = "/charges/{id}/answer"

var professionalPermission = map[professionalclient.Kind]string{
	professionalclient.Read:   "professional:read",
	professionalclient.Write:  "professional:write",
	professionalclient.Commit: "finance:approve",
	professionalclient.Pay:    "finance:write",
}

// professionalAccess proves the person and the company for one step. A
// charge follows the rule of other company payments: finance:write asks, and
// somebody else approves.
func (h *Handler) professionalAccess(r *http.Request, k professionalclient.Kind) (tenant, professionalclient.Party, error) {
	capability := professionalPermission[k]
	if strings.HasSuffix(chi.RouteContext(r.Context()).RoutePattern(), answerCharge) {
		capability = "finance:write"
	}
	p := professionalclient.Party{Domain: platform.DomainBusinessOperations}
	t, _, err := h.authorize(r.Context(), h.Auth.Service.Pool, capability, "COMPANY", ids.Nil, k == professionalclient.Commit || k == professionalclient.Pay)
	if err != nil {
		return t, p, err
	}
	p.Account, p.Organization = t.Account, t.Organisation
	if k == professionalclient.Pay {
		err = h.Auth.Service.Pool.QueryRow(r.Context(), "SELECT email FROM business_accounts WHERE id=$1 AND status='ACTIVE'", t.Account).Scan(&p.Email)
		if errors.Is(err, pgx.ErrNoRows) {
			err = apperrors.PermissionDenied("An active business account is required.")
		}
	}
	return t, p, err
}

type professionalCharge struct {
	ID       ids.ID `json:"id"`
	State    string `json:"state"`
	Digest   string `json:"digest"`
	Amount   int64  `json:"amount_minor"`
	Currency string `json:"currency"`
}

func (c professionalCharge) operation() map[string]any {
	return map[string]any{"professional_charge_id": c.ID, "digest": c.Digest, "decision": "APPROVE_PROFESSIONAL_CHARGE"}
}

func (h *Handler) professionalCharge(r *http.Request, p professionalclient.Party) (professionalCharge, error) {
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		return professionalCharge{}, apperrors.InvalidRequest("A charge UUID is required.")
	}
	var out struct{ Data professionalCharge }
	ctx := requestcontext.WithActor(r.Context(), requestcontext.Actor{Domain: string(p.Domain), ID: p.Account})
	err = h.Projects.Do(requestcontext.WithOrganization(ctx, p.Organization), httpx.Request{Method: http.MethodGet, Path: "/internal/v1/professionals/charges/" + id.String()}, &out)
	if err != nil {
		return out.Data, httpx.ToAppError(err)
	}
	if out.Data.ID != id || out.Data.Amount <= 0 || !validCurrency(out.Data.Currency) {
		return out.Data, apperrors.Conflict("CHARGE_CHANGED", "The charge changed. Reload it.")
	}
	return out.Data, nil
}

// previewProfessionalCharge returns what an approval request must name.
func (h *Handler) previewProfessionalCharge(w http.ResponseWriter, r *http.Request) {
	t, p, err := h.professionalAccess(r, professionalclient.Read)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	c, err := h.professionalCharge(r, p)
	reply(w, r, 200, map[string]any{"approval_action": projectPaymentApproval, "scope_kind": "COMPANY", "scope_id": t.Organisation,
		"operation": c.operation(), "amount_minor": c.Amount, "currency": c.Currency, "state": c.State}, err)
}

// bindProfessionalCharge uses up the company's approval before a yes to a
// charge leaves this service. Repeating the request with the same key sends
// the same yes again and needs no second approval.
func (h *Handler) bindProfessionalCharge(r *http.Request, o professionalclient.Operation, raw []byte) ([]byte, error) {
	if o.Path != answerCharge {
		return raw, nil
	}
	var in struct {
		Digest   string `json:"digest"`
		Approve  *bool  `json:"approve"`
		Reason   string `json:"reason,omitempty"`
		Approval ids.ID `json:"company_approval_id"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&in) != nil || in.Approve == nil {
		return nil, apperrors.InvalidRequest("Send digest, approve, an optional reason and, for a yes, company_approval_id.")
	}
	body, err := json.Marshal(map[string]any{"digest": in.Digest, "approve": *in.Approve, "reason": in.Reason})
	if err != nil || !*in.Approve {
		return body, err
	}
	if in.Approval.ValidateV7() != nil {
		return nil, apperrors.PermissionDenied("A completed independent approval of the company is required.")
	}
	t, p, err := h.professionalAccess(r, professionalclient.Commit)
	if err != nil {
		return nil, err
	}
	c, err := h.professionalCharge(r, p)
	if err != nil {
		return nil, err
	}
	if c.Digest != in.Digest {
		return nil, apperrors.Conflict("CHARGE_CHANGED", "This is not the charge you were shown.")
	}
	operation := "professional-charge:" + c.ID.String()
	hash, err := idempotency.Fingerprint(r.Method, operation, append(body, in.Approval.String()...))
	if err != nil {
		return nil, err
	}
	key := idempotency.Key{Scope: "business:" + t.Organisation.String() + ":" + operation, CallerType: idempotency.CallerUser, CallerID: "business-operations:" + t.Account.String(), Key: r.Header.Get("Idempotency-Key")}
	_, err = idempotency.NewStore(h.Auth.Service.Pool, 30*time.Second, 7*24*time.Hour).Execute(r.Context(), key, hash, func(ctx context.Context, tx pgx.Tx) (idempotency.Result, error) {
		if _, err := tx.Exec(ctx, "SELECT id FROM organisations WHERE id=$1 FOR UPDATE", t.Organisation); err != nil {
			return idempotency.Result{}, err
		}
		t, target, err := h.authorize(ctx, tx, "finance:write", "COMPANY", ids.Nil, true)
		if err == nil && c.State != "PROPOSED" {
			err = apperrors.Conflict("CHARGE_NOT_OPEN", "This charge does not wait for an answer.")
		}
		if err == nil {
			err = h.requireCommercialApproval(ctx, tx, t, projectPaymentApproval, target.Scope, in.Approval, c.operation(), "", &c.Amount, c.Currency)
		}
		if err == nil {
			err = audit(ctx, tx, t, "PROFESSIONAL_CHARGE_APPROVED", "professional_charge", c.ID, map[string]any{"approval_id": in.Approval, "digest": c.Digest, "amount_minor": c.Amount, "currency": c.Currency})
		}
		return idempotency.Result{Status: 200, Body: map[string]any{"data": c}}, err
	})
	return body, err
}

// proveProfessionalClaims refuses work about a property, project or sale that
// this staff member may not commission for the company.
func (h *Handler) proveProfessionalClaims(ctx context.Context, c professionalclient.Claims) error {
	db := h.Auth.Service.Pool
	allowed := func(kind string, id ids.ID) (tenant, error) {
		t, _, err := h.authorize(ctx, db, "professional:write", kind, id, false)
		return t, err
	}
	if c.Property != nil {
		if _, err := allowed("PROPERTY", *c.Property); err != nil {
			return err
		}
	}
	for _, x := range []struct {
		id    *ids.ID
		query string
	}{{c.Project, "SELECT property_id FROM business_project_authorizations WHERE organisation_id=$1 AND project_id=$2 AND state<>'REVOKED'"}, {c.Sale, "SELECT property_id FROM sale_transactions WHERE organisation_id=$1 AND id=$2"}} {
		if x.id == nil {
			continue
		}
		t, err := allowed("COMPANY", ids.Nil)
		if err != nil {
			return err
		}
		var property ids.ID
		err = db.QueryRow(ctx, x.query, t.Organisation, *x.id).Scan(&property)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !professionalclient.About(&property, c.Property) {
			return apperrors.NotFound("RESOURCE_NOT_FOUND", "The project or sale was not found for this property.")
		}
		if err == nil {
			_, err = allowed("PROPERTY", property)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// bindProfessionalWork proves what a body claims about the company.
func (h *Handler) bindProfessionalWork(r *http.Request, o professionalclient.Operation, raw []byte) ([]byte, error) {
	c, err := professionalclient.Claimed(o, raw)
	if err == nil {
		err = h.proveProfessionalClaims(r.Context(), c)
	}
	if err != nil {
		return nil, err
	}
	return h.bindProfessionalCharge(r, o, raw)
}

// Only a principal with company and property authority may inspect or
// accept a manager's request. Manager assignment references are tenant scoped.
func (h *Handler) managedProfessionalProperty(r *http.Request, p professionalclient.Party, assignment ids.ID, k professionalclient.Kind) (ids.ID, error) {
	ctx, db := r.Context(), h.Auth.Service.Pool
	rec, err := opsGet[OpsRecord](ctx, db, "manager_assignment_refs", p.Organization, assignment)
	if err != nil {
		return ids.Nil, err
	}
	now := h.Auth.Service.Now().UTC()
	caps, _ := attr(&rec)["capabilities"].([]any)
	allowed := false
	for _, cap := range caps {
		if cap == "professionals.appoint" {
			allowed = true
		}
	}
	if !allowed || rec.ScopeKind != "PROPERTY" || rec.ScopeID.IsZero() || (rec.State != "ACTIVE" && rec.State != "EXPIRING") ||
		rec.StartsAt != nil && now.Before(*rec.StartsAt) || rec.EndsAt == nil || !now.Before(*rec.EndsAt) {
		return ids.Nil, apperrors.PermissionDenied("This professional assignment is not active.")
	}
	t, _, err := h.authorize(ctx, db, professionalPermission[k], "PROPERTY", rec.ScopeID, k == professionalclient.Commit)
	if err != nil {
		return ids.Nil, err
	}
	if t.Organisation != p.Organization || t.Account != p.Account {
		return ids.Nil, apperrors.PermissionDenied("Choose the matching company.")
	}
	return rec.ScopeID, nil
}

// ProfessionalRouter serves /api/v1/business/professional-services behind the
// same gateway, session and staff checks as every other company route.
func (h *Handler) ProfessionalRouter(gateway *serviceauth.Verifier, prefix string) http.Handler {
	g := professionalclient.Gateway{Payment: h.SupplyPayments, Now: h.Auth.Service.Now, Bind: h.bindProfessionalWork, ManagedProperty: h.managedProfessionalProperty,
		Authorize: func(r *http.Request, k professionalclient.Kind) (professionalclient.Party, error) {
			_, p, err := h.professionalAccess(r, k)
			return p, err
		},
		Wallet: func(p professionalclient.Party) (professionalclient.Wallet, error) {
			return professionalclient.Wallet{Role: "CORPORATE_OWNER", PayerType: "BUSINESS", Kind: "ORGANIZATION", LegalEntity: "cosmicforge-ng",
				Reference: "business-organisation:" + p.Organization.String(), Holder: p.Organization, Bare: true}, nil
		}}
	if h.Projects != nil {
		g.Professionals = h.Projects
	}
	r := chi.NewRouter()
	r.Use(observability.HTTPMiddleware("business-operations-service"), requestcontext.Middleware, httpx.Recoverer, httpx.MaxBody(1<<20), httpx.AccessLog)
	r.NotFound(httpx.NotFoundHandler().ServeHTTP)
	r.MethodNotAllowed(httpx.MethodNotAllowedHandler().ServeHTTP)
	r.Route(prefix, func(r chi.Router) {
		r.Use(auth.AuthenticateService(gateway, serviceauth.HeaderServiceAuthorization), serviceauth.RequireCaller(platform.APIGateway),
			security.Headers(security.HeadersConfig{}), h.Auth.Authenticate)
		g.Mount(r, true)
		g.Mount(r, false)
		if h.Projects != nil {
			r.Get("/charges/{id}/company-approval", h.previewProfessionalCharge)
		}
	})
	return r
}
