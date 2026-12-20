package businesshttp

import (
	"context"
	"net/http"
	"net/url"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/workforce"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

type BusinessSupplyRequest struct {
	Property ids.ID                 `json:"property_id"`
	Budget   ids.ID                 `json:"budget_id"`
	Line     int                    `json:"budget_line_no"`
	Action   string                 `json:"action"`
	Terms    domainkit.ManagedTerms `json:"terms"`
}
type BusinessSupplyReview struct {
	Usage    int64  `json:"usage_minutes,omitempty"`
	Version  int64  `json:"version"`
	Digest   string `json:"digest"`
	Approval ids.ID `json:"approval_id,omitempty"`
	Action   string `json:"action"`
	Reason   string `json:"reason,omitempty"`
}
type BusinessSupplyRefresh struct {
	Version int64 `json:"version"`
}

func (h *Handler) supplyScope(ctx context.Context, tx pgx.Tx, t tenant, rec domainkit.SupplyRecord, commit bool) error {
	o := rec.Order
	if e := h.commercialGate(ctx, tx, t, o.Property); e != nil {
		return e
	}
	if !o.Direct {
		return nil
	}
	if o.Budget == nil || rec.Line == nil {
		return domainkit.SupplyConflict()
	}
	var ok bool
	e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM budgets b JOIN cost_centres c ON c.id=b.cost_centre_id
 JOIN budget_lines l ON l.budget_id=b.id JOIN fiscal_periods f ON f.id=b.fiscal_period_id
 JOIN inventory_nodes n ON n.id=c.property_id
 WHERE b.organisation_id=$1 AND b.id=$2 AND b.state='ACTIVE' AND l.line_no=$3 AND c.property_id=$4 AND c.state='ACTIVE'
 AND n.state='ACTIVE' AND n.version=$5 AND n.currency=$6 AND b.currency=$6
 AND l.category IN ('CAPEX','MAINTENANCE','PROFESSIONAL_SERVICES','HOUSEKEEPING','OPERATIONS')
 AND f.state='OPEN' AND f.starts_on<=$7::timestamptz::date AND f.ends_on>=$8::timestamptz::date
 AND EXISTS(SELECT FROM verification_links v WHERE v.organisation_id=$1 AND v.purpose='KYB'
 AND v.provider_status='VERIFIED' AND (v.expires_at IS NULL OR v.expires_at>$7) FOR SHARE OF v)
 FOR SHARE OF b,c,f,n)`, t.Organisation, *o.Budget, *rec.Line, o.Property, o.Terms.SourceVersion, o.Terms.Currency, h.Auth.Service.Now(), o.Terms.Deadline).Scan(&ok)
	if e != nil {
		return e
	}
	if !ok {
		return domainkit.SupplyConflict()
	}
	if unit := o.Terms.UnitID; unit != nil {
		e = tx.QueryRow(ctx, `WITH RECURSIVE parents(id) AS (
 SELECT id FROM inventory_nodes WHERE id=$1 AND organisation_id=$2 AND kind='UNIT' AND state='ACTIVE'
 UNION SELECT e.parent_id FROM inventory_edges e JOIN parents p ON p.id=e.child_id WHERE e.organisation_id=$2 AND e.relation='CONTAINS')
 SELECT EXISTS(SELECT FROM parents WHERE id=$3)`, *unit, t.Organisation, o.Property).Scan(&ok)
		if e != nil {
			return e
		}
		if !ok {
			return managedDenied()
		}
	}
	if o.Terms.RFQ != nil && (commit || o.Provider == nil && o.State == "AUTHORIZED") {
		if e := h.checkRFQAward(ctx, tx, t, o, *rec.Line); e != nil {
			return e
		}
	}
	if r := o.Terms.ProjectHire; r != nil {
		if o.ResidualProjectHire() {
			return nil
		}
		if e := o.CheckProjectHireSlot(ctx, tx, t.Organisation); e != nil {
			return e
		}
		p, e := projectLookup(ctx, tx, r.Grant, t.Organisation, false)
		if e != nil {
			return e
		}
		if p.Receipt != nil || p.Schedule == nil || p.Budget != *o.Budget || p.Line != *rec.Line || p.Schedule.Grant.Digest != p.Grant.Digest {
			return domainkit.SupplyConflict()
		}
		if _, ok := p.Schedule.MatchHire(platform.DomainBusinessOperations, o.Property, o.Terms, h.Auth.Service.Now()); !ok {
			return domainkit.SupplyConflict()
		}
		// The project already reserves every approved BOQ line. Require the
		// original unspent authority instead of adding a second commitment.
		return h.checkApprovedProject(ctx, tx, t, p)
	}
	if commit {
		ceiling, _, used, e := budgetUsage(ctx, tx, t.Organisation, *o.Budget, *rec.Line)
		if e != nil {
			return e
		}
		if o.Terms.Amount > ceiling-used {
			return apperrors.Conflict("BUDGET_EXCEEDED", "The approved budget cannot cover the order.")
		}
	}
	return nil
}
func (h *Handler) saveSupply(ctx context.Context, tx pgx.Tx, t tenant, rec domainkit.SupplyRecord, from string) error {
	if e := rec.Write(ctx, tx, t.Account); e != nil {
		return e
	}
	o := rec.Order
	return h.opsCommit(ctx, tx, t, o.Property, o.ID, "supply_order", "DECISION", from, o.State, "finance.supply_order.changed.v1", o.Version, map[string]any{"digest": o.Digest})
}
func (h *Handler) supplyRequest(w http.ResponseWriter, r *http.Request) {
	var in BusinessSupplyRequest
	if !decode(w, r, &in) {
		return
	}
	h.financeCommand(w, r, "supply-request", "finance:write", true, in, func(ctx context.Context, tx pgx.Tx, t tenant, _ workforce.Target) (int, any, error) {
		if _, _, e := h.authorize(ctx, tx, "maintenance:write", "PROPERTY", in.Property, true); e != nil {
			return 0, nil, e
		}
		req := domainkit.SupplyInput{Action: in.Action, Terms: in.Terms, Property: in.Property}
		if !req.Valid(h.Auth.Service.Now()) || in.Budget.ValidateV7() != nil || in.Line <= 0 {
			return 0, nil, domainkit.SupplyConflict()
		}
		rec := domainkit.ProposeSupply(t.Organisation, in.Property, t.Account, req, &in.Budget, &in.Line)
		if e := h.supplyScope(ctx, tx, t, rec, true); e != nil {
			return 0, nil, e
		}
		return 201, rec.Order, h.saveSupply(ctx, tx, t, rec, "")
	})
}
func (h *Handler) supplyReview(w http.ResponseWriter, r *http.Request) {
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var in BusinessSupplyReview
	if !decode(w, r, &in) {
		return
	}
	h.financeCommand(w, r, "supply-review:"+id.String(), "finance:approve", true, in, func(ctx context.Context, tx pgx.Tx, t tenant, target workforce.Target) (int, any, error) {
		rec, e := domainkit.LoadSupply(ctx, tx, t.Organisation, id, true)
		if e != nil {
			return 0, nil, e
		}
		o := rec.Order
		if _, _, e = h.authorize(ctx, tx, "maintenance:write", "PROPERTY", o.Property, true); e != nil {
			return 0, nil, e
		}
		if e = h.supplyScope(ctx, tx, t, rec, in.Action == "AUTHORIZE"); e != nil {
			return 0, nil, e
		}
		if in.Action == "AUTHORIZE" || in.Action == "ACCEPT_QUOTE" || in.Action == "PAY" {
			amount := o.Terms.Amount
			if in.Action == "ACCEPT_QUOTE" && o.Provider != nil && o.Provider.Quote != nil {
				amount = o.Provider.Quote.Total
			}
			operation := map[string]any{"supply_order_id": id, "digest": in.Digest, "decision": in.Action, "version": o.Version}
			if e = h.requireCommercialApproval(ctx, tx, t, "COMMERCIAL_EXPENSE_APPROVAL", target.Scope, in.Approval, operation, "", &amount, o.Terms.Currency); e != nil {
				return 0, nil, e
			}
		}
		if e = rec.Review(domainkit.SupplyReview{Usage: in.Usage, Version: in.Version, Digest: in.Digest, Action: in.Action, Reason: in.Reason}, in.Approval, h.Auth.Service.Now()); e != nil {
			return 0, nil, e
		}
		return 200, rec.Order, h.saveSupply(ctx, tx, t, rec, o.State)
	})
}
func (h *Handler) readSupply(ctx context.Context, id ids.ID, write bool) (domainkit.SupplyRecord, error) {
	var rec domainkit.SupplyRecord
	e := database.WithTx(ctx, h.Auth.Service.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		cap, scope := "finance:read", "maintenance:read"
		if write {
			cap, scope = "finance:write", "maintenance:write"
		}
		t, _, e := h.authorize(ctx, tx, cap, "COMPANY", ids.Nil, write)
		if e != nil {
			return e
		}
		rec, e = domainkit.LoadSupply(ctx, tx, t.Organisation, id, false)
		if e != nil {
			return e
		}
		_, _, e = h.authorize(ctx, tx, scope, "PROPERTY", rec.Order.Property, write)
		return e
	})
	return rec, e
}
func (h *Handler) supplyOrder(w http.ResponseWriter, r *http.Request) {
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	rec, e := h.readSupply(r.Context(), id, false)
	reply(w, r, 200, rec.Order, e)
}
func (h *Handler) supplyReconcile(w http.ResponseWriter, r *http.Request) {
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var in BusinessSupplyRefresh
	if !decode(w, r, &in) {
		return
	}
	payerCtx, rec, e := h.supplyPayer(r.Context(), id, true)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var payment *domainkit.SupplyPayment
	var p domainkit.SupplyStatus
	if rec.Order.Version == in.Version && rec.Order.State != "PENDING" {
		p, e = domainkit.ReconcileSupply(r.Context(), h.Suppliers, domainkit.ManagedDispatch{Organisation: &rec.Principal, Source: "BUSINESS", Command: id}, rec.Order)
		if e != nil {
			reply(w, r, 0, nil, e)
			return
		}
	}
	if rec.Order.Payment != nil && rec.Order.Version == in.Version {
		info, err := rec.ReconcileSupplyPayment(payerCtx, h.SupplyPayments, platform.DomainBusinessOperations, "cosmicforge-ng")
		if err != nil {
			reply(w, r, 0, nil, err)
			return
		}
		payment = &info
	}
	h.financeCommand(w, r, "supply-reconcile:"+id.String(), "finance:write", true, in, func(ctx context.Context, tx pgx.Tx, t tenant, _ workforce.Target) (int, any, error) {
		current, e := domainkit.LoadSupply(ctx, tx, t.Organisation, id, true)
		if e != nil {
			return 0, nil, e
		}
		if _, _, e = h.authorize(ctx, tx, "maintenance:write", "PROPERTY", current.Order.Property, true); e != nil {
			return 0, nil, e
		}
		if payment != nil {
			current.Order.Payment = payment
		}
		if e = current.Observe(p, in.Version, h.Auth.Service.Now()); e != nil {
			return 0, nil, e
		}
		return 200, current.Order, h.saveSupply(ctx, tx, t, current, rec.Order.State)
	})
}

// These selectors can only narrow an already authorized property. Never
// build authority from a department or branch supplied by the caller.
func supplyHierarchy(q url.Values, target workforce.Target) bool {
	for key, kind := range map[string]string{"department_id": "DEPARTMENT", "branch_id": "BRANCH"} {
		if !q.Has(key) {
			continue
		}
		id, e := ids.ParseV7(q.Get(key))
		if len(q[key]) != 1 || e != nil || !slices.Contains(target.Ancestors, workforce.Scope{Organisation: target.Scope.Organisation, Kind: kind, ID: id}) {
			return false
		}
		q.Del(key)
	}
	return true
}
func (h *Handler) supplyOrders(w http.ResponseWriter, r *http.Request) { h.supplyLedger(w, r, "", "") }
func (h *Handler) supplyRentals(w http.ResponseWriter, r *http.Request) {
	h.supplyLedger(w, r, domainkit.ManagedRental, "")
}
func (h *Handler) supplyServices(w http.ResponseWriter, r *http.Request) {
	h.supplyLedger(w, r, domainkit.ManagedService, "")
}
func (h *Handler) supplyReturns(w http.ResponseWriter, r *http.Request) {
	h.supplyLedger(w, r, domainkit.ManagedReturn, "RETURN")
}
func (h *Handler) supplyWarranties(w http.ResponseWriter, r *http.Request) {
	h.supplyLedger(w, r, domainkit.ManagedReturn, "WARRANTY")
}
func (h *Handler) supplyRFQs(w http.ResponseWriter, r *http.Request) { h.supplyLedger(w, r, "RFQ", "") }
func (h *Handler) supplyLedger(w http.ResponseWriter, r *http.Request, action, claim string) {
	query := r.URL.Query()
	property, e := ids.ParseV7(query.Get("property_id"))
	var cursor ids.ID
	if e == nil && query.Get("cursor") != "" {
		cursor, e = ids.ParseV7(query.Get("cursor"))
	}
	if e != nil {
		reply(w, r, 0, nil, domainkit.SupplyConflict())
		return
	}
	var page any
	e = database.WithTx(r.Context(), h.Auth.Service.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		t, _, e := h.authorize(ctx, tx, "finance:read", "COMPANY", ids.Nil, false)
		if e != nil {
			return e
		}
		_, target, e := h.authorize(ctx, tx, "maintenance:read", "PROPERTY", property, false)
		if e != nil {
			return e
		}
		if !supplyHierarchy(query, target) {
			return managedDenied()
		}
		if action == "" {
			page, e = domainkit.ListSupply(ctx, tx, t.Organisation, property, cursor)
			return e
		}
		var before *ids.ID
		if !cursor.IsZero() {
			before = &cursor
		}
		if action == "RFQ" {
			rows, err := tx.Query(ctx, `SELECT grant_data,state,version,supplier_status,observed_at FROM business_supply_rfqs WHERE organisation_id=$1 AND property_id=$2 AND ($3::uuid IS NULL OR id<$3) ORDER BY id DESC LIMIT 50`, t.Organisation, property, before)
			if err != nil {
				return err
			}
			page, e = pgx.CollectRows(rows, pgx.RowToStructByPos[CorporateRFQ])
			return e
		}
		rows, err := tx.Query(ctx, `SELECT projection FROM property_supply_orders WHERE principal_id=$1 AND property_id=$2 AND ($3::uuid IS NULL OR id<$3)
 AND projection->>'action'=$4 AND ($5='' OR projection#>>'{terms,claim_kind}'=$5) ORDER BY id DESC LIMIT 50`, t.Organisation, property, before, action, claim)
		if err != nil {
			return err
		}
		page, e = pgx.CollectRows(rows, pgx.RowTo[domainkit.SupplyOrder])
		return e
	})
	w.Header().Set("Cache-Control", "private, no-store")
	reply(w, r, 200, map[string]any{"items": page}, e)
}
func (h *Handler) supplyCatalogue(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	property, e := ids.ParseV7(q.Get("property_id"))
	if e != nil {
		reply(w, r, 0, nil, domainkit.SupplyConflict())
		return
	}
	_, target, e := h.authorize(r.Context(), h.Auth.Service.Pool, "maintenance:read", "PROPERTY", property, false)
	if e == nil && !supplyHierarchy(q, target) {
		e = managedDenied()
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	kind := q.Get("kind")
	q.Del("kind")
	q.Del("property_id")
	data, e := domainkit.SupplyCatalogue(r.Context(), h.Suppliers, kind, q)
	reply(w, r, 200, data, e)
}
