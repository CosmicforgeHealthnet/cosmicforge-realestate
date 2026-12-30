package app

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

const desk = "/internal/v1/property-operations/desk"

// publicationRule tells the database whether every publication of this
// deployment needs a legal review. It does unless the deployment says not.
func publicationRule(ctx context.Context, rt *domainkit.Runtime) error {
	required := rt.Cfg.Loader.Bool("LEGAL_REVIEW_REQUIRED", true)
	grace := rt.Cfg.Loader.Duration("LEGAL_REVIEW_GRACE", 30*24*time.Hour)
	if err := rt.Cfg.Loader.Err(); err != nil {
		return err
	}
	return passport.SetRule(ctx, rt.Pool, required, grace, rt.Now())
}

// DeskRecord is one record of either origin that names the customer.
type DeskRecord struct {
	Source       string     `json:"source_domain"`
	Kind         string     `json:"kind"`
	ID           ids.ID     `json:"id"`
	ParentKind   string     `json:"parent_kind"`
	ParentID     *ids.ID    `json:"parent_id"`
	ListingID    *ids.ID    `json:"listing_id"`
	PropertyID   *ids.ID    `json:"property_id"`
	UnitID       *ids.ID    `json:"unit_id"`
	Organisation *ids.ID    `json:"organisation_id"`
	State        string     `json:"state"`
	Title        *string    `json:"title"`
	StartsAt     *time.Time `json:"starts_at"`
	EndsAt       *time.Time `json:"ends_at"`
	RespondBy    *time.Time `json:"respond_by"`
	AmountMinor  *int64     `json:"amount_minor"`
	Currency     *string    `json:"currency"`
	NextActions  []string   `json:"next_actions"`
	Version      int64      `json:"version"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

func person(r *http.Request, domain platform.Domain) (ids.ID, error) {
	p, _ := serviceauth.PrincipalFrom(r.Context())
	if p.Delegation.ActorDomain != domain || p.Delegation.ActorID.ValidateV7() != nil {
		return ids.Nil, apperrors.PermissionDenied("Name the person who acts.")
	}
	return p.Delegation.ActorID, nil
}

// mountDesk serves the records and reports of Marketplace customers, and the
// platform's legal reviews and cases.
func mountDesk(r chi.Router, rt *domainkit.Runtime) {
	customer := r.With(serviceauth.RequireCaller(platform.MarketplaceService))
	customer.Get(desk+"/records", func(w http.ResponseWriter, r *http.Request) {
		who, err := person(r, platform.DomainMarketplace)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		// Newest change first; the cursor is the last record of the page.
		rows, err := rt.Pool.Query(r.Context(), `WITH all_records AS MATERIALIZED (SELECT * FROM property_operations.customer_records($1))
 SELECT a.* FROM all_records a WHERE $2::uuid IS NULL OR (a.updated_at,a.id)<(SELECT b.updated_at,b.id FROM all_records b WHERE b.id=$2 LIMIT 1) ORDER BY a.updated_at DESC,a.id DESC LIMIT 201`, who, after(r))
		var list []DeskRecord
		if err == nil {
			list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[DeskRecord])
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		next := ""
		if len(list) > 200 {
			list, next = list[:200], list[199].ID.String()
		}
		domainkit.Data(w, http.StatusOK, map[string]any{"items": append([]DeskRecord{}, list...), "next_cursor": next})
	})
	customer.Get(desk+"/reports", func(w http.ResponseWriter, r *http.Request) {
		who, err := person(r, platform.DomainMarketplace)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		list, err := passport.ReporterCases(r.Context(), rt.Pool, who)
		respond(w, r, map[string]any{"items": list}, err)
	})
	customer.Post(desk+"/reports", func(w http.ResponseWriter, r *http.Request) {
		var in passport.PropertyReport
		who, err := person(r, platform.DomainMarketplace)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		rt.Command(w, r, "desk.report", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			out, err := passport.FileReport(ctx, tx, who, in, rt.Now())
			return domainkit.Change{Status: http.StatusCreated, Body: out, Audit: &audit.Event{Action: "property.reported", TargetType: "risk_case", TargetID: out.ID, Changes: map[string]any{"category": out.Category}}}, err
		})
	})
	mountPurchases(customer, rt)
	admin := r.With(serviceauth.RequireCaller(platform.AdminService))
	mountPurchaseReviews(admin, rt)
	admin.Get(passports+"/legal-reviews", func(w http.ResponseWriter, r *http.Request) {
		state, limit, err := queue(r, "REQUESTED", "REQUESTED", "INFORMATION_NEEDED", "CLEARED", "REFUSED", "REVOKED", "REPLACED")
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		list, err := passport.ReviewQueue(r.Context(), rt.Pool, state, value(after(r)), limit)
		respond(w, r, map[string]any{"items": list}, err)
	})
	admin.Get(passports+"/legal-reviews/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := ids.ParseV7(chi.URLParam(r, "id"))
		if err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("A review UUID is required."))
			return
		}
		out, err := passport.ReviewByID(r.Context(), rt.Pool, id)
		respond(w, r, out, err)
	})
	admin.Post(passports+"/legal-reviews/{id}/decision", decision(rt, "legal_review", func(ctx context.Context, tx pgx.Tx, id, who ids.ID, in passport.ReviewDecision) (any, string, error) {
		out, err := passport.DecideReview(ctx, tx, id, who, in, rt.Now())
		return out, in.Decision, err
	}))
	admin.Get(passports+"/cases", func(w http.ResponseWriter, r *http.Request) {
		state, limit, err := queue(r, "OPEN", "OPEN", "HELD", "ANSWERED", "APPEALED", "CLEARED", "CONFIRMED")
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		list, err := passport.CaseQueue(r.Context(), rt.Pool, state, value(after(r)), limit)
		respond(w, r, map[string]any{"items": list}, err)
	})
	admin.Get(passports+"/cases/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := ids.ParseV7(chi.URLParam(r, "id"))
		if err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("A case UUID is required."))
			return
		}
		out, err := passport.CaseByID(r.Context(), rt.Pool, id)
		respond(w, r, out, err)
	})
	admin.Post(passports+"/cases/{id}/decision", decision(rt, "risk_case", func(ctx context.Context, tx pgx.Tx, id, who ids.ID, in passport.CaseDecision) (any, string, error) {
		out, err := passport.DecideCase(ctx, tx, id, who, in, rt.Now())
		return out, in.Decision, err
	}))
}

func respond(w http.ResponseWriter, r *http.Request, body any, err error) {
	w.Header().Set("Cache-Control", "private, no-store")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, body)
}

func after(r *http.Request) *ids.ID {
	if id, err := ids.ParseV7(r.URL.Query().Get("after")); err == nil {
		return &id
	}
	return nil
}

func value(id *ids.ID) ids.ID {
	if id == nil {
		return ids.Nil
	}
	return *id
}

func queue(r *http.Request, state string, known ...string) (string, int, error) {
	q, limit := r.URL.Query(), 50
	if v := q.Get("state"); v != "" {
		state = v
	}
	if v := q.Get("limit"); v != "" {
		limit, _ = strconv.Atoi(v)
	}
	if !slices.Contains(known, state) || limit < 1 || limit > 100 {
		return "", 0, apperrors.InvalidRequest("Use a known state and a limit of 1 to 100.")
	}
	return state, limit, nil
}

// decision wraps one administrator's decision about one record.
func decision[T any](rt *domainkit.Runtime, target string, fn func(context.Context, pgx.Tx, ids.ID, ids.ID, T) (any, string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in T
		who, err := person(r, platform.DomainAdmin)
		id, bad := ids.ParseV7(chi.URLParam(r, "id"))
		if err == nil && bad != nil {
			err = apperrors.InvalidRequest("A UUID is required.")
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		rt.Command(w, r, target+".decision:"+id.String(), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			out, what, err := fn(ctx, tx, id, who, in)
			return domainkit.Change{Status: http.StatusOK, Body: out, Audit: &audit.Event{Action: target + ".decided", TargetType: target, TargetID: id, Changes: map[string]any{"decision": what}}}, err
		})
	}
}
