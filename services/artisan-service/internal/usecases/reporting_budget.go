package usecases

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A budget is a per-package cost baseline. It cannot change a buyer price,
// post a journal, approve a purchase or authorize a payout.
func (s *svc) approvePackageBudget(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in struct {
		Version   int64  `json:"version"`
		Workspace ids.ID `json:"workspace_id"`
		Currency  string `json:"currency"`
		Goods     int64  `json:"goods_cost_minor"`
		Labour    int64  `json:"labour_cost_minor"`
		Approve   bool   `json:"approve"`
	}
	s.rt.Command(w, r, "combined.budget", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.Currency != "NGN" || !in.Approve || in.Goods <= 0 || in.Labour <= 0 || in.Goods > 9000000000000000 || in.Labour > 9000000000000000 {
			return domainkit.Change{}, apperrors.InvalidRequest("Review and approve both package cost amounts in NGN.")
		}
		if e := financeOwner(ctx, tx, in.Workspace); e != nil {
			return domainkit.Change{}, e
		}
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		for _, role := range []string{"VENDOR", "ARTISAN"} {
			if e := staffRole(ctx, tx, in.Workspace, role); e != nil {
				return domainkit.Change{}, e
			}
		}
		tag, e := tx.Exec(ctx, `INSERT INTO provider_package_budgets(package_id,approved_by,goods_minor,labour_minor)
 SELECT id,created_by,$5,$6 FROM provider_mixed_packages WHERE id=$1 AND workspace_id=$2 AND version=$3 AND created_by=$4 AND published_at IS NULL AND NOT (snapshot ?| ARRAY['partnership','equipment'])
 FOR UPDATE ON CONFLICT DO NOTHING`, id, in.Workspace, in.Version, domainkit.ActorID(ctx), in.Goods, in.Labour)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, mixedChanged()
		}
		return domainkit.Change{Body: map[string]any{"package_id": id, "version": in.Version, "budget_minor": in.Goods + in.Labour, "currency": "NGN"}, Audit: &audit.Event{Action: "combined.budget", TargetType: "mixed_package", TargetID: id}}, nil
	})
}
