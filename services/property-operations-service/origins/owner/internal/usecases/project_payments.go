package usecases

import (
	"context"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/projectpayments"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

type ProjectChargePreview struct {
	Charge         domainkit.ProjectCharge `json:"charge"`
	ApprovalDigest string                  `json:"approval_digest"`
}

func (s *Service) ownerPaymentScope(ctx context.Context, subj authz.Subject, id ids.ID, write bool) (domainkit.ProjectPayableRequest, error) {
	var out domainkit.ProjectPayableRequest
	if subj.Kind != authz.KindOwnerSession || write && !s.stepUpFresh(subj) {
		return out, apperrors.PermissionDenied("A current Owner session and applicable recent authentication are required.")
	}
	p, err := s.loadProject(ctx, subj, id, false, false)
	if err != nil {
		return out, err
	}
	if p.Owner != accountOf(subj) || p.Schedule == nil || !p.Schedule.Valid(s.now()) || p.Schedule.Grant.Digest != p.Grant.Digest {
		return out, projectpayments.Changed()
	}
	if _, err = s.authorize(ctx, subj, authz.Do(authz.CapOwnershipManage), p.Grant.Property); err != nil {
		return out, err
	}
	out.Sponsor, out.Schedule = p.Owner, *p.Schedule
	err = s.dbq(ctx).QueryRow(ctx, "SELECT handover FROM owner_project_authorizations WHERE id=$1 AND owner_id=$2 FOR SHARE", id, p.Owner).Scan(&out.Receipt)
	return out, err
}

func (s *Service) ownerPaymentSnapshot(ctx context.Context, subj authz.Subject, id ids.ID, write bool) (domainkit.ProjectPayableRequest, error) {
	var scope domainkit.ProjectPayableRequest
	err := s.InTx(ctx, func(ctx context.Context) error {
		var err error
		scope, err = s.ownerPaymentScope(ctx, subj, id, write)
		return err
	})
	return scope, err
}

func (s *Service) ProjectPayables(ctx context.Context, subj authz.Subject, id ids.ID) ([]domainkit.ProjectPayable, error) {
	scope, err := s.ownerPaymentSnapshot(ctx, subj, id, false)
	if err != nil {
		return nil, err
	}
	return projectpayments.Payables(ctx, s.Suppliers, scope)
}

func (s *Service) PreviewProjectCharge(ctx context.Context, subj authz.Subject, id ids.ID, in projectpayments.Proposal) (ProjectChargePreview, error) {
	scope, err := s.ownerPaymentSnapshot(ctx, subj, id, true)
	if err != nil {
		return ProjectChargePreview{}, err
	}
	items, err := projectpayments.Payables(ctx, s.Suppliers, scope)
	if err != nil {
		return ProjectChargePreview{}, err
	}
	c, err := projectpayments.Prepare(in, scope, accountOf(subj), items, s.now())
	return ProjectChargePreview{Charge: c, ApprovalDigest: c.ApprovalDigest()}, err
}

func (s *Service) AuthorizeProjectCharge(ctx context.Context, subj authz.Subject, id ids.ID, in projectpayments.Authorization, preview ProjectChargePreview) (domainkit.ProjectCharge, error) {
	c := preview.Charge
	if !in.Approval.IsZero() || c.ApprovalDigest() != in.ApprovalDigest || preview.ApprovalDigest != in.ApprovalDigest {
		return domainkit.ProjectCharge{}, projectpayments.Changed()
	}
	err := s.InTx(ctx, func(ctx context.Context) error {
		scope, err := s.ownerPaymentScope(ctx, subj, id, true)
		if err != nil {
			return err
		}
		if c.Actor != scope.Sponsor || c.ScheduleDigest != scope.Schedule.Digest ||
			(scope.Receipt == nil) != (c.HandoverDigest == "") || scope.Receipt != nil && scope.Receipt.Handover.Digest != c.HandoverDigest {
			return projectpayments.Changed()
		}
		// The stepped-up Owner's explicit confirmation is the charge consent.
		// Its durable reference is the charge ID, including on replay.
		c.Approval = c.ID
		c.Digest = c.ComputeDigest()
		created, err := projectpayments.Reserve(ctx, mustTx(ctx), c, scope.Schedule, s.now())
		if err != nil || !created {
			return err
		}
		return s.record(ctx, "project.charge.authorized", "project_authorization", id,
			map[string]any{"charge_id": c.ID, "approval_id": c.Approval, "digest": c.Digest, "amount_minor": c.Amount, "currency": c.Payable.Currency}, nil)
	})
	return c, err
}

func (s *Service) currentProjectCharge(ctx context.Context, subj authz.Subject, id, charge ids.ID, write bool) (domainkit.ProjectCharge, domainkit.ProjectPayableRequest, error) {
	scope, err := s.ownerPaymentSnapshot(ctx, subj, id, write)
	if err != nil {
		return domainkit.ProjectCharge{}, scope, err
	}
	c, err := projectpayments.Read(ctx, s.dbq(ctx), platform.DomainIndividualOwner, scope.Sponsor, id, charge)
	if isNoRows(err) {
		err = notFound("project_charge")
	}
	if err == nil && (c.Actor != scope.Sponsor || c.Property != scope.Schedule.Grant.Property || c.ScheduleDigest != scope.Schedule.Digest) {
		err = projectpayments.Changed()
	}
	return c, scope, err
}

func (s *Service) ProjectChargeStatus(ctx context.Context, subj authz.Subject, id, charge ids.ID) (any, error) {
	c, _, err := s.currentProjectCharge(ctx, subj, id, charge, false)
	if err != nil {
		return nil, err
	}
	state, err := projectpayments.ReadReceipt(ctx, s.SupplyPayments, c)
	var ae *apperrors.Error
	if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		return map[string]any{"charge": c, "state": "AUTHORIZED"}, nil
	}
	return map[string]any{"charge": c, "payment": state}, err
}

func (s *Service) CheckoutProjectCharge(ctx context.Context, subj authz.Subject, id, charge ids.ID) (projectpayments.Checkout, error) {
	c, _, err := s.currentProjectCharge(ctx, subj, id, charge, true)
	if err != nil {
		return projectpayments.Checkout{}, err
	}
	var email string
	if err = s.dbq(ctx).QueryRow(ctx, "SELECT email FROM owner_accounts WHERE account_id=$1 AND status='ACTIVE'", c.Actor).Scan(&email); err != nil {
		return projectpayments.Checkout{}, err
	}
	return projectpayments.Start(ctx, s.SupplyPayments, c, email, s.now())
}

func (s *Service) AllocateProjectCharge(ctx context.Context, subj authz.Subject, id, charge ids.ID) (projectpayments.Receipt, error) {
	c, _, err := s.currentProjectCharge(ctx, subj, id, charge, true)
	if err != nil {
		return projectpayments.Receipt{}, err
	}
	return projectpayments.Allocate(ctx, s.SupplyPayments, c)
}

func (s *Service) RecordExternalProjectCharge(ctx context.Context, subj authz.Subject, id, charge ids.ID, in projectpayments.ExternalReference) (any, error) {
	c, _, err := s.currentProjectCharge(ctx, subj, id, charge, true)
	if err != nil {
		return nil, err
	}
	return projectpayments.RecordExternal(ctx, s.SupplyPayments, c, in, s.now())
}

func (s *Service) ReleaseProjectCharge(ctx context.Context, subj authz.Subject, id, charge ids.ID) (projectpayments.Receipt, error) {
	c, scope, err := s.currentProjectCharge(ctx, subj, id, charge, true)
	if err != nil {
		return projectpayments.Receipt{}, err
	}
	items, err := projectpayments.Payables(ctx, s.Suppliers, scope)
	if err != nil {
		return projectpayments.Receipt{}, err
	}
	proof, err := projectpayments.AcceptedReleaseProof(c, scope, items)
	if err != nil {
		return projectpayments.Receipt{}, err
	}
	return projectpayments.Release(ctx, s.SupplyPayments, c, proof, s.now())
}

func (s *Service) ProjectChargeRefund(ctx context.Context, subj authz.Subject, id, charge, refund ids.ID) (projectpayments.RefundStatus, error) {
	c, _, err := s.currentProjectCharge(ctx, subj, id, charge, false)
	if err != nil {
		return projectpayments.RefundStatus{}, err
	}
	return projectpayments.Refund(ctx, s.SupplyPayments, c, refund)
}

func (s *Service) InternalProjectCharge(ctx context.Context, subj authz.Subject, id, charge, sponsor ids.ID, digest string) (projectpayments.AuthorizedCharge, error) {
	var c projectpayments.AuthorizedCharge
	p, ok := serviceauth.PrincipalFrom(ctx)
	if !ok || subj.Kind != authz.KindService || p.Service != platform.ArtisanService && p.Service != platform.PaymentService ||
		!p.Delegation.OrganizationID.IsZero() || sponsor.ValidateV7() != nil ||
		p.Service == platform.PaymentService && (p.Delegation.ActorID != sponsor || p.Delegation.ActorDomain != platform.DomainIndividualOwner) {
		return c, notFound("project_charge")
	}
	err := s.InTx(ctx, func(ctx context.Context) error {
		var err error
		c, err = projectpayments.ReadAuthorization(ctx, s.dbq(ctx), platform.DomainIndividualOwner, sponsor, id, charge)
		if isNoRows(err) {
			return notFound("project_charge")
		}
		if err != nil {
			return err
		}
		if c.Digest != digest || !c.Valid(s.now()) {
			return notFound("project_charge")
		}
		var row ownerProject
		err = s.dbq(ctx).QueryRow(ctx, `SELECT grant_data,authority_id,owner_id,authority_version,schedule FROM owner_project_authorizations
 WHERE id=$1 AND owner_id=$2 AND state='APPROVED' FOR SHARE`, id, sponsor).Scan(&row.Grant, &row.Authority, &row.Owner, &row.Revision, &row.Schedule)
		if isNoRows(err) {
			return notFound("project_charge")
		}
		if err != nil {
			return err
		}
		if !row.Grant.Valid(s.now()) || row.Schedule == nil || !row.Schedule.Valid(s.now()) || row.Schedule.Grant.Digest != row.Grant.Digest ||
			row.Schedule.Digest != c.ScheduleDigest || row.Grant.Property != c.Property {
			return projectpayments.Changed()
		}
		authority, revision, err := s.projectAuthority(ctx, c.Property, sponsor)
		if err != nil {
			return err
		}
		if authority != row.Authority || revision != row.Revision {
			return projectpayments.Changed()
		}
		allowed, _, err := s.consentSatisfied(ctx, c.Property, "PROJECT_SUPPLY", id, sponsor)
		if err != nil {
			return err
		}
		if !allowed {
			return projectpayments.Changed()
		}
		var committed bool
		err = s.dbq(ctx).QueryRow(ctx, `SELECT EXISTS(SELECT FROM owner_project_commitments
 WHERE grant_id=$1 AND digest=$2 AND amount_minor=$3 AND currency=$4 FOR SHARE)`, id, row.Grant.Digest, row.Grant.Budget, row.Grant.Currency).Scan(&committed)
		if err == nil && !committed {
			return projectpayments.Changed()
		}
		return err
	})
	return c, err
}
