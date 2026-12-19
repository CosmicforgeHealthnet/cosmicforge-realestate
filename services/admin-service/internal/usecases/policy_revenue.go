package usecases

import (
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
)

func (s *svc) policyRevenue(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, err := pathID(r, "id")
	var policy FinancialPolicy
	if err == nil {
		policy, err = s.loadFP(r.Context(), s.rt.Pool, id, false)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	// Historical versions remain useful after deactivation or supersession.
	if policy.ActivatedAt == nil {
		domainkit.Fail(w, r, apperrors.Conflict("POLICY_NEVER_ACTIVATED", "This version has no confirmed Payment activation."))
		return
	}
	c, err := s.payment()
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var out struct {
		Data domainkit.PolicyRevenue `json:"data"`
	}
	if err = c.Do(r.Context(), httpx.Request{Method: http.MethodGet, Path: "/internal/v1/financial-policies/" + id.String() + "/revenue"}, &out); err != nil {
		domainkit.Fail(w, r, httpx.ToAppError(err))
		return
	}
	if !matchesRevenue(policy, out.Data) {
		domainkit.Fail(w, r, apperrors.Unavailable("Payment returned inconsistent policy totals."))
		return
	}
	domainkit.Data(w, http.StatusOK, out.Data)
}

func matchesRevenue(p FinancialPolicy, v domainkit.PolicyRevenue) bool {
	if v.Policy != p.ID || v.Key != p.PolicyKey || v.Version != p.VersionLabel || v.Currency != p.Currency || v.Observed.IsZero() || v.Items == nil {
		return false
	}
	seen := map[string]bool{}
	for _, x := range v.Items {
		if x.Entity == "" || seen[x.Entity] || x.Allocations < 1 || x.Funded < 0 || x.Funded > x.Allocations || x.Review < 0 || x.Review > x.Allocations || x.Gross <= 0 || x.Beneficiaries < 0 || x.Commission < 0 || x.Released < 0 || x.Released > x.Commission || x.GMV < x.Beneficiaries || x.GMV-x.Beneficiaries != x.Commission || x.Refunded < 0 || x.Reversed < 0 {
			return false
		}
		rest := x.Gross
		for _, amount := range []int64{x.GMV, x.Tax, x.Deposits, x.Other} {
			if amount < 0 || amount > rest {
				return false
			}
			rest -= amount
		}
		if rest != 0 {
			return false
		}
		seen[x.Entity] = true
	}
	return true
}
