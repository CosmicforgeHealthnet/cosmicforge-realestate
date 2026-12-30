package http

import (
	"context"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/verification-service/internal/ownesto"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/idempotency"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/oversight"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/pagination"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// The registry of Ownesto IDs. Each application speaks only for its own
// accounts, and for a person only while acting for that person.
func (h *Handler) mountOwnesto(r chi.Router) {
	r.Route("/ownesto", func(r chi.Router) {
		r.Group(func(r chi.Router) {
			r.Use(serviceauth.RequireCaller(ownesto.Callers()...), ownActor)
			r.Put("/accounts/{id}", h.syncAccount)
			r.Get("/accounts/{id}", h.ownestoAccount)
			r.Get("/accounts/{id}/link-requests", list(func(ctx context.Context, c platform.Service, id, before ids.ID, limit int, r *http.Request) (any, error) {
				return h.registry.Requests(ctx, c, id, r.URL.Query().Get("direction"), before, limit)
			}))
			r.Get("/accounts/{id}/links", list(func(ctx context.Context, c platform.Service, id, before ids.ID, limit int, r *http.Request) (any, error) {
				return h.registry.Links(ctx, c, id, r.URL.Query().Get("ended") == "true", before, limit)
			}))
			r.Get("/accounts/{id}/history", list(func(ctx context.Context, c platform.Service, id, before ids.ID, limit int, _ *http.Request) (any, error) {
				return h.registry.History(ctx, c, id, before, limit)
			}))
			r.Get("/accounts/{id}/inbox", list(func(ctx context.Context, c platform.Service, id, before ids.ID, limit int, _ *http.Request) (any, error) {
				return h.registry.Inbox(ctx, c, id, before, limit)
			}))
			r.Get("/accounts/{id}/counterparts", h.counterparts)
			r.Post("/link-requests", h.askLink)
			r.Post("/link-requests/{id}/{action}", h.answerLink)
			r.Post("/links/{id}/{action}", h.changeLink)
			r.Post("/alerts/claim", h.claimAlerts)
			r.Post("/alerts/{id}/outcome", h.reportAlert)
		})
		r.With(serviceauth.Require(h.policy, CapReview)).Post("/reviews/{id}/decision", h.decideLink)
		r.With(serviceauth.Require(h.policy, CapReview)).Post("/alerts/{id}/retry", h.retryAlert)
	})
}

// ownActor refuses an application that acts for somebody of another one.
func ownActor(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, _ := serviceauth.PrincipalFrom(r.Context())
		if d := p.Delegation; d.HasActor() {
			if own, _ := platform.DomainForService(p.Service); d.ActorDomain != own {
				httpx.WriteError(w, r, apperrors.PermissionDenied("An application acts only for its own accounts."))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// person refuses an account other than the one the application acts for.
func person(r *http.Request, subject ids.ID, required bool) error {
	p, _ := serviceauth.PrincipalFrom(r.Context())
	if !p.Delegation.HasActor() && !required {
		return nil
	}
	if p.Delegation.ActorID != subject || subject.IsZero() {
		return apperrors.PermissionDenied("Only the signed-in account can do this for itself.")
	}
	return nil
}

func ref(r *http.Request) (ids.ID, error) {
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		return id, apperrors.NotFound("RESOURCE_NOT_FOUND", "There is no such record.")
	}
	return id, nil
}

func (h *Handler) syncAccount(w http.ResponseWriter, r *http.Request) {
	id, err := ref(r)
	var in ownesto.Subject
	if err == nil {
		err = httpx.DecodeJSON(w, r, &in, 16<<10)
	}
	if err == nil {
		err = person(r, id, false)
	}
	var out ownesto.Account
	if err == nil {
		out, err = h.registry.Sync(r.Context(), caller(r), id, in)
	}
	respond(w, r, out, err)
}

func respond(w http.ResponseWriter, r *http.Request, v any, err error) {
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteData(w, http.StatusOK, v)
}

func (h *Handler) ownestoAccount(w http.ResponseWriter, r *http.Request) {
	id, err := ref(r)
	var out ownesto.Account
	if err == nil {
		out, err = h.registry.Get(r.Context(), caller(r), id)
	}
	respond(w, r, out, err)
}

func list(read func(ctx context.Context, c platform.Service, id, before ids.ID, limit int, r *http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := ref(r)
		if err == nil {
			err = person(r, id, false)
		}
		var before ids.ID
		if raw := r.URL.Query().Get("before"); raw != "" && err == nil {
			if before, err = ids.ParseV7(raw); err != nil {
				err = apperrors.InvalidRequest("before must be the id of the last entry read.")
			}
		}
		limit := 0
		if err == nil {
			limit, err = pagination.Limit(r.URL.Query().Get("limit"), 20, 100)
		}
		var out any
		if err == nil {
			out, err = read(r.Context(), caller(r), id, before, limit, r)
		}
		respond(w, r, out, err)
	}
}

func (h *Handler) counterparts(w http.ResponseWriter, r *http.Request) {
	id, err := ref(r)
	if err == nil {
		err = person(r, id, false)
	}
	var out []ownesto.Counterpart
	if err == nil {
		out, err = h.registry.Resolve(r.Context(), caller(r), id, platform.Domain(r.URL.Query().Get("product")), r.URL.Query().Get("scope"))
	}
	respond(w, r, out, err)
}

func (h *Handler) askLink(w http.ResponseWriter, r *http.Request) {
	var in ownesto.Ask
	err := httpx.DecodeJSON(w, r, &in, 16<<10)
	if err == nil {
		err = person(r, in.Subject, true)
	}
	if err == nil {
		in, err = h.registry.Validate(caller(r), in)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.idem.ServeCommand(w, r, "ownesto.link_request", h.registry.Redact(in), nil, func(ctx context.Context, tx pgx.Tx) (idempotency.Result, error) {
		v, err := h.registry.Create(ctx, tx, caller(r), in)
		if err != nil {
			return idempotency.Result{}, err
		}
		return idempotency.Result{Status: http.StatusAccepted, Body: httpx.DataEnvelope{Data: v}, ResourceType: "ownesto_link_request", ResourceID: v.ID.String()}, nil
	})
}

func (h *Handler) answerLink(w http.ResponseWriter, r *http.Request) {
	action := chi.URLParam(r, "action")
	switch action {
	case "approve", "reject", "cancel", "report":
	default:
		httpx.NotFoundHandler().ServeHTTP(w, r)
		return
	}
	h.answer(w, r, "ownesto.request_"+action, func(ctx context.Context, tx pgx.Tx, id ids.ID, in ownesto.Answer) (any, error) {
		return h.registry.Decide(ctx, tx, caller(r), id, action, in)
	})
}

func (h *Handler) changeLink(w http.ResponseWriter, r *http.Request) {
	action := chi.URLParam(r, "action")
	switch action {
	case "revoke", "report", "restore":
	default:
		httpx.NotFoundHandler().ServeHTTP(w, r)
		return
	}
	h.answer(w, r, "ownesto.link_"+action, func(ctx context.Context, tx pgx.Tx, id ids.ID, in ownesto.Answer) (any, error) {
		return h.registry.Change(ctx, tx, caller(r), id, action, in)
	})
}

func (h *Handler) answer(w http.ResponseWriter, r *http.Request, scope string, do func(ctx context.Context, tx pgx.Tx, id ids.ID, in ownesto.Answer) (any, error)) {
	id, err := ref(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in ownesto.Answer
	h.command(w, r, scope, &in, func(context.Context) error { return person(r, in.Subject, true) }, func(ctx context.Context, tx pgx.Tx) (idempotency.Result, error) {
		v, err := do(ctx, tx, id, in)
		if err != nil {
			return idempotency.Result{}, err
		}
		return ok(http.StatusOK, v, id)
	})
}

func (h *Handler) claimAlerts(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	out, err := h.registry.Claim(r.Context(), caller(r), limit)
	respond(w, r, append([]ownesto.Alert{}, out...), err)
}

func (h *Handler) reportAlert(w http.ResponseWriter, r *http.Request) {
	id, err := ref(r)
	var in ownesto.Outcome
	if err == nil {
		err = httpx.DecodeJSON(w, r, &in, 4<<10)
	}
	if err == nil {
		err = h.registry.Report(r.Context(), caller(r), id, in)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) decideLink(w http.ResponseWriter, r *http.Request) {
	id, err := ref(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in ownesto.Review
	h.command(w, r, "ownesto.review", &in, nil, func(ctx context.Context, tx pgx.Tx) (idempotency.Result, error) {
		v, err := h.registry.Decided(ctx, tx, id, in)
		if err != nil {
			return idempotency.Result{}, err
		}
		return ok(http.StatusOK, v, id)
	})
}

func (h *Handler) retryAlert(w http.ResponseWriter, r *http.Request) {
	id, err := ref(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.command(w, r, "ownesto.alert_retry", nil, nil, func(ctx context.Context, tx pgx.Tx) (idempotency.Result, error) {
		if err := h.registry.Retry(ctx, tx, id); err != nil {
			return idempotency.Result{}, err
		}
		return ok(http.StatusOK, map[string]any{"id": id, "state": "QUEUED"}, id)
	})
}

// Lists of the registry for platform administration. Digests stay here.
var ownestoViews = []oversight.View{
	{Name: "ownesto-accounts", Title: "Ownesto IDs", From: "ownesto_accounts", Key: "ref_id",
		Columns: []string{"ref_id AS id", "product", "subject_id", "ownesto_id", "state", "revision", "created_at", "updated_at", "retired_at"},
		Filters: map[string]string{"product": "product", "subject_id": "subject_id", "ownesto_id": "ownesto_id", "state": "state"},
		State:   "state", Time: "created_at", Personal: true},
	{Name: "ownesto-links", Title: "Linked accounts", From: "ownesto_links l JOIN ownesto_accounts a ON a.ref_id=l.a_ref JOIN ownesto_accounts b ON b.ref_id=l.b_ref", Key: "l.id",
		Columns: []string{"l.id", "a.product AS first_product", "a.ownesto_id AS first_ownesto_id", "b.product AS second_product", "b.ownesto_id AS second_ownesto_id", "l.scopes", "l.state", "l.sharing", "l.suspended_for", "l.reason", "l.cleared_at", "l.approved_at", "l.revoked_at", "l.version"},
		Filters: map[string]string{"state": "l.state", "sharing": "l.sharing", "suspended_for": "l.suspended_for", "reason": "l.reason"},
		State:   "l.state", Time: "l.approved_at", Personal: true},
	{Name: "ownesto-link-requests", Title: "Requests to link accounts", From: "ownesto_link_requests r JOIN ownesto_accounts i ON i.ref_id=r.initiator_ref LEFT JOIN ownesto_accounts t ON t.ref_id=r.target_ref", Key: "r.id",
		Columns: []string{"r.id", "i.product AS from_product", "i.ownesto_id AS from_ownesto_id", "r.target_product", "t.ownesto_id AS target_ownesto_id", "r.lookup_kind", "r.scopes", "r.state", "r.reason", "r.created_at", "r.expires_at", "r.decided_at"},
		Filters: map[string]string{"state": "r.state", "from_product": "i.product", "target_product": "r.target_product", "from_ownesto_id": "i.ownesto_id"},
		State:   "r.state", Time: "r.created_at", Personal: true},
	{Name: "ownesto-alerts", Title: "Messages about linked accounts", From: "ownesto_link_alerts x JOIN ownesto_accounts me ON me.ref_id=x.recipient_ref JOIN ownesto_link_events e ON e.id=x.event_id", Key: "x.id",
		Columns: []string{"x.id", "me.product", "me.ownesto_id", "e.action", "x.channel", "x.state", "x.reason", "x.attempts", "x.notification_id", "x.next_attempt_at", "x.created_at", "x.updated_at"},
		Filters: map[string]string{"state": "x.state", "channel": "x.channel", "product": "me.product", "ownesto_id": "me.ownesto_id"},
		State:   "x.state", Time: "x.created_at"},
}
