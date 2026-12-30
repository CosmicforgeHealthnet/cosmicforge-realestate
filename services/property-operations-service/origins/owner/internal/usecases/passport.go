package usecases

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/repositories/db"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

func ownerPassport(property ids.ID) passport.Property {
	return passport.Property{Source: platform.DomainIndividualOwner, ID: property}
}

// passportHolder proves that the caller controls ownership of the property.
func (s *Service) passportHolder(ctx context.Context, subj authz.Subject, property ids.ID, write bool) (passport.Holder, error) {
	act := authz.Read(authz.CapOwnershipManage)
	if write {
		act = authz.Do(authz.CapOwnershipManage)
	}
	_, err := s.authorize(ctx, subj, act, property)
	return passport.Holder{Property: ownerPassport(property), Actor: accountOf(subj)}, err
}

// PropertyPassport is the owner's view of the passport.
func (s *Service) PropertyPassport(ctx context.Context, subj authz.Subject, property ids.ID) (passport.View, error) {
	h, err := s.passportHolder(ctx, subj, property, false)
	if err != nil {
		return passport.View{}, err
	}
	return passport.Read(ctx, s.dbq(ctx), h.Property, "OWNER", s.now())
}

// PassportOffers are the professional records that wait for the owner.
func (s *Service) PassportOffers(ctx context.Context, subj authz.Subject, property ids.ID) ([]passport.Component, error) {
	h, err := s.passportHolder(ctx, subj, property, false)
	if err != nil {
		return nil, err
	}
	return passport.Offers(ctx, s.Projects, h)
}

// DecidePassport accepts, rejects or revokes one component at its source.
func (s *Service) DecidePassport(ctx context.Context, subj authz.Subject, property, component ids.ID, in passport.Decision) (passport.Component, error) {
	h, err := s.passportHolder(ctx, subj, property, true)
	if err != nil {
		return passport.Component{}, err
	}
	return passport.Decide(ctx, s.Pool, s.Projects, h, component, in, requestcontext.From(ctx).IdempotencyKey)
}

// RecordPassportDecision keeps the owner's decision in the audit history.
func (s *Service) RecordPassportDecision(ctx context.Context, property ids.ID, in passport.Decision, out passport.Component) error {
	return s.InTx(ctx, func(ctx context.Context) error {
		return s.record(ctx, "passport.component_"+lower(in.Action), "property", property, map[string]any{"component_id": out.ID, "component_version": out.Version, "state": out.State, "visibility": in.Visibility}, nil)
	})
}

// PassportReport opens the signed report behind an accepted component.
func (s *Service) PassportReport(ctx context.Context, subj authz.Subject, property, component ids.ID) (json.RawMessage, error) {
	h, err := s.passportHolder(ctx, subj, property, false)
	if err != nil {
		return nil, err
	}
	return passport.Report(ctx, s.Projects, h, component, "OWNER", string(h.Source)+":"+h.Actor.String(), "Property passport of the owner", "passport-read:"+ids.New().String())
}

// SharePassport gives a prospective buyer or adviser limited access.
func (s *Service) SharePassport(ctx context.Context, subj authz.Subject, property ids.ID, in passport.ShareInput) (passport.Grant, error) {
	var out passport.Grant
	err := s.InTx(ctx, func(ctx context.Context) error {
		h, err := s.passportHolder(ctx, subj, property, true)
		if err != nil {
			return err
		}
		if out, err = passport.Share(ctx, mustTx(ctx), h, in, s.now()); err != nil {
			return err
		}
		return s.record(ctx, "passport.shared", "property", property, map[string]any{"grant_id": out.ID, "expires_at": out.ExpiresAt}, nil)
	})
	return out, err
}

// PassportShares lists the access that was given.
func (s *Service) PassportShares(ctx context.Context, subj authz.Subject, property ids.ID) ([]passport.Grant, error) {
	h, err := s.passportHolder(ctx, subj, property, false)
	if err != nil {
		return nil, err
	}
	return passport.Shares(ctx, s.dbq(ctx), h.Property)
}

// UnsharePassport ends access at once.
func (s *Service) UnsharePassport(ctx context.Context, subj authz.Subject, property, grant ids.ID) (passport.Grant, error) {
	var out passport.Grant
	err := s.InTx(ctx, func(ctx context.Context) error {
		h, err := s.passportHolder(ctx, subj, property, true)
		if err != nil {
			return err
		}
		if out, err = passport.Unshare(ctx, mustTx(ctx), h.Property, grant, s.now()); err != nil {
			return err
		}
		return s.record(ctx, "passport.unshared", "property", property, map[string]any{"grant_id": grant}, nil)
	})
	return out, err
}

// RefreshListingProof reads the professional records again before a
// publication. It runs outside the transaction of the publication.
func (s *Service) RefreshListingProof(ctx context.Context, subj authz.Subject, id ids.ID) error {
	l, _, err := s.listingFor(ctx, subj, id, authz.Read(authz.CapListingManage))
	if err != nil {
		// The publication itself reports what is not allowed.
		return nil //nolint:nilerr
	}
	return passport.Refresh(ctx, s.Pool, s.Projects, ownerPassport(l.PropertyID), l.TransactionType, s.now())
}

// refreshDelegatedProof does the same for a manager with a live assignment.
func (s *Service) refreshDelegatedProof(ctx context.Context, manager ids.ID, in DelegatedCommandInput) error {
	id, err := payloadID(in.Payload, "listing_id")
	if err != nil {
		return nil //nolint:nilerr // the command itself reports a missing listing
	}
	var property ids.ID
	var category string
	err = s.Pool.QueryRow(ctx, `SELECT l.property_id,l.transaction_type FROM listings l JOIN manager_assignments a ON a.property_id=l.property_id WHERE l.id=$1 AND a.id=$2 AND a.manager_ref_id=$3 AND a.status IN ('ACTIVE','EXPIRING')`, id, in.AssignmentID, manager).Scan(&property, &category)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return passport.Refresh(ctx, s.Pool, s.Projects, ownerPassport(property), category, s.now())
}

func (s *Service) recordProof(ctx context.Context, l db.Listing, live bool) error {
	p := ownerPassport(l.PropertyID)
	out, err := passport.Check(ctx, mustTx(ctx), p, l.TransactionType, live, s.now())
	if err != nil {
		return err
	}
	return out.Record(ctx, mustTx(ctx), p, l.ID, l.TransactionType)
}

// RunListingProof takes public listings down when the proof that the policy
// asks for was withdrawn, expired or contradicted. Marketplace learns of it
// from the listing's own event.
func (s *Service) RunListingProof(ctx context.Context, batch int32) error {
	ctx = requestcontext.Job(ctx, "owner-listing-proof")
	if ok, err := passport.Installed(ctx, s.Pool); err != nil || !ok {
		return err
	}
	rows, err := s.Pool.Query(ctx, `SELECT l.id FROM listings l CROSS JOIN LATERAL property_operations.passport_gate('individual-owner',l.property_id,l.transaction_type,true,$1) g WHERE l.status='PUBLISHED' AND jsonb_array_length(g.problems)>0 ORDER BY l.id LIMIT $2`, s.now(), batch)
	if err != nil {
		return err
	}
	due, err := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if err != nil {
		return err
	}
	for _, id := range due {
		err := s.InTx(ctx, func(ctx context.Context) error {
			l, err := s.q.GetListingForUpdate(ctx, mustTx(ctx), id)
			if err != nil || l.Status != "PUBLISHED" {
				return err
			}
			out, err := passport.Check(ctx, mustTx(ctx), ownerPassport(l.PropertyID), l.TransactionType, true, s.now())
			if err != nil || len(out.Problems) == 0 {
				return err
			}
			if err = out.Record(ctx, mustTx(ctx), ownerPassport(l.PropertyID), l.ID, l.TransactionType); err != nil {
				return err
			}
			return s.pauseTx(ctx, l, "SYSTEM", "PROOF_REQUIRED")
		})
		if err != nil && apperrors.CodeOf(err) != "VERSION_CONFLICT" && apperrors.CodeOf(err) != apperrors.CodeInvalidStateTransition {
			return err
		}
	}
	return nil
}

func init() {
	// The former owner's guests lose access; the new owner decides again.
	ownerChangedHooks = append(ownerChangedHooks, func(s *Service, ctx context.Context, propertyID, _, _ ids.ID) error {
		return passport.Transferred(ctx, mustTx(ctx), ownerPassport(propertyID), s.now())
	})
}

// LegalReviews are the reviews of a property that the owner asked for.
func (s *Service) LegalReviews(ctx context.Context, subj authz.Subject, property ids.ID) ([]passport.Review, error) {
	h, err := s.passportHolder(ctx, subj, property, false)
	if err != nil {
		return nil, err
	}
	return passport.Reviews(ctx, s.dbq(ctx), h.Property)
}

// RequestLegalReview asks the platform to look at the owner's documents.
func (s *Service) RequestLegalReview(ctx context.Context, subj authz.Subject, property ids.ID, in passport.ReviewInput) (passport.Review, error) {
	var out passport.Review
	err := s.InTx(ctx, func(ctx context.Context) error {
		h, err := s.passportHolder(ctx, subj, property, true)
		if err != nil {
			return err
		}
		if out, err = passport.RequestReview(ctx, mustTx(ctx), h, in, s.now()); err != nil {
			return err
		}
		return s.record(ctx, "passport.legal_review_requested", "property", property, map[string]any{"review_id": out.ID, "documents": len(in.Evidence)}, nil)
	})
	return out.ForHolder(), err
}

// PropertyCases are the platform's cases that the owner was told about.
func (s *Service) PropertyCases(ctx context.Context, subj authz.Subject, property ids.ID) ([]passport.HolderCase, error) {
	h, err := s.passportHolder(ctx, subj, property, false)
	if err != nil {
		return nil, err
	}
	return passport.HolderCases(ctx, s.dbq(ctx), h.Property)
}

// AnswerPropertyCase gives the owner's side of a case, or appeals it.
func (s *Service) AnswerPropertyCase(ctx context.Context, subj authz.Subject, property, id ids.ID, in passport.CaseAnswer) (passport.HolderCase, error) {
	var out passport.HolderCase
	err := s.InTx(ctx, func(ctx context.Context) error {
		h, err := s.passportHolder(ctx, subj, property, true)
		if err != nil {
			return err
		}
		if out, err = passport.AnswerCase(ctx, mustTx(ctx), h, id, in, s.now()); err != nil {
			return err
		}
		return s.record(ctx, "passport.case_answered", "property", property, map[string]any{"case_id": id, "state": out.State}, nil)
	})
	return out, err
}
