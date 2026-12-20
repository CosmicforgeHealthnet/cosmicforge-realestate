package businesshttp

// A delegated property manager acting through a typed command (PM spec §13,
// S13-02). internalManagerCommand has already re-authorized the live
// manager_assignment (manager, state, term, property, delegated capability)
// in the transaction; the Business PMS rules then run unchanged, with
// authority narrowed to exactly the staff capabilities that one action needs,
// on that one property. Anything else (approvals, unblocking, other
// properties, company scope) is denied as it would be for staff without the
// grant. Records are attributed to the organisation account that created the
// delegation; the hospitality history and receipt name the manager.

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/workforce"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type managerActing struct {
	Organisation, Assignment, Property, Manager, Delegator ids.ID
	// Capabilities are the staff capabilities this action may use.
	Capabilities []string
	// StepUp is true when property-manager-service enforced the acting
	// person's recent step-up for this action (registry MFA).
	StepUp bool
}

type managerActingKey struct{}

func withManagerActing(ctx context.Context, m managerActing) context.Context {
	return context.WithValue(ctx, managerActingKey{}, m)
}

func managerActingFrom(ctx context.Context) (managerActing, bool) {
	m, ok := ctx.Value(managerActingKey{}).(managerActing)
	return m, ok
}

func (h *Handler) loadManagerActing(ctx context.Context, q database.Querier, m managerActing) (tenant, error) {
	t := tenant{Organisation: m.Organisation, Account: m.Delegator}
	if err := q.QueryRow(ctx, `SELECT state FROM organisations WHERE id=$1`, m.Organisation).Scan(&t.State); err != nil {
		return t, apperrors.PermissionDenied("Organisation access denied.")
	}
	now := h.Auth.Service.Now().UTC()
	if t.State == "ACTIVE" {
		var current bool
		if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM verification_links WHERE organisation_id=$1 AND purpose='KYB' AND provider_status='VERIFIED' AND expires_at>$2)`, m.Organisation, now).Scan(&current); err != nil {
			return t, err
		}
		if !current {
			t.State = "RESTRICTED"
		}
	}
	if t.State != "ACTIVE" {
		return t, apperrors.PermissionDenied("The organisation is " + t.State + "; delegated operations are paused.")
	}
	if m.StepUp {
		t.MFAAt = &now
	}
	return t, nil
}

func (h *Handler) authorizeManagerActing(ctx context.Context, q database.Querier, m managerActing, capability, kind string, id ids.ID, stepUp bool) (tenant, workforce.Target, error) {
	t, err := h.loadManagerActing(ctx, q, m)
	if err != nil {
		return t, workforce.Target{}, err
	}
	if kind != "PROPERTY" || id != m.Property {
		return t, workforce.Target{}, apperrors.PermissionDenied("The delegation covers only its own property.")
	}
	target, err := resolve(ctx, q, t.Organisation, kind, id)
	if err != nil {
		return t, target, err
	}
	allowed := false
	for _, c := range m.Capabilities {
		allowed = allowed || c == capability
	}
	if !allowed {
		return t, target, apperrors.PermissionDenied("The delegation does not extend to " + capability + "; this stays with the organisation.")
	}
	if stepUp && !m.StepUp {
		return t, target, apperrors.PermissionDenied("Recent MFA is required.")
	}
	return t, target, nil
}
