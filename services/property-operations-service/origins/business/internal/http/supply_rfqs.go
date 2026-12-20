package businesshttp

import (
	"context"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/workforce"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

type CorporateRFQ struct {
	Grant    domainkit.SupplyRFQ        `json:"grant"`
	State    string                     `json:"state"`
	Version  int64                      `json:"version"`
	Supplier *domainkit.SupplyRFQStatus `json:"supplier,omitempty"`
	Observed *time.Time                 `json:"observed_at,omitempty"`
}
type RFQApproval struct {
	Version  int64  `json:"version"`
	Digest   string `json:"digest"`
	Approval ids.ID `json:"approval_id"`
}

func rfqReplacement(ctx context.Context, tx pgx.Tx, g domainkit.SupplyRFQ) error {
	a := g.Replacement
	if a == nil {
		return nil
	}
	var ok bool
	if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM inventory_nodes n WHERE n.organisation_id=$1 AND n.id=$2 AND n.version=$3 AND n.kind='ASSET' AND n.state='ACTIVE' AND business_graph_property($1,n.id)=$4 FOR SHARE OF n)`, g.Organisation, a.Asset, a.Version, g.Property).Scan(&ok); e != nil {
		return e
	}
	if !ok {
		return domainkit.SupplyConflict()
	}
	return nil
}
func (h *Handler) rfqScope(ctx context.Context, tx pgx.Tx, t tenant, g domainkit.SupplyRFQ, checkBudget bool) error {
	deadline := g.Deadline
	for _, l := range g.Lines {
		if l.Due.After(deadline) {
			deadline = l.Due
		}
	}
	if e := rfqReplacement(ctx, tx, g); e != nil {
		return e
	}
	return h.supplyScope(ctx, tx, t, domainkit.SupplyRecord{Line: &g.Line, Order: domainkit.SupplyOrder{Direct: true, Property: g.Property, Budget: &g.Budget, Terms: domainkit.ManagedTerms{SourceVersion: g.SourceVersion, Currency: "NGN", Deadline: deadline, Amount: g.Ceiling}}}, checkBudget)
}
func loadRFQ(ctx context.Context, tx pgx.Tx, org, id ids.ID, lock bool) (CorporateRFQ, error) {
	var q CorporateRFQ
	sql := "SELECT grant_data,state,version,supplier_status,observed_at FROM business_supply_rfqs WHERE id=$1 AND organisation_id=$2"
	if lock {
		sql += " FOR UPDATE"
	}
	e := tx.QueryRow(ctx, sql, id, org).Scan(&q.Grant, &q.State, &q.Version, &q.Supplier, &q.Observed)
	if e == pgx.ErrNoRows {
		return q, managedDenied()
	}
	return q, e
}
func (h *Handler) saveRFQ(ctx context.Context, tx pgx.Tx, t tenant, q CorporateRFQ, from string) error {
	g := q.Grant
	var e error
	if q.Version == 1 {
		_, e = tx.Exec(ctx, `INSERT INTO business_supply_rfqs(id,organisation_id,property_id,budget_id,line_no,created_by,grant_data,state,version) VALUES($1,$2,$3,$4,$5,$6,$7,$8,1)`, g.ID, t.Organisation, g.Property, g.Budget, g.Line, t.Account, g, q.State)
	} else {
		tag, err := tx.Exec(ctx, `UPDATE business_supply_rfqs SET grant_data=$3,approval_id=$4,state=$5,version=version+1,supplier_status=$6,observed_at=$7,
 sync_after=clock_timestamp()+interval '2 minutes',sync_failures=0 WHERE id=$1 AND organisation_id=$2 AND version=$8`, g.ID, t.Organisation, g, g.Approval, q.State, q.Supplier, q.Observed, q.Version-1)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.SupplyConflict()
		}
	}
	if e != nil {
		return e
	}
	return h.opsCommit(ctx, tx, t, g.Property, g.ID, "supply_rfq", "DECISION", from, q.State, "finance.supply_rfq.changed.v1", q.Version, map[string]any{"digest": g.Digest})
}

func (h *Handler) proposeRFQ(w http.ResponseWriter, r *http.Request) {
	var in domainkit.SupplyRFQ
	if !decode(w, r, &in) {
		return
	}
	h.financeCommand(w, r, "supply-rfq", "finance:write", true, in, func(ctx context.Context, tx pgx.Tx, t tenant, _ workforce.Target) (int, any, error) {
		if _, _, e := h.authorize(ctx, tx, "maintenance:write", "PROPERTY", in.Property, true); e != nil {
			return 0, nil, e
		}
		if in.Owner != nil || !in.ID.IsZero() || !in.Approval.IsZero() || !in.Organisation.IsZero() || in.Digest != "" {
			return 0, nil, domainkit.SupplyConflict()
		}
		g := in
		g.ID, g.Organisation = ids.New(), t.Organisation
		g.Deadline = g.Deadline.UTC().Truncate(time.Microsecond)
		for n := range g.Lines {
			l := &g.Lines[n]
			if !l.ID.IsZero() {
				return 0, nil, domainkit.SupplyConflict()
			}
			l.ID = ids.New()
			l.Due = l.Due.UTC().Truncate(time.Microsecond)
		}
		g.Digest = g.ComputeDigest()
		if !g.Valid(h.Auth.Service.Now()) {
			return 0, nil, domainkit.SupplyConflict()
		}
		if e := h.rfqScope(ctx, tx, t, g, true); e != nil {
			return 0, nil, e
		}
		q := CorporateRFQ{Grant: g, Version: 1, State: "PROPOSED"}
		return 201, q, h.saveRFQ(ctx, tx, t, q, "")
	})
}
func (h *Handler) approveRFQ(w http.ResponseWriter, r *http.Request) {
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var in RFQApproval
	if !decode(w, r, &in) {
		return
	}
	h.financeCommand(w, r, "supply-rfq-approve:"+id.String(), "finance:approve", true, in, func(ctx context.Context, tx pgx.Tx, t tenant, target workforce.Target) (int, any, error) {
		q, e := loadRFQ(ctx, tx, t.Organisation, id, true)
		if e != nil {
			return 0, nil, e
		}
		g := q.Grant
		if _, _, e = h.authorize(ctx, tx, "maintenance:write", "PROPERTY", g.Property, true); e != nil {
			return 0, nil, e
		}
		if q.State != "PROPOSED" || q.Version != in.Version || g.Digest != in.Digest || !g.Valid(h.Auth.Service.Now()) {
			return 0, nil, domainkit.SupplyConflict()
		}
		if e = h.rfqScope(ctx, tx, t, g, true); e != nil {
			return 0, nil, e
		}
		op := map[string]any{"supply_rfq_id": id, "digest": in.Digest, "decision": "PUBLISH", "version": in.Version}
		if e = h.requireCommercialApproval(ctx, tx, t, "COMMERCIAL_EXPENSE_APPROVAL", target.Scope, in.Approval, op, "", &g.Ceiling, "NGN"); e != nil {
			return 0, nil, e
		}
		q.State, q.Version, q.Grant.Approval = "APPROVED", q.Version+1, in.Approval
		return 200, q, h.saveRFQ(ctx, tx, t, q, "PROPOSED")
	})
}
func (h *Handler) authorizedRFQ(ctx context.Context, id ids.ID, write bool) (CorporateRFQ, error) {
	var q CorporateRFQ
	e := database.WithTx(ctx, h.Auth.Service.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		cap, scope := "finance:read", "maintenance:read"
		if write {
			cap, scope = "finance:write", "maintenance:write"
		}
		t, _, e := h.authorize(ctx, tx, cap, "COMPANY", ids.Nil, write)
		if e != nil {
			return e
		}
		q, e = loadRFQ(ctx, tx, t.Organisation, id, false)
		if e != nil {
			return e
		}
		if _, _, e = h.authorize(ctx, tx, scope, "PROPERTY", q.Grant.Property, write); e != nil {
			return e
		}
		if write {
			return h.rfqScope(ctx, tx, t, q.Grant, false)
		}
		return nil
	})
	return q, e
}
func (h *Handler) getRFQ(w http.ResponseWriter, r *http.Request) {
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	q, e := h.authorizedRFQ(r.Context(), id, false)
	w.Header().Set("Cache-Control", "private, no-store")
	reply(w, r, 200, q, e)
}
func (h *Handler) reconcileRFQ(w http.ResponseWriter, r *http.Request) {
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var in BusinessSupplyRefresh
	if !decode(w, r, &in) {
		return
	}
	q, e := h.authorizedRFQ(r.Context(), id, true)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	g := q.Grant
	if q.State == "PROPOSED" || q.Version != in.Version || h.Suppliers == nil {
		reply(w, r, 0, nil, domainkit.SupplyConflict())
		return
	}
	v, e := h.fetchRFQ(r.Context(), q)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	h.financeCommand(w, r, "supply-rfq-refresh:"+id.String(), "finance:write", true, in, func(ctx context.Context, tx pgx.Tx, t tenant, _ workforce.Target) (int, any, error) {
		if t.Organisation != g.Organisation {
			return 0, nil, managedDenied()
		}
		if _, _, e := h.authorize(ctx, tx, "maintenance:write", "PROPERTY", g.Property, true); e != nil {
			return 0, nil, e
		}
		from := q.State
		now := h.Auth.Service.Now()
		q.Supplier, q.Observed, q.State, q.Version = v, &now, "PUBLISHED", q.Version+1
		return 200, q, h.saveRFQ(ctx, tx, t, q, from)
	})
}
func (h *Handler) internalRFQ(w http.ResponseWriter, r *http.Request) {
	p, e := partnerCaller(r)
	if e != nil || p.Service != platform.ArtisanService {
		reply(w, r, 0, nil, managedDenied())
		return
	}
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var g domainkit.SupplyRFQ
	org := p.Delegation.OrganizationID
	e = withServiceTx(r.Context(), h, func(ctx context.Context, tx pgx.Tx) error {
		q, e := loadRFQ(ctx, tx, org, id, false)
		if e != nil {
			return e
		}
		if (q.State != "APPROVED" && q.State != "PUBLISHED") || q.Grant.Approval.ValidateV7() != nil || !q.Grant.Valid(h.Auth.Service.Now()) {
			return managedDenied()
		}
		g = q.Grant
		t := tenant{Organisation: org}
		if e = tx.QueryRow(ctx, "SELECT state FROM organisations WHERE id=$1 FOR SHARE", org).Scan(&t.State); e != nil {
			return e
		}
		return h.rfqScope(ctx, tx, t, g, q.State == "APPROVED")
	})
	w.Header().Set("Cache-Control", "private, no-store")
	reply(w, r, 200, g, e)
}

// A tender approval publishes purchasing limits. It creates no expenditure.
// Each supplier order consumes the budget only through the usual independently
// approved property order, serialized on the source tender and budget line.
func (h *Handler) checkRFQAward(ctx context.Context, tx pgx.Tx, t tenant, o domainkit.SupplyOrder, line int) error {
	ref := o.Terms.RFQ
	q, e := loadRFQ(ctx, tx, t.Organisation, ref.Request, true)
	if e != nil {
		return e
	}
	g := q.Grant
	now := h.Auth.Service.Now()
	if q.State != "PUBLISHED" || q.Supplier == nil || q.Observed == nil || q.Observed.Add(10*time.Minute).Before(now) ||
		(q.Supplier.State != "OPEN" && q.Supplier.State != "PARTIALLY_AWARDED") || q.Supplier.Version != ref.Version ||
		g.Budget != *o.Budget || g.Line != line || g.Property != o.Property || g.SourceVersion != o.Terms.SourceVersion || !g.Valid(now) {
		return domainkit.SupplyConflict()
	}
	if e = rfqReplacement(ctx, tx, g); e != nil {
		return e
	}
	return g.CheckApprovedOffer(ctx, tx, t.Organisation, q.Supplier, o, now)
}
func (h *Handler) fetchRFQ(ctx context.Context, q CorporateRFQ) (*domainkit.SupplyRFQStatus, error) {
	return domainkit.FetchSupplyRFQ(ctx, h.Suppliers, q.Grant, q.State == "APPROVED", q.Supplier)
}
