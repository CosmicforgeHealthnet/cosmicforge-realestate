package usecases

import (
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func (s *svc) businessPayment(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	work, e := s.ownedWork(r.Context(), s.rt.Pool, id, false)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var out struct {
		ConfirmedRefundMinor int64      `json:"confirmed_refund_minor"`
		RefundPending        bool       `json:"refund_pending"`
		RefundObservedAt     *time.Time `json:"refund_observed_at,omitempty"`
		Assignment           ids.ID     `json:"assignment_id"`
		Work                 ids.ID     `json:"work_order_id"`
		Collection           string     `json:"collection_state"`
		Settlement           string     `json:"settlement_state,omitempty"`
		Funding              bool       `json:"funding_confirmed"`
		Reversed             int64      `json:"reversed_minor"`
	}
	path := "/provider-assignments/" + work.BusinessAssignmentID.String() + "/payment?account_id=" + domainkit.ActorID(r.Context()).String()
	if e = s.rt.CallBusiness(r.Context(), work.OrganisationID, http.MethodGet, path, "", nil, &out); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if out.Work != work.WorkOrderID || out.Assignment != work.BusinessAssignmentID || out.Collection == "" || out.ConfirmedRefundMinor < 0 || out.Reversed < 0 || out.RefundObservedAt != nil && out.RefundObservedAt.IsZero() {
		domainkit.Fail(w, r, apperrors.Conflict("MAINTENANCE_PAYMENT_CHANGED", "Payment readback is for another assignment."))
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, out)
}
