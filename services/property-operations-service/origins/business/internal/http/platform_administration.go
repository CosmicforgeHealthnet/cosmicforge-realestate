package businesshttp

import (
	"context"
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/organisation"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// Platform administration may hold a company or one of its listings. The
// company keeps its records and its people keep their sign-in; what it can no
// longer do is trade, and it cannot lift the hold itself.

// PlatformDecision is one decision. Reference is the decision's own
// identity in admin-service: repeating it changes nothing.
type PlatformDecision struct {
	Decision  string `json:"decision"`
	Reason    string `json:"reason"`
	Reference string `json:"reference"`
}

func (h *Handler) registerPlatformRoutes(r chi.Router) {
	r.Group(h.registerMarketDesk)
	r = r.With(serviceauth.RequireCaller(platform.AdminService))
	r.Post("/platform/organisations/{org}/decisions", h.decideCompany)
	r.Post("/platform/organisations/{org}/listings/{id}/decisions", h.decideListing)
}

func platformDecision(w http.ResponseWriter, r *http.Request, allowed ...string) (org, admin ids.ID, in PlatformDecision, ok bool) {
	p, _ := serviceauth.PrincipalFrom(r.Context())
	org, e := ids.ParseV7(chi.URLParam(r, "org"))
	if p.Delegation.ActorDomain != platform.DomainAdmin || p.Delegation.ActorID.IsZero() {
		reply(w, r, 0, nil, apperrors.PermissionDenied("Name the administrator who decided."))
		return
	}
	if !decode(w, r, &in) {
		return
	}
	in.Reason, in.Reference = strings.TrimSpace(in.Reason), strings.TrimSpace(in.Reference)
	known := false
	for _, d := range allowed {
		known = known || d == in.Decision
	}
	if e != nil || !known || !validStaffReason(in.Reason) || len(in.Reason) > 1000 || !opsText(in.Reference, 3, 200) {
		reply(w, r, 0, nil, apperrors.InvalidRequest("One of "+strings.Join(allowed, ", ")+", a reason and a decision reference are required."))
		return
	}
	return org, p.Delegation.ActorID, in, true
}

// recordPlatformDecision stores the decision once; repeated says that it is
// already in force.
func recordPlatformDecision(ctx context.Context, tx pgx.Tx, org ids.ID, listing *ids.ID, admin ids.ID, in PlatformDecision) (id ids.ID, repeated bool, e error) {
	id = ids.New()
	tag, e := tx.Exec(ctx, `INSERT INTO platform_decisions(id,organisation_id,listing_id,decision,reason,reference,decided_by) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(reference) DO NOTHING`, id, org, listing, in.Decision, in.Reason, in.Reference, admin)
	if e != nil || tag.RowsAffected() == 1 {
		return id, false, e
	}
	var same bool
	if e = tx.QueryRow(ctx, `SELECT organisation_id=$2 AND listing_id IS NOT DISTINCT FROM $3 AND decision=$4 AND reason=$5 AND decided_by=$6 FROM platform_decisions WHERE reference=$1`, in.Reference, org, listing, in.Decision, in.Reason, admin).Scan(&same); e == nil && !same {
		e = apperrors.Conflict("DECISION_REFERENCE_USED", "This reference already names a different decision.")
	}
	return id, true, e
}

func (h *Handler) decideCompany(w http.ResponseWriter, r *http.Request) {
	org, admin, in, ok := platformDecision(w, r, "RESTRICT", "SUSPEND", "RELEASE")
	if !ok {
		return
	}
	var out struct {
		ID      ids.ID `json:"organisation_id"`
		State   string `json:"state"`
		Hold    string `json:"platform_hold"`
		Version int64  `json:"version"`
	}
	e := withServiceTx(r.Context(), h, func(ctx context.Context, tx pgx.Tx) error {
		load := func() error {
			e := tx.QueryRow(ctx, `SELECT id,state,platform_hold,version FROM organisations WHERE id=$1 FOR UPDATE`, org).Scan(&out.ID, &out.State, &out.Hold, &out.Version)
			if e == pgx.ErrNoRows {
				return apperrors.NotFound("ORGANISATION_NOT_FOUND", "There is no such company.")
			}
			return e
		}
		if e := load(); e != nil {
			return e
		}
		id, repeated, e := recordPlatformDecision(ctx, tx, org, nil, admin, in)
		if e != nil || repeated {
			return e
		}
		if out.State == "CLOSED" {
			return apperrors.Conflict("LIFECYCLE_CONFLICT", "The company is closed.")
		}
		state, source, hold := map[string]string{"RESTRICT": "RESTRICTED", "SUSPEND": "SUSPENDED"}[in.Decision], "ADMIN", ""
		hold = state
		if in.Decision == "RELEASE" {
			if out.Hold == "" {
				return apperrors.Conflict("LIFECYCLE_CONFLICT", "The company is not held.")
			}
			// Verification may have ended during the hold. The company then
			// stays restricted until it proves itself again.
			var current bool
			if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM verification_links WHERE organisation_id=$1 AND purpose='KYB' AND provider_status='VERIFIED' AND expires_at>$2)`, org, h.Auth.Service.Now().UTC()).Scan(&current); e != nil {
				return e
			}
			if state, source = "RESTRICTED", "KYB"; current {
				state, source = "ACTIVE", ""
			}
		}
		if out.State == "CLOSURE_PENDING" { // a hold does not stop the closing
			state = out.State
		}
		var representative ids.ID
		if e = tx.QueryRow(ctx, `UPDATE organisations SET state=$2,restriction_source=$3,platform_hold=$4,version=version+1,authorization_version=authorization_version+1,updated_at=now() WHERE id=$1 RETURNING representative_account_id`, org, state, source, hold).Scan(&representative); e != nil {
			return e
		}
		if in.Decision == "SUSPEND" {
			if e = h.stopCompanyListings(ctx, tx, org, representative, in.Reason); e != nil {
				return e
			}
		}
		t := workerTenant(org)
		if e = h.accessEvent(ctx, tx, tenant{Organisation: org, Account: representative}, "PLATFORM_"+in.Decision, "business.organisation.state_changed.v1", "organisation", org, map[string]any{"decision_id": id, "reference": in.Reference, "decided_by_admin": admin}); e != nil {
			return e
		}
		if e = audit(ctx, tx, t, "PLATFORM_DECISION", "organisation", org, map[string]any{"decision": in.Decision, "reference": in.Reference, "decided_by_admin": admin}); e != nil {
			return e
		}
		if e = h.queueNotice(ctx, tx, representative, "Company account", "CosmicForge changed your company account to "+strings.ToLower(state)+".", true); e != nil {
			return e
		}
		return load()
	})
	reply(w, r, 200, out, e)
}

// stopCompanyListings takes everything the company sells off every channel.
func (h *Handler) stopCompanyListings(ctx context.Context, tx pgx.Tx, org, representative ids.ID, reason string) error {
	rows, e := tx.Query(ctx, `SELECT id FROM listings WHERE organisation_id=$1 AND state='PUBLISHED' ORDER BY id FOR UPDATE`, org)
	if e != nil {
		return e
	}
	list, e := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if e != nil {
		return e
	}
	for _, id := range list {
		l, e := loadListing(ctx, tx, org, id)
		if e == nil {
			_, _, e = h.stopListingAs(ctx, tx, tenant{Organisation: org, Account: representative}, workerTenant(org), l, reason, "PAUSED")
		}
		if e != nil {
			return e
		}
	}
	return nil
}

func (h *Handler) decideListing(w http.ResponseWriter, r *http.Request) {
	org, admin, in, ok := platformDecision(w, r, "PAUSE", "WITHDRAW", "RELEASE")
	if !ok {
		return
	}
	id, e := ids.ParseV7(chi.URLParam(r, "id"))
	if e != nil {
		reply(w, r, 0, nil, apperrors.InvalidRequest("A listing identifier is required."))
		return
	}
	var out CommercialListing
	held := false
	e = withServiceTx(r.Context(), h, func(ctx context.Context, tx pgx.Tx) error {
		var representative ids.ID
		e := tx.QueryRow(ctx, `SELECT l.platform_hold,o.representative_account_id FROM listings l JOIN organisations o ON o.id=l.organisation_id WHERE l.organisation_id=$1 AND l.id=$2 FOR UPDATE OF l`, org, id).Scan(&held, &representative)
		if e == pgx.ErrNoRows {
			return apperrors.NotFound("LISTING_NOT_FOUND", "There is no such listing.")
		}
		if e != nil {
			return e
		}
		if out, e = loadListing(ctx, tx, org, id); e != nil {
			return e
		}
		_, repeated, e := recordPlatformDecision(ctx, tx, org, &id, admin, in)
		if e != nil || repeated {
			return e
		}
		switch {
		case in.Decision == "RELEASE" && !held:
			return apperrors.Conflict("LISTING_NOT_HELD", "The listing is not held.")
		case in.Decision != "RELEASE" && out.State == "ARCHIVED":
			return apperrors.Conflict("LIFECYCLE_CONFLICT", "The listing is archived.")
		}
		held = in.Decision != "RELEASE"
		if held && out.State != "WITHDRAWN" {
			state := map[string]string{"PAUSE": "PAUSED", "WITHDRAW": "WITHDRAWN"}[in.Decision]
			if out.State != state {
				if _, _, e = h.stopListingAs(ctx, tx, tenant{Organisation: org, Account: representative}, workerTenant(org), out, in.Reason, state); e != nil {
					return e
				}
			}
		}
		// A released listing stays paused: the company publishes it again.
		if _, e = tx.Exec(ctx, `UPDATE listings SET platform_hold=$3,version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`, org, id, held); e != nil {
			return e
		}
		if e = audit(ctx, tx, workerTenant(org), "PLATFORM_DECISION", "listing", id, map[string]any{"decision": in.Decision, "reference": in.Reference, "decided_by_admin": admin}); e != nil {
			return e
		}
		if e = h.queueNotice(ctx, tx, representative, "Listing review", "CosmicForge reviewed one of your listings: "+strings.ToLower(in.Decision)+".", false); e != nil {
			return e
		}
		out, e = loadListing(ctx, tx, org, id)
		return e
	})
	reply(w, r, 200, map[string]any{"listing": out, "platform_hold": held}, e)
}

// notHeld refuses to publish what platform administration holds.
func notHeld(ctx context.Context, tx pgx.Tx, org, listing ids.ID) error {
	var company string
	var held bool
	if e := tx.QueryRow(ctx, `SELECT o.platform_hold,l.platform_hold FROM listings l JOIN organisations o ON o.id=l.organisation_id WHERE l.organisation_id=$1 AND l.id=$2`, org, listing).Scan(&company, &held); e != nil {
		return e
	}
	if held || company != "" {
		return apperrors.PermissionDenied("CosmicForge holds this listing or company. Ask support for a review.")
	}
	return nil
}

// heldRefuses leaves a company held by the platform only its own closure.
func heldRefuses(hold string, to organisation.State) error {
	if hold == "" || to == organisation.ClosurePending || to == organisation.Closed {
		return nil
	}
	return apperrors.PermissionDenied("CosmicForge holds this company. Ask support for a review.")
}
