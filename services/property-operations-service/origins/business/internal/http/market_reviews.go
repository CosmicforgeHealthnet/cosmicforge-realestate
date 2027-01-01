package businesshttp

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// registerReviews lets a company ask for the legal review that a publication
// needs and answer a case about its property. The place is a property or
// a parcel of land.
func (h *Handler) registerReviews(r chi.Router) {
	const base = "/properties/{property_id}/passport"
	r.Get(base+"/legal-reviews", h.reviewRead(func(ctx context.Context, p passport.Holder) (any, error) {
		return passport.Reviews(ctx, h.Auth.Service.Pool, p.Property)
	}))
	r.Get(base+"/cases", h.reviewRead(func(ctx context.Context, p passport.Holder) (any, error) {
		return passport.HolderCases(ctx, h.Auth.Service.Pool, p.Property)
	}))
	r.Post(base+"/legal-reviews", func(w http.ResponseWriter, r *http.Request) {
		var in passport.ReviewInput
		if !decode(w, r, &in) {
			return
		}
		h.reviewCommand(w, r, "review", in, func(ctx context.Context, tx pgx.Tx, p passport.Holder) (int, any, ids.ID, error) {
			out, err := passport.RequestReview(ctx, tx, p, in, h.Auth.Service.Now().UTC())
			return 201, out.ForHolder(), out.ID, err
		})
	})
	r.Post(base+"/cases/{case_id}/answer", func(w http.ResponseWriter, r *http.Request) {
		var in passport.CaseAnswer
		id, err := ids.ParseV7(chi.URLParam(r, "case_id"))
		if err != nil {
			reply(w, r, 0, nil, apperrors.InvalidRequest("A case UUID is required."))
			return
		}
		if !decode(w, r, &in) {
			return
		}
		h.reviewCommand(w, r, "case:"+id.String(), in, func(ctx context.Context, tx pgx.Tx, p passport.Holder) (int, any, ids.ID, error) {
			out, err := passport.AnswerCase(ctx, tx, p, id, in, h.Auth.Service.Now().UTC())
			return 200, out, id, err
		})
	})
}

func (h *Handler) reviewHolder(r *http.Request, capability string) (passport.Holder, string, error) {
	id, err := ids.ParseV7(chi.URLParam(r, "property_id"))
	if err != nil {
		return passport.Holder{}, "", apperrors.InvalidRequest("A property UUID is required.")
	}
	t, err := h.load(r.Context(), h.Auth.Service.Pool)
	if err != nil {
		return passport.Holder{}, "", err
	}
	var kind string
	if err = h.Auth.Service.Pool.QueryRow(r.Context(), `SELECT kind FROM inventory_nodes WHERE organisation_id=$1 AND id=$2 AND kind IN ('PROPERTY','PARCEL')`, t.Organisation, id).Scan(&kind); err != nil {
		return passport.Holder{}, "", opsNotFound(err)
	}
	t, _, err = h.authorize(r.Context(), h.Auth.Service.Pool, capability, kind, id, false)
	return passport.Holder{Property: businessPassport(id), Actor: t.Account, Org: t.Organisation}, kind, err
}

func (h *Handler) reviewRead(fn func(context.Context, passport.Holder) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		p, _, err := h.reviewHolder(r, "content:read")
		if err != nil {
			reply(w, r, 0, nil, err)
			return
		}
		items, err := fn(r.Context(), p)
		reply(w, r, 200, map[string]any{"items": items}, err)
	}
}

func (h *Handler) reviewCommand(w http.ResponseWriter, r *http.Request, what string, in any, fn func(context.Context, pgx.Tx, passport.Holder) (int, any, ids.ID, error)) {
	p, kind, err := h.reviewHolder(r, "content:write")
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	h.execute(w, r, "passport:"+what+":"+p.ID.String(), in, "content:write", kind, p.ID, false, func(ctx context.Context, tx pgx.Tx) (int, any, error) {
		status, out, target, err := fn(ctx, tx, p)
		if err != nil {
			return 0, nil, err
		}
		action := "LEGAL_REVIEW_REQUESTED"
		if what != "review" {
			action = "CASE_ANSWERED"
		}
		t, scope := tenant{Organisation: p.Org, Account: p.Actor}, map[string]any{"scope_id": p.ID}
		if kind != "PROPERTY" {
			// The commercial history belongs to properties; land has the audit.
			return status, out, audit(ctx, tx, t, action, "passport", target, scope)
		}
		return status, out, h.commercialCommit(ctx, tx, t, p.ID, target, "passport", action, "", 1, scope)
	})
}
