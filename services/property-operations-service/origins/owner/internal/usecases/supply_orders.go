package usecases

import (
	"context"
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"net/url"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/repositories/db"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func init() {
	produces("owner.supply_order.changed.v1", "supply_order", "Approved supply terms, source decision or supplier status changed.", "Property Manager", ProjectChange{})
}

type SupplyRefresh struct {
	Version int64 `json:"version" v:"required,min=1"`
}

func (s *Service) saveSupply(ctx context.Context, o domainkit.SupplyRecord, actor ids.ID) error {
	if e := o.Write(ctx, mustTx(ctx), actor); e != nil {
		return e
	}
	v := o.Order
	if e := s.record(ctx, "supply.order.changed", "supply_order", v.ID, map[string]any{"version": v.Version, "state": v.State}, nil); e != nil {
		return e
	}
	return s.publish(ctx, "owner.supply_order.changed.v1", "supply_order", v.ID, ProjectChange{v.ID, v.Version, v.State})
}
func (s *Service) supplyAuthority(ctx context.Context, rec domainkit.SupplyRecord, consent bool) error {
	o := rec.Order
	authority, version, e := s.projectAuthority(ctx, o.Property, rec.Principal)
	if e != nil {
		return e
	}
	if authority != rec.Authority || o.Direct && version != o.Terms.SourceVersion {
		return domainkit.SupplyConflict()
	}
	if unit := o.Terms.UnitID; unit != nil {
		var ok bool
		if e = mustTx(ctx).QueryRow(ctx, "SELECT EXISTS(SELECT FROM property_units WHERE id=$1 AND property_id=$2 AND status='ACTIVE' FOR SHARE)", *unit, o.Property).Scan(&ok); e != nil {
			return e
		}
		if !ok {
			return supplyDenied()
		}
	}
	if e := s.checkRFQAward(ctx, rec); e != nil {
		return e
	}
	if o.Terms.ProjectHire != nil && !o.ResidualProjectHire() {
		if e := s.checkProjectHire(ctx, rec); e != nil {
			return e
		}
	}
	if consent && o.Direct {
		ok, _, e := s.consentSatisfied(ctx, o.Property, "PROPERTY_SUPPLY", o.ID, rec.Principal)
		if e != nil {
			return e
		}
		if !ok {
			return supplyDenied()
		}
	}
	return nil
}
func (s *Service) checkProjectHire(ctx context.Context, rec domainkit.SupplyRecord) error {
	o, tx := rec.Order, mustTx(ctx)
	if err := o.CheckProjectHireSlot(ctx, tx, rec.Principal); err != nil {
		return err
	}
	var g domainkit.ProjectGrant
	var p domainkit.ProjectSchedule
	e := tx.QueryRow(ctx, `SELECT a.grant_data,a.schedule FROM owner_project_authorizations a
 JOIN owner_project_commitments c ON c.grant_id=a.id AND c.digest=a.grant_data->>'digest' AND c.amount_minor=(a.grant_data->>'budget_minor')::bigint
 WHERE a.id=$1 AND a.authority_id=$2 AND a.owner_id=$3 AND a.authority_version=$4 AND a.schedule IS NOT NULL AND a.handover IS NULL FOR SHARE OF a,c`,
		o.Terms.ProjectHire.Grant, rec.Authority, rec.Principal, o.Terms.SourceVersion).Scan(&g, &p)
	if isNoRows(e) {
		return domainkit.SupplyConflict()
	}
	if e != nil {
		return e
	}
	if _, ok := p.MatchHire(platform.DomainIndividualOwner, o.Property, o.Terms, s.now()); !ok || !g.Valid(s.now()) || p.Grant.Digest != g.Digest {
		return domainkit.SupplyConflict()
	}
	if e = s.checkProjectDesign(ctx, rec.Principal, g); e != nil {
		return e
	}
	ok, _, e := s.consentSatisfied(ctx, o.Property, "PROJECT_SUPPLY", g.ID, rec.Principal)
	if e != nil {
		return e
	}
	if !ok {
		return supplyDenied()
	}
	return nil
}

func (s *Service) ProposeSupply(ctx context.Context, subj authz.Subject, in domainkit.SupplyInput) (domainkit.SupplyOrder, error) {
	var rec domainkit.SupplyRecord
	e := s.InTx(ctx, func(ctx context.Context) error {
		if !s.stepUpFresh(subj) || !in.Valid(s.now()) || in.Terms.WholesaleBook != nil {
			return domainkit.SupplyConflict()
		}
		if _, e := s.authorize(ctx, subj, authz.Do(authz.CapOwnershipManage), in.Property); e != nil {
			return e
		}
		owner := accountOf(subj)
		authority, _, e := s.projectAuthority(ctx, in.Property, owner)
		if e != nil {
			return e
		}
		rec = domainkit.ProposeSupply(owner, authority, owner, in, nil, nil)
		if e = s.supplyAuthority(ctx, rec, false); e != nil {
			return e
		}
		tx := mustTx(ctx)
		parties, e := s.q.ActivePrincipalParties(ctx, tx, in.Property)
		if e != nil {
			return e
		}
		for _, p := range parties {
			if p.AccountID == nil || *p.AccountID == owner {
				continue
			}
			_, e = s.q.InsertOwnershipConsent(ctx, tx, db.InsertOwnershipConsentParams{ID: ids.New(), PropertyID: in.Property, PartyID: p.ID, ActionType: "PROPERTY_SUPPLY", TargetType: "supply_order", TargetID: rec.Order.ID, RequestedByAccount: owner, ExpiresAt: s.now().Add(s.Policy.Domain.ConsentTTL), CreatedAt: s.now()})
			if e != nil {
				return e
			}
		}
		return s.saveSupply(ctx, rec, owner)
	})
	return rec.Order, e
}

func (s *Service) withSupply(ctx context.Context, subj authz.Subject, id ids.ID, write bool, fn func(context.Context, *domainkit.SupplyRecord) error) (domainkit.SupplyOrder, error) {
	var rec domainkit.SupplyRecord
	e := s.InTx(ctx, func(ctx context.Context) error {
		var e error
		rec, e = domainkit.LoadSupply(ctx, mustTx(ctx), accountOf(subj), id, write)
		if e != nil {
			return e
		}
		if _, e = s.authorize(ctx, subj, authz.Do(authz.CapOwnershipManage), rec.Order.Property); e != nil {
			return e
		}
		if fn == nil {
			return nil
		}
		if !s.stepUpFresh(subj) {
			return supplyDenied()
		}
		if e = fn(ctx, &rec); e != nil {
			return e
		}
		if write {
			return s.saveSupply(ctx, rec, accountOf(subj))
		}
		return nil
	})
	return rec.Order, e
}
func (s *Service) ReadSupply(ctx context.Context, subj authz.Subject, id ids.ID) (domainkit.SupplyOrder, error) {
	// A consent invitation permits inspection of this one pending order.
	// It confers no provider history, account-level authority or command role.
	var o domainkit.SupplyOrder
	e := s.dbq(ctx).QueryRow(ctx, `SELECT s.projection FROM property_supply_orders s
 JOIN ownership_consents c ON c.target_id=s.id AND c.property_id=s.property_id AND c.requested_by_account=s.principal_id
 JOIN ownership_parties op ON op.id=c.party_id AND op.status='ACTIVE' AND op.account_id=$2
 WHERE s.id=$1 AND s.state='PENDING' AND c.action_type='PROPERTY_SUPPLY' AND c.target_type='supply_order'
 AND c.decision='PENDING' AND c.expires_at>$3`, id, accountOf(subj), s.now()).Scan(&o)
	if isNoRows(e) {
		return s.withSupply(ctx, subj, id, false, nil)
	}
	return o, e
}
func (s *Service) ReviewSupply(ctx context.Context, subj authz.Subject, id ids.ID, in domainkit.SupplyReview) (domainkit.SupplyOrder, error) {
	return s.withSupply(ctx, subj, id, true, func(ctx context.Context, rec *domainkit.SupplyRecord) error {
		if e := s.supplyAuthority(ctx, *rec, true); e != nil {
			return e
		}
		return rec.Review(in, ids.New(), s.now())
	})
}
func (s *Service) FetchSupply(ctx context.Context, subj authz.Subject, id ids.ID, in SupplyRefresh) (domainkit.SupplyObservation, error) {
	o, e := s.withSupply(ctx, subj, id, false, func(ctx context.Context, rec *domainkit.SupplyRecord) error {
		if rec.Order.State == "PENDING" || rec.Order.Version != in.Version {
			return domainkit.SupplyConflict()
		}
		return nil
	})
	if e != nil {
		return domainkit.SupplyObservation{}, e
	}
	var result domainkit.SupplyObservation
	result.Provider, e = domainkit.ReconcileSupply(ctx, s.Suppliers, domainkit.ManagedDispatch{Source: "OWNER", Command: id}, o)
	if e == nil && o.Payment != nil {
		rec, err := s.supplyPayer(ctx, subj, id, true)
		if err != nil {
			return result, err
		}
		if rec.Order.Version != in.Version {
			return result, domainkit.SupplyConflict()
		}
		payment, err := rec.ReconcileSupplyPayment(withAccountActor(ctx, accountOf(subj)), s.SupplyPayments, platform.DomainIndividualOwner, s.SupplyEntity)
		if err != nil {
			return result, err
		}
		result.Payment = &payment
	}
	return result, e
}
func (s *Service) ObserveSupply(ctx context.Context, subj authz.Subject, id ids.ID, in SupplyRefresh, p domainkit.SupplyObservation) (domainkit.SupplyOrder, error) {
	return s.withSupply(ctx, subj, id, true, func(ctx context.Context, rec *domainkit.SupplyRecord) error {
		if p.Payment != nil {
			rec.Order.Payment = p.Payment
		}
		return rec.Observe(p.Provider, in.Version, s.now())
	})
}
func (s *Service) ListSupply(ctx context.Context, subj authz.Subject, property, cursor ids.ID) ([]domainkit.SupplyOrder, error) {
	var out []domainkit.SupplyOrder
	e := s.InTx(ctx, func(ctx context.Context) error {
		if _, e := s.authorize(ctx, subj, authz.Do(authz.CapOwnershipManage), property); e != nil {
			return e
		}
		var e error
		out, e = domainkit.ListSupply(ctx, mustTx(ctx), accountOf(subj), property, cursor)
		return e
	})
	return out, e
}
func (s *Service) SupplyCatalogue(ctx context.Context, subj authz.Subject, property ids.ID, kind string, q url.Values) (json.RawMessage, error) {
	if _, e := s.authorize(ctx, subj, authz.Do(authz.CapOwnershipManage), property); e != nil {
		return nil, e
	}
	if kind == "wholesale" {
		return nil, supplyDenied()
	}
	q.Del("property_id")
	q.Del("kind")
	return domainkit.SupplyCatalogue(ctx, s.Suppliers, kind, q)
}
