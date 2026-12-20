package businesshttp

import (
	"context"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/projectpayments"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/workforce"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

const projectPaymentApproval = "COMMERCIAL_EXPENSE_APPROVAL"

func (h *Handler) registerProjectPayments(r chi.Router) {
	r.Route("/project-authorizations/{id}/payments", func(r chi.Router) {
		r.Get("/payables", h.projectPayables)
		r.Post("/preview", h.previewProjectCharge)
		r.Post("/authorize", h.authorizeProjectCharge)
		r.Get("/{charge}", h.projectChargeStatus)
		r.Post("/{charge}/checkout", h.projectChargeCheckout)
		r.Post("/{charge}/allocate", h.projectChargeAllocate)
		r.Post("/{charge}/external", h.projectChargeExternal)
		r.Post("/{charge}/release", h.projectChargeRelease)
		r.Get("/{charge}/refunds/{refund}", h.projectChargeRefund)
	})
}

func businessPayableScope(p businessProject) domainkit.ProjectPayableRequest {
	return domainkit.ProjectPayableRequest{Sponsor: p.Organisation, Schedule: *p.Schedule, Receipt: p.Receipt}
}

func (h *Handler) paymentProject(ctx context.Context, tx pgx.Tx, t tenant, id ids.ID, write bool) (businessProject, error) {
	p, err := projectLookup(ctx, tx, id, t.Organisation, write)
	if err != nil {
		return p, err
	}
	if p.Schedule == nil || p.Schedule.Grant.Digest != p.Grant.Digest || !p.Schedule.Valid(h.Auth.Service.Now()) {
		return p, projectpayments.Changed()
	}
	return p, h.checkApprovedProject(ctx, tx, t, p)
}

func (h *Handler) projectPaymentSnapshot(ctx context.Context, id ids.ID, write bool) (businessProject, tenant, error) {
	var p businessProject
	var t tenant
	finance, projects := "finance:read", "projects:read"
	if write {
		finance, projects = "finance:write", "projects:write"
	}
	err := database.WithTx(ctx, h.Auth.Service.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		if t, _, err = h.authorize(ctx, tx, finance, "COMPANY", ids.Nil, write); err != nil {
			return err
		}
		if p, err = h.paymentProject(ctx, tx, t, id, false); err != nil {
			return err
		}
		_, _, err = h.authorize(ctx, tx, projects, "PROPERTY", p.Grant.Property, write)
		return err
	})
	return p, t, err
}

func (h *Handler) projectPayables(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		reply(w, r, 0, nil, projectMissing())
		return
	}
	p, _, err := h.projectPaymentSnapshot(r.Context(), id, false)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	items, err := projectpayments.Payables(r.Context(), h.Suppliers, businessPayableScope(p))
	reply(w, r, 200, map[string]any{"items": items}, err)
}

func (h *Handler) proposedProjectCharge(r *http.Request, in projectpayments.Proposal) (businessProject, domainkit.ProjectCharge, error) {
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		return businessProject{}, domainkit.ProjectCharge{}, projectMissing()
	}
	p, t, err := h.projectPaymentSnapshot(r.Context(), id, true)
	if err != nil {
		return p, domainkit.ProjectCharge{}, err
	}
	scope := businessPayableScope(p)
	items, err := projectpayments.Payables(r.Context(), h.Suppliers, scope)
	if err != nil {
		return p, domainkit.ProjectCharge{}, err
	}
	c, err := projectpayments.Prepare(in, scope, t.Account, items, h.Auth.Service.Now())
	return p, c, err
}

func projectChargeOperation(p businessProject, c domainkit.ProjectCharge) map[string]any {
	return map[string]any{"project_authorization_id": c.Grant, "charge_id": c.ID, "digest": c.ApprovalDigest(),
		"budget_id": p.Budget, "budget_line_no": p.Line, "decision": "PAY_PROJECT_CHARGE"}
}

func (h *Handler) previewProjectCharge(w http.ResponseWriter, r *http.Request) {
	var in projectpayments.Proposal
	if !decode(w, r, &in) {
		return
	}
	p, c, err := h.proposedProjectCharge(r, in)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	reply(w, r, 200, map[string]any{"charge": c, "approval_digest": c.ApprovalDigest(), "approval_action": projectPaymentApproval,
		"operation": projectChargeOperation(p, c), "amount_minor": c.Amount, "currency": c.Payable.Currency}, nil)
}

func (h *Handler) authorizeProjectCharge(w http.ResponseWriter, r *http.Request) {
	var in projectpayments.Authorization
	if !decode(w, r, &in) {
		return
	}
	_, c, err := h.proposedProjectCharge(r, in.Proposal)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	if in.Approval.ValidateV7() != nil || c.ApprovalDigest() != in.ApprovalDigest {
		reply(w, r, 0, nil, projectpayments.Changed())
		return
	}
	c.Approval = in.Approval
	c.Digest = c.ComputeDigest()
	h.financeCommand(w, r, "project-charge:"+c.ID.String(), "finance:write", true, in, func(ctx context.Context, tx pgx.Tx, t tenant, target workforce.Target) (int, any, error) {
		current, err := h.paymentProject(ctx, tx, t, c.Grant, true)
		if err != nil {
			return 0, nil, err
		}
		if t.Account != c.Actor || t.Organisation != c.Sponsor || current.Schedule.Digest != c.ScheduleDigest ||
			(current.Receipt == nil) != (c.HandoverDigest == "") || current.Receipt != nil && current.Receipt.Handover.Digest != c.HandoverDigest {
			return 0, nil, projectpayments.Changed()
		}
		if _, _, err = h.authorize(ctx, tx, "projects:write", "PROPERTY", c.Property, true); err != nil {
			return 0, nil, err
		}
		if err = h.requireCommercialApproval(ctx, tx, t, projectPaymentApproval, target.Scope, in.Approval, projectChargeOperation(current, c), "", &c.Amount, c.Payable.Currency); err != nil {
			return 0, nil, err
		}
		if _, err = projectpayments.Reserve(ctx, tx, c, *current.Schedule, h.Auth.Service.Now()); err != nil {
			return 0, nil, err
		}
		return 201, c, audit(ctx, tx, t, "PROJECT_CHARGE_AUTHORIZED", "property", c.Property, map[string]any{"charge_id": c.ID, "grant_id": c.Grant,
			"approval_id": c.Approval, "digest": c.Digest, "amount_minor": c.Amount, "currency": c.Payable.Currency})
	})
}

func (h *Handler) browserProjectCharge(r *http.Request, write bool) (domainkit.ProjectCharge, businessProject, error) {
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	charge, chargeErr := ids.ParseV7(chi.URLParam(r, "charge"))
	if err != nil || chargeErr != nil {
		return domainkit.ProjectCharge{}, businessProject{}, projectMissing()
	}
	p, t, err := h.projectPaymentSnapshot(r.Context(), id, write)
	if err != nil {
		return domainkit.ProjectCharge{}, p, err
	}
	c, err := projectpayments.Read(r.Context(), h.Auth.Service.Pool, platform.DomainBusinessOperations, t.Organisation, id, charge)
	if errors.Is(err, pgx.ErrNoRows) {
		err = projectMissing()
	}
	if err == nil && (c.Property != p.Grant.Property || c.ScheduleDigest != p.Schedule.Digest || write && c.Actor != t.Account) {
		err = projectpayments.Changed()
	}
	return c, p, err
}

func (h *Handler) projectChargeStatus(w http.ResponseWriter, r *http.Request) {
	c, _, err := h.browserProjectCharge(r, false)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	state, err := projectpayments.ReadReceipt(r.Context(), h.SupplyPayments, c)
	var ae *apperrors.Error
	if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		reply(w, r, 200, map[string]any{"charge": c, "state": "AUTHORIZED"}, nil)
		return
	}
	reply(w, r, 200, map[string]any{"charge": c, "payment": state}, err)
}

func (h *Handler) projectChargeCheckout(w http.ResponseWriter, r *http.Request) {
	c, _, err := h.browserProjectCharge(r, true)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	var email string
	if err = h.Auth.Service.Pool.QueryRow(r.Context(), "SELECT email FROM business_accounts WHERE id=$1 AND status='ACTIVE'", c.Actor).Scan(&email); err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	result, err := projectpayments.Start(r.Context(), h.SupplyPayments, c, email, h.Auth.Service.Now())
	reply(w, r, 201, result, err)
}

func (h *Handler) projectChargeAllocate(w http.ResponseWriter, r *http.Request) {
	c, _, err := h.browserProjectCharge(r, true)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	result, err := projectpayments.Allocate(r.Context(), h.SupplyPayments, c)
	reply(w, r, 200, result, err)
}

func (h *Handler) projectChargeExternal(w http.ResponseWriter, r *http.Request) {
	var in projectpayments.ExternalReference
	if !decode(w, r, &in) {
		return
	}
	c, _, err := h.browserProjectCharge(r, true)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	result, err := projectpayments.RecordExternal(r.Context(), h.SupplyPayments, c, in, h.Auth.Service.Now())
	reply(w, r, 200, result, err)
}

func (h *Handler) projectChargeRelease(w http.ResponseWriter, r *http.Request) {
	c, p, err := h.browserProjectCharge(r, true)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	scope := businessPayableScope(p)
	items, err := projectpayments.Payables(r.Context(), h.Suppliers, scope)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	proof, err := projectpayments.AcceptedReleaseProof(c, scope, items)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	result, err := projectpayments.Release(r.Context(), h.SupplyPayments, c, proof, h.Auth.Service.Now())
	reply(w, r, 200, result, err)
}

func (h *Handler) projectChargeRefund(w http.ResponseWriter, r *http.Request) {
	c, _, err := h.browserProjectCharge(r, false)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	id, err := ids.ParseV7(chi.URLParam(r, "refund"))
	if err != nil {
		reply(w, r, 0, nil, projectMissing())
		return
	}
	result, err := projectpayments.Refund(r.Context(), h.SupplyPayments, c, id)
	reply(w, r, 200, result, err)
}

func (h *Handler) internalProjectCharge(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	charge, chargeErr := ids.ParseV7(chi.URLParam(r, "charge"))
	p, ok := serviceauth.PrincipalFrom(r.Context())
	if err != nil || chargeErr != nil || !ok || p.Delegation.OrganizationID.ValidateV7() != nil {
		reply(w, r, 0, nil, projectMissing())
		return
	}
	org := p.Delegation.OrganizationID
	if claimed := r.URL.Query().Get("sponsor_id"); claimed != "" && claimed != org.String() {
		reply(w, r, 0, nil, projectMissing())
		return
	}
	var c projectpayments.AuthorizedCharge
	err = database.WithTx(r.Context(), h.Auth.Service.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		c, err = projectpayments.ReadAuthorization(ctx, tx, platform.DomainBusinessOperations, org, id, charge)
		if errors.Is(err, pgx.ErrNoRows) {
			return projectMissing()
		}
		if err != nil {
			return err
		}
		if c.Digest != r.URL.Query().Get("digest") || !c.Valid(h.Auth.Service.Now()) ||
			p.Service == platform.PaymentService && (p.Delegation.ActorDomain != platform.DomainBusinessOperations || p.Delegation.ActorID != c.Actor) {
			return projectMissing()
		}
		var t tenant
		t.Organisation = org
		if err = tx.QueryRow(ctx, `SELECT o.state FROM organisations o JOIN staff_memberships m ON m.organisation_id=o.id
 JOIN business_accounts a ON a.id=m.account_id WHERE o.id=$1 AND a.id=$2 AND a.status='ACTIVE' AND o.state='ACTIVE'
 AND m.status='ACTIVE' AND m.effective_at<=statement_timestamp() AND (m.expires_at IS NULL OR m.expires_at>statement_timestamp())
 FOR SHARE OF o,m,a`, org, c.Actor).Scan(&t.State); errors.Is(err, pgx.ErrNoRows) {
			return projectMissing()
		} else if err != nil {
			return err
		}
		current, err := h.paymentProject(ctx, tx, t, id, false)
		if err != nil {
			return err
		}
		if c.Property != current.Grant.Property || c.ScheduleDigest != current.Schedule.Digest {
			return projectMissing()
		}
		return nil
	})
	reply(w, r, 200, c, err)
}
