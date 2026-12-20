package usecases

import (
	"context"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/repositories/db"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func init() {
	produces("owner.supply_rfq.changed.v1", "supply_rfq", "Property tender proposed, approved or observed without disclosing bids.", "Vendor & Artisan", ProjectChange{})
}

type OwnerRFQInput struct {
	Replacement   *domainkit.SupplyReplacement `json:"replacement,omitempty"`
	Property      ids.ID                       `json:"property_id"`
	SourceVersion int64                        `json:"source_version"`
	Region        string                       `json:"region"`
	Ceiling       int64                        `json:"budget_minor"`
	Deadline      time.Time                    `json:"deadline"`
	Sellers       []ids.ID                     `json:"invite"`
	Lines         []domainkit.SupplyRFQLine    `json:"lines"`
}
type OwnerRFQ struct {
	Grant     domainkit.SupplyRFQ        `json:"grant"`
	State     string                     `json:"state"`
	Version   int64                      `json:"version"`
	Supplier  *domainkit.SupplyRFQStatus `json:"supplier,omitempty"`
	Observed  *time.Time                 `json:"observed_at,omitempty"`
	authority ids.ID
}
type RFQApproval struct {
	Version int64  `json:"version"`
	Digest  string `json:"digest"`
}

func (s *Service) loadRFQ(ctx context.Context, id, owner ids.ID, lock bool) (OwnerRFQ, error) {
	var q OwnerRFQ
	sql := "SELECT grant_data,state,version,supplier_status,observed_at,authority_id FROM owner_supply_rfqs WHERE id=$1 AND principal_id=$2"
	if lock {
		sql += " FOR UPDATE"
	}
	e := s.dbq(ctx).QueryRow(ctx, sql, id, owner).Scan(&q.Grant, &q.State, &q.Version, &q.Supplier, &q.Observed, &q.authority)
	if isNoRows(e) {
		return q, notFound("supply_rfq")
	}
	return q, e
}
func (s *Service) saveRFQ(ctx context.Context, q OwnerRFQ) error {
	g := q.Grant
	tx := mustTx(ctx)
	if q.Version == 1 {
		if _, e := tx.Exec(ctx, "INSERT INTO owner_supply_rfqs(id,principal_id,property_id,authority_id,grant_data,state,version) VALUES($1,$2,$3,$4,$5,'PROPOSED',1)", g.ID, *g.Owner, g.Property, q.authority, g); e != nil {
			return e
		}
	} else {
		tag, e := tx.Exec(ctx, `UPDATE owner_supply_rfqs SET approval_id=$3,grant_data=$4,state=$5,version=version+1,supplier_status=$6,observed_at=$7,
 sync_after=clock_timestamp()+interval '2 minutes',failures=0 WHERE id=$1 AND principal_id=$2 AND version=$8`, g.ID, *g.Owner, g.Approval, g, q.State, q.Supplier, q.Observed, q.Version-1)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.SupplyConflict()
		}
	}
	if e := s.record(ctx, "supply.rfq.changed", "supply_rfq", g.ID, map[string]any{"version": q.Version, "state": q.State}, nil); e != nil {
		return e
	}
	return s.publish(ctx, "owner.supply_rfq.changed.v1", "supply_rfq", g.ID, ProjectChange{g.ID, q.Version, q.State})
}
func (s *Service) rfqReplacement(ctx context.Context, g domainkit.SupplyRFQ) error {
	a := g.Replacement
	if a == nil {
		return nil
	}
	var ok bool
	if e := s.dbq(ctx).QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM property_assets WHERE id=$1 AND property_id=$2 AND version=$3 AND status='ACTIVE' FOR SHARE)", a.Asset, g.Property, a.Version).Scan(&ok); e != nil {
		return e
	}
	if !ok {
		return domainkit.SupplyConflict()
	}
	return nil
}
func (s *Service) rfqAuthority(ctx context.Context, q OwnerRFQ) error {
	g := q.Grant
	if g.Owner == nil || !g.Valid(s.now()) {
		return domainkit.SupplyConflict()
	}
	authority, version, e := s.projectAuthority(ctx, g.Property, *g.Owner)
	if e != nil {
		return e
	}
	if authority != q.authority || version != g.SourceVersion {
		return domainkit.SupplyConflict()
	}
	if e = s.rfqReplacement(ctx, g); e != nil {
		return e
	}
	ok, _, e := s.consentSatisfied(ctx, g.Property, "PROPERTY_SUPPLY", g.ID, *g.Owner)
	if e != nil {
		return e
	}
	if !ok {
		return supplyDenied()
	}
	return nil
}
func (s *Service) ProposeRFQ(ctx context.Context, subj authz.Subject, in OwnerRFQInput) (OwnerRFQ, error) {
	var q OwnerRFQ
	e := s.InTx(ctx, func(ctx context.Context) error {
		if !s.stepUpFresh(subj) {
			return supplyDenied()
		}
		if _, e := s.authorize(ctx, subj, authz.Do(authz.CapOwnershipManage), in.Property); e != nil {
			return e
		}
		actor := accountOf(subj)
		authority, version, e := s.projectAuthority(ctx, in.Property, actor)
		if e != nil {
			return e
		}
		g := domainkit.SupplyRFQ{Replacement: in.Replacement, ID: ids.New(), Owner: &actor, Property: in.Property, SourceVersion: in.SourceVersion, Ceiling: in.Ceiling, Deadline: in.Deadline.UTC().Truncate(time.Microsecond), Region: in.Region, Sellers: in.Sellers, Lines: in.Lines}
		for i := range g.Lines {
			l := &g.Lines[i]
			if !l.ID.IsZero() {
				return domainkit.SupplyConflict()
			}
			l.ID = ids.New()
			l.Due = l.Due.UTC().Truncate(time.Microsecond)
		}
		g.Digest = g.ComputeDigest()
		if !g.Valid(s.now()) || version != g.SourceVersion {
			return domainkit.SupplyConflict()
		}
		if e = s.rfqReplacement(ctx, g); e != nil {
			return e
		}
		q = OwnerRFQ{Grant: g, Version: 1, State: "PROPOSED", authority: authority}
		tx := mustTx(ctx)
		parties, e := s.q.ActivePrincipalParties(ctx, tx, g.Property)
		if e != nil {
			return e
		}
		for _, party := range parties {
			if party.AccountID == nil || *party.AccountID == actor {
				continue
			}
			_, e = s.q.InsertOwnershipConsent(ctx, tx, db.InsertOwnershipConsentParams{ID: ids.New(), PropertyID: g.Property, PartyID: party.ID, ActionType: "PROPERTY_SUPPLY", TargetType: "supply_rfq", TargetID: g.ID, RequestedByAccount: actor, ExpiresAt: s.now().Add(s.Policy.Domain.ConsentTTL), CreatedAt: s.now()})
			if e != nil {
				return e
			}
		}
		return s.saveRFQ(ctx, q)
	})
	return q, e
}
func (s *Service) ReadRFQ(ctx context.Context, subj authz.Subject, id ids.ID) (OwnerRFQ, error) {
	var q OwnerRFQ
	e := s.InTx(ctx, func(ctx context.Context) error {
		actor := accountOf(subj)
		e := s.dbq(ctx).QueryRow(ctx, `SELECT r.grant_data,r.state,r.version FROM owner_supply_rfqs r JOIN ownership_consents c
 ON c.property_id=r.property_id AND c.target_id=r.id AND c.requested_by_account=r.principal_id
 JOIN ownership_parties op ON op.id=c.party_id AND op.account_id=$2 AND op.status='ACTIVE'
 WHERE r.id=$1 AND r.state='PROPOSED' AND c.action_type='PROPERTY_SUPPLY' AND c.target_type='supply_rfq' AND c.decision='PENDING' AND c.expires_at>$3`, id, actor, s.now()).Scan(&q.Grant, &q.State, &q.Version)
		if !isNoRows(e) {
			return e
		}
		q, e = s.loadRFQ(ctx, id, actor, false)
		if e != nil {
			return e
		}
		_, e = s.authorize(ctx, subj, authz.Do(authz.CapOwnershipManage), q.Grant.Property)
		return e
	})
	return q, e
}
func (s *Service) ApproveRFQ(ctx context.Context, subj authz.Subject, id ids.ID, in RFQApproval) (OwnerRFQ, error) {
	var q OwnerRFQ
	e := s.InTx(ctx, func(ctx context.Context) error {
		if !s.stepUpFresh(subj) {
			return supplyDenied()
		}
		var err error
		q, err = s.loadRFQ(ctx, id, accountOf(subj), true)
		if err != nil {
			return err
		}
		if _, err = s.authorize(ctx, subj, authz.Do(authz.CapOwnershipManage), q.Grant.Property); err != nil {
			return err
		}
		if q.State != "PROPOSED" || q.Version != in.Version || q.Grant.Digest != in.Digest {
			return domainkit.SupplyConflict()
		}
		if err = s.rfqAuthority(ctx, q); err != nil {
			return err
		}
		q.Version, q.State, q.Grant.Approval = q.Version+1, "APPROVED", ids.New()
		return s.saveRFQ(ctx, q)
	})
	return q, e
}
func (s *Service) RFQGrant(ctx context.Context, subj authz.Subject, id ids.ID) (domainkit.SupplyRFQ, error) {
	var q OwnerRFQ
	if subj.Kind != authz.KindService || subj.Service != platform.ArtisanService {
		return q.Grant, supplyDenied()
	}
	e := s.InTx(ctx, func(ctx context.Context) error {
		var owner ids.ID
		err := mustTx(ctx).QueryRow(ctx, "SELECT principal_id FROM owner_supply_rfqs WHERE id=$1 AND approval_id IS NOT NULL", id).Scan(&owner)
		if isNoRows(err) {
			return notFound("supply_rfq")
		}
		if err != nil {
			return err
		}
		q, err = s.loadRFQ(ctx, id, owner, false)
		if err != nil {
			return err
		}
		return s.rfqAuthority(ctx, q)
	})
	return q.Grant, e
}
func (s *Service) FetchRFQ(ctx context.Context, subj authz.Subject, id ids.ID, in SupplyRefresh) (*domainkit.SupplyRFQStatus, error) {
	var q OwnerRFQ
	e := s.InTx(ctx, func(ctx context.Context) error {
		if !s.stepUpFresh(subj) {
			return supplyDenied()
		}
		var err error
		q, err = s.loadRFQ(ctx, id, accountOf(subj), false)
		if err != nil {
			return err
		}
		if _, err = s.authorize(ctx, subj, authz.Do(authz.CapOwnershipManage), q.Grant.Property); err != nil {
			return err
		}
		if q.State == "PROPOSED" || q.Version != in.Version {
			return domainkit.SupplyConflict()
		}
		return s.rfqAuthority(ctx, q)
	})
	if e != nil {
		return nil, e
	}
	return domainkit.FetchSupplyRFQ(ctx, s.Suppliers, q.Grant, q.State == "APPROVED", q.Supplier)
}
func (s *Service) ObserveRFQ(ctx context.Context, subj authz.Subject, id ids.ID, in SupplyRefresh, status *domainkit.SupplyRFQStatus) (OwnerRFQ, error) {
	var q OwnerRFQ
	e := s.InTx(ctx, func(ctx context.Context) error {
		if !s.stepUpFresh(subj) {
			return supplyDenied()
		}
		var err error
		q, err = s.loadRFQ(ctx, id, accountOf(subj), true)
		if err != nil {
			return err
		}
		if _, err = s.authorize(ctx, subj, authz.Do(authz.CapOwnershipManage), q.Grant.Property); err != nil {
			return err
		}
		if q.State == "PROPOSED" || q.Version != in.Version || status == nil || status.Request != id || status.Digest != q.Grant.Digest {
			return domainkit.SupplyConflict()
		}
		if err = s.rfqAuthority(ctx, q); err != nil {
			return err
		}
		now := s.now()
		q.State, q.Version, q.Supplier, q.Observed = "PUBLISHED", q.Version+1, status, &now
		return s.saveRFQ(ctx, q)
	})
	return q, e
}
func (s *Service) checkRFQAward(ctx context.Context, rec domainkit.SupplyRecord) error {
	o := rec.Order
	if o.Terms.RFQ == nil || !(o.State == "PENDING" || o.State == "AUTHORIZED" && o.Provider == nil) {
		return nil
	}
	q, e := s.loadRFQ(ctx, o.Terms.RFQ.Request, rec.Principal, true)
	if e != nil {
		return e
	}
	if q.State != "PUBLISHED" || q.Observed == nil || q.Observed.Add(10*time.Minute).Before(s.now()) {
		return domainkit.SupplyConflict()
	}
	if e = s.rfqAuthority(ctx, q); e != nil {
		return e
	}
	return q.Grant.CheckApprovedOffer(ctx, mustTx(ctx), rec.Principal, q.Supplier, o, s.now())
}

func (s *Service) recoverRFQ(ctx context.Context, limit int) error {
	if s.Suppliers == nil || limit <= 0 {
		return nil
	}
	rows, e := s.Pool.Query(ctx, `UPDATE owner_supply_rfqs SET sync_after=clock_timestamp()+interval '2 minutes' WHERE id IN(
 SELECT id FROM owner_supply_rfqs WHERE state='APPROVED' AND sync_after<=clock_timestamp()
 AND (grant_data->>'deadline')::timestamptz>$2 ORDER BY sync_after,id LIMIT $1 FOR UPDATE SKIP LOCKED)
 RETURNING grant_data,version`, min(limit, 8), s.now())
	if e != nil {
		return e
	}
	items, e := pgx.CollectRows(rows, func(row pgx.CollectableRow) (OwnerRFQ, error) {
		var q OwnerRFQ
		err := row.Scan(&q.Grant, &q.Version)
		return q, err
	})
	if e != nil {
		return e
	}
	for _, item := range items {
		g := item.Grant
		req, cancel := context.WithTimeout(ctx, 8*time.Second)
		status, err := domainkit.FetchSupplyRFQ(req, s.Suppliers, g, true, nil)
		cancel()
		if err != nil {
			if _, e = s.Pool.Exec(ctx, "UPDATE owner_supply_rfqs SET failures=failures+1,sync_after=clock_timestamp()+interval '2 minutes'*least(failures+1,30) WHERE id=$1 AND version=$2", g.ID, item.Version); e != nil {
				return e
			}
			continue
		}
		e = s.InTx(ctx, func(ctx context.Context) error {
			current, e := s.loadRFQ(ctx, g.ID, *g.Owner, true)
			if e != nil || current.State != "APPROVED" || current.Version != item.Version || current.Grant.Digest != g.Digest {
				return e
			}
			now := s.now()
			current.State, current.Version, current.Supplier, current.Observed = "PUBLISHED", current.Version+1, status, &now
			return s.saveRFQ(ctx, current)
		})
		if e != nil {
			return e
		}
	}
	return nil
}
