package businesshttp

// Amendments and termination of a property-manager agreement (PM spec
// PM-04, J06; Business side). property-manager-service prices an amendment
// on an amendment quote and holds the proposed agreement version; this
// service attests the new scope, gives the organisation's explicit
// acceptance (managers:write with recent MFA on every affected property),
// and applies the accepted change to its canonical manager assignments:
// added properties get PROPOSED assignments that go through the governed
// ACTIVATE (EXTERNAL_MANAGER_ACCESS approval), removed properties' assignments
// are revoked, and the assignment term follows the amended agreement. The
// worker then reports the change so PM can make the version effective, which
// PM does only after reading back the bindings. Termination is the
// organisation's decision: its assignments are revoked here at once and the
// worker records the termination at PM.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/manager"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// ManagerAmendmentCommand proposes the agreement's full new scope (1-50
// properties this organisation attests), add-ons, term and price book.
type ManagerAmendmentCommand struct {
	PriceBookID *ids.ID                `json:"price_book_id,omitempty"`
	Properties  []ManagerQuoteProperty `json:"properties"`
	Addons      []string               `json:"addons,omitempty"`
	TermMonths  int                    `json:"term_months"`
	EffectiveOn string                 `json:"effective_on"`
	Reason      string                 `json:"reason"`
}

// ManagerAmendmentAccept accepts the exact proposed version. Capabilities
// optionally narrow the delegation for properties the amendment adds.
type ManagerAmendmentAccept struct {
	Digest       string   `json:"digest"`
	Capabilities []string `json:"capabilities,omitempty"`
}

// ManagerAmendmentApply applies an accepted amendment; capabilities
// optionally narrow the delegation for added properties.
type ManagerAmendmentApply struct {
	Capabilities []string `json:"capabilities,omitempty"`
}

// ManagerAgreementReason carries a reason (reject, terminate).
type ManagerAgreementReason struct {
	Reason string `json:"reason"`
}

// ManagerAmendmentApplied is the result of applying an accepted amendment.
type ManagerAmendmentApplied struct {
	Amendment map[string]any `json:"amendment"`
	Created   []ids.ID       `json:"created_assignment_ids"`
	Revoked   []ids.ID       `json:"revoked_assignment_ids"`
}

// ManagerAgreementTerminated is the result of the organisation's termination.
type ManagerAgreementTerminated struct {
	AgreementID ids.ID   `json:"agreement_id"`
	Revoked     []ids.ID `json:"revoked_assignment_ids"`
	// PMTermination is PENDING until property-manager-service records it
	// (retried by the worker); access already ended here.
	PMTermination string `json:"pm_termination"`
}

func (h *Handler) registerManagerAmendments(r chi.Router) {
	r.Post("/manager-agreements/{id}/amend", h.managerAmendmentCreate)
	r.Get("/manager-agreements/{id}/amendments/{amendment_id}", h.managerAmendmentGet)
	r.Post("/manager-agreements/{id}/amendments/{amendment_id}/accept", h.managerAmendmentAccept)
	r.Post("/manager-agreements/{id}/amendments/{amendment_id}/apply", h.managerAmendmentApply)
	r.Post("/manager-agreements/{id}/amendments/{amendment_id}/reject", h.managerAmendmentReject)
	r.Post("/manager-agreements/{id}/terminate", h.managerAgreementTerminate)
	r.Get("/manager-approval-requests", h.managerApprovalList)
	r.Post("/manager-approval-requests/{id}/decision", h.managerApprovalDecide)
}

// ManagerApprovalDecision decides a manager's approval request.
type ManagerApprovalDecision struct {
	Decision string `json:"decision"`
	Version  int64  `json:"version"`
	Note     string `json:"note,omitempty"`
}

// managerApprovalList lists managers' approval requests on a property.
func (h *Handler) managerApprovalList(w http.ResponseWriter, r *http.Request) {
	property, e := ids.ParseV7(r.URL.Query().Get("property_id"))
	if e != nil {
		reply(w, r, 0, nil, apperrors.InvalidRequest("A canonical property_id is required."))
		return
	}
	t, _, e := h.authorize(r.Context(), h.Auth.Service.Pool, "managers:read", "PROPERTY", property, false)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	rows, e := h.Auth.Service.Pool.Query(r.Context(), `SELECT `+managerApprovalCols+` FROM manager_approval_requests WHERE organisation_id=$1 AND property_id=$2 ORDER BY created_at DESC LIMIT 200`, t.Organisation, property)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	defer rows.Close()
	out := []ManagerApprovalRequest{}
	for rows.Next() {
		v, e := scanManagerApproval(rows)
		if e != nil {
			reply(w, r, 0, nil, e)
			return
		}
		out = append(out, v)
	}
	reply(w, r, 200, map[string]any{"items": out}, rows.Err())
}

// managerApprovalDecide is the organisation's decision (managers:write with
// recent MFA on the property). The approval covers exactly the action and
// payload digest the manager asked for, for one command.
func (h *Handler) managerApprovalDecide(w http.ResponseWriter, r *http.Request) {
	var in ManagerApprovalDecision
	if !decode(w, r, &in) {
		return
	}
	id, e := managerPathID(r)
	if e == nil && (in.Decision != "APPROVE" && in.Decision != "REJECT" || in.Version < 1 || len(in.Note) > 1000) {
		e = apperrors.InvalidRequest("decision APPROVE or REJECT and the current version are required.")
	}
	var property ids.ID
	if e == nil {
		e = h.Auth.Service.Pool.QueryRow(r.Context(), `SELECT property_id FROM manager_approval_requests WHERE id=$1`, id).Scan(&property)
		if errors.Is(e, pgx.ErrNoRows) {
			e = apperrors.NotFound("APPROVAL_NOT_FOUND", "Approval request not found.")
		}
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	h.execute(w, r, "managers:approval:"+id.String(), in, "managers:write", "PROPERTY", property, true, func(ctx context.Context, tx pgx.Tx) (int, any, error) {
		t, _, e := h.authorize(ctx, tx, "managers:write", "PROPERTY", property, true)
		if e != nil {
			return 0, nil, e
		}
		v, e := scanManagerApproval(tx.QueryRow(ctx, `SELECT `+managerApprovalCols+` FROM manager_approval_requests WHERE organisation_id=$1 AND id=$2 FOR UPDATE`, t.Organisation, id))
		switch {
		case e != nil:
			return 0, nil, e
		case v.Version != in.Version:
			return 0, nil, apperrors.Conflict("VERSION_CONFLICT", "The approval request has changed; reload it.")
		case v.State != "PENDING":
			return 0, nil, apperrors.Conflict("APPROVAL_DECIDED", "The approval request is "+v.State+".")
		}
		to := map[string]string{"APPROVE": "APPROVED", "REJECT": "REJECTED"}[in.Decision]
		if _, e = tx.Exec(ctx, `UPDATE manager_approval_requests SET state=$3,decided_by=$4,decided_at=now(),decision_note=$5,version=version+1 WHERE organisation_id=$1 AND id=$2`, t.Organisation, id, to, t.Account, in.Note); e != nil {
			return 0, nil, e
		}
		v, e = scanManagerApproval(tx.QueryRow(ctx, `SELECT `+managerApprovalCols+` FROM manager_approval_requests WHERE organisation_id=$1 AND id=$2`, t.Organisation, id))
		return 200, v, e
	})
}

type managerAgreementScope struct {
	Scope struct {
		Items []manager.ScopeItem `json:"items"`
	} `json:"scope"`
	Term struct {
		EndsOn string `json:"ends_on"`
	} `json:"term"`
}

// managerCurrentScope is the agreement's current scope (its current
// version's terms), falling back to the appointment's quote.
func managerCurrentScope(g manager.Agreement, a manager.Appointment) []manager.ScopeItem {
	var t managerAgreementScope
	if json.Unmarshal(g.Terms, &t) == nil && len(t.Scope.Items) > 0 {
		return t.Scope.Items
	}
	return a.Quote.Scope
}

func managerUnion(lists ...[]manager.ScopeItem) []manager.ScopeItem {
	seen := map[ids.ID]bool{}
	var out []manager.ScopeItem
	for _, l := range lists {
		for _, it := range l {
			if !seen[it.PropertyID] {
				seen[it.PropertyID] = true
				out = append(out, it)
			}
		}
	}
	return out
}

func managerAmendmentID(r *http.Request) (ids.ID, error) {
	id, e := ids.ParseV7(chi.URLParam(r, "amendment_id"))
	if e != nil {
		return ids.Nil, apperrors.InvalidRequest("A canonical UUIDv7 amendment identifier is required.")
	}
	return id, nil
}

// managerAmendmentTarget authorizes capability on the agreement's current
// scope and returns the agreement, appointment and amendment.
func (h *Handler) managerAmendmentTarget(r *http.Request, capability string, mfa bool) (tenant, manager.Agreement, manager.Appointment, manager.Amendment, error) {
	id, e := managerPathID(r)
	var aid ids.ID
	if e == nil {
		aid, e = managerAmendmentID(r)
	}
	if e != nil {
		return tenant{}, manager.Agreement{}, manager.Appointment{}, manager.Amendment{}, e
	}
	t, g, a, e := h.managerAgreement(r.Context(), id, capability, mfa)
	if e != nil {
		return t, g, a, manager.Amendment{}, e
	}
	if t, e = h.managerScope(r.Context(), capability, managerCurrentScope(g, a), mfa); e != nil {
		return t, g, a, manager.Amendment{}, e
	}
	x, e := h.Managers.GetAmendment(r.Context(), id, aid)
	if e != nil {
		return t, g, a, x, managerError(e)
	}
	if x.Quote != nil {
		t, e = h.managerScope(r.Context(), capability, x.Quote.Scope, mfa)
	}
	return t, g, a, x, e
}

// managerTrackAmendment records the amendment follow-up (idempotent).
func managerTrackAmendment(ctx context.Context, tx pgx.Tx, t tenant, x manager.Amendment) error {
	_, e := tx.Exec(ctx, `INSERT INTO manager_agreement_tasks(id,organisation_id,pm_agreement_id,kind,pm_amendment_id,created_by) VALUES($1,$2,$3,'AMENDMENT',$4,$5)
		ON CONFLICT (organisation_id,pm_amendment_id) WHERE kind='AMENDMENT' DO UPDATE SET next_attempt_at=now() WHERE manager_agreement_tasks.state='OPEN'`, ids.New(), t.Organisation, x.AgreementID, x.ID, t.Account)
	return e
}

// managerAmendmentCreate attests the new scope and asks PM to price the
// amendment (QUOTED). Nothing changes until both parties accept.
func (h *Handler) managerAmendmentCreate(w http.ResponseWriter, r *http.Request) {
	var in ManagerAmendmentCommand
	if !decode(w, r, &in) {
		return
	}
	ok := len(in.Properties) >= 1 && len(in.Properties) <= 50 && in.TermMonths >= 1 && in.TermMonths <= 60 && len(in.Addons) <= 20 && validStaffReason(in.Reason) && len(in.Reason) <= 500 &&
		(in.PriceBookID == nil || in.PriceBookID.ValidateV7() == nil)
	if _, e := time.Parse(time.DateOnly, in.EffectiveOn); e != nil {
		ok = false
	}
	seen := map[ids.ID]bool{}
	for _, p := range in.Properties {
		ok = ok && !seen[p.PropertyID] && slices.Contains(managerCategories, p.PropertyCategory) && managerRegionRE.MatchString(p.RegionCode)
		seen[p.PropertyID] = true
	}
	if !ok {
		reply(w, r, 0, nil, apperrors.InvalidRequest("1-50 distinct properties with category and ISO 3166-2 region, a 1-60 month term, an effective date and a reason are required."))
		return
	}
	id, e := managerPathID(r)
	var t tenant
	var g manager.Agreement
	var a manager.Appointment
	if e == nil {
		t, g, a, e = h.managerAgreement(r.Context(), id, "managers:write", false)
	}
	if e == nil {
		t, e = h.managerScope(r.Context(), "managers:write", managerCurrentScope(g, a), false)
	}
	for _, p := range in.Properties {
		if e == nil {
			t, _, e = h.authorize(r.Context(), h.Auth.Service.Pool, "managers:write", "PROPERTY", p.PropertyID, false)
		}
	}
	var key string
	if e == nil {
		key, e = managerKey(r, t, "manager-amend")
	}
	scope := make([]manager.ScopeItem, 0, len(in.Properties))
	if e == nil {
		e = pgx.BeginTxFunc(r.Context(), h.Auth.Service.Pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
			for _, p := range in.Properties {
				item, e := managerAttest(r.Context(), tx, t.Organisation, p)
				if e != nil {
					return e
				}
				scope = append(scope, item)
			}
			return nil
		})
	}
	var x manager.Amendment
	if e == nil {
		x, e = h.Managers.ProposeAmendment(r.Context(), id, manager.AmendmentRequest{PriceBookID: in.PriceBookID, Scope: scope, Addons: in.Addons, TermMonths: in.TermMonths, EffectiveOn: in.EffectiveOn, Reason: in.Reason}, key)
		e = managerError(e)
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	h.execute(w, r, "managers:amend:"+x.ID.String(), in, "managers:write", "PROPERTY", scope[0].PropertyID, false, func(ctx context.Context, tx pgx.Tx) (int, any, error) {
		return 201, managerView(x.Raw), managerTrackAmendment(ctx, tx, t, x)
	})
}

// managerAmendmentGet reads an amendment of one of this organisation's agreements.
func (h *Handler) managerAmendmentGet(w http.ResponseWriter, r *http.Request) {
	_, _, _, x, e := h.managerAmendmentTarget(r, "managers:read", false)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	reply(w, r, 200, managerView(x.Raw), nil)
}

// managerAmendmentAccept is the organisation's explicit approval of the exact
// proposed version. When it completes both acceptances the change is applied
// here at once.
func (h *Handler) managerAmendmentAccept(w http.ResponseWriter, r *http.Request) {
	var in ManagerAmendmentAccept
	if !decode(w, r, &in) {
		return
	}
	if !managerDigestRE.MatchString(in.Digest) || len(in.Capabilities) > len(managerDelegableCapabilities) {
		reply(w, r, 0, nil, apperrors.InvalidRequest("The proposed version's digest is required."))
		return
	}
	t, g, a, x, e := h.managerAmendmentTarget(r, "managers:write", true)
	var key string
	if e == nil {
		key, e = managerKey(r, t, "manager-amend-accept")
	}
	if e == nil {
		x, e = h.Managers.AcceptAmendment(r.Context(), g.ID, x.ID, in.Digest, key)
		e = managerError(e)
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	h.execute(w, r, "managers:amend-accept:"+x.ID.String(), in, "managers:write", "PROPERTY", managerCurrentScope(g, a)[0].PropertyID, true, func(ctx context.Context, tx pgx.Tx) (int, any, error) {
		if e := managerTrackAmendment(ctx, tx, t, x); e != nil {
			return 0, nil, e
		}
		out := ManagerAmendmentApplied{Amendment: managerView(x.Raw), Created: []ids.ID{}, Revoked: []ids.ID{}}
		if x.State != "PENDING_SOURCE" {
			return 200, out, nil
		}
		var e error
		out.Created, out.Revoked, e = h.managerApplyAmendment(ctx, tx, t, g, a, x, in.Capabilities)
		return 200, out, e
	})
}

// managerAmendmentApply applies an amendment both parties accepted (when the
// manager accepted last): the organisation's governed step at the source.
func (h *Handler) managerAmendmentApply(w http.ResponseWriter, r *http.Request) {
	var in ManagerAmendmentApply
	if !decode(w, r, &in) {
		return
	}
	if len(in.Capabilities) > len(managerDelegableCapabilities) {
		reply(w, r, 0, nil, apperrors.InvalidRequest("Too many capabilities."))
		return
	}
	t, g, a, x, e := h.managerAmendmentTarget(r, "managers:write", true)
	if e == nil && x.State != "PENDING_SOURCE" {
		e = apperrors.Conflict("AMENDMENT_NOT_ACCEPTED", "The amendment is "+x.State+"; it is applied once both parties have accepted it.")
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	h.execute(w, r, "managers:amend-apply:"+x.ID.String(), in, "managers:write", "PROPERTY", managerCurrentScope(g, a)[0].PropertyID, true, func(ctx context.Context, tx pgx.Tx) (int, any, error) {
		if e := managerTrackAmendment(ctx, tx, t, x); e != nil {
			return 0, nil, e
		}
		out := ManagerAmendmentApplied{Amendment: managerView(x.Raw)}
		var e error
		out.Created, out.Revoked, e = h.managerApplyAmendment(ctx, tx, t, g, a, x, in.Capabilities)
		return 200, out, e
	})
}

// managerApplyAmendment changes the canonical assignments to match an
// accepted amendment (idempotent): PROPOSED assignments for added
// properties, revocation for removed ones, and the amended term on the rest.
func (h *Handler) managerApplyAmendment(ctx context.Context, tx pgx.Tx, t tenant, g manager.Agreement, a manager.Appointment, x manager.Amendment, narrow []string) ([]ids.ID, []ids.ID, error) {
	var terms managerAgreementScope
	_ = json.Unmarshal(x.Terms, &terms)
	ends, e := time.Parse(time.DateOnly, terms.Term.EndsOn)
	if e != nil || x.Quote == nil {
		return nil, nil, apperrors.Unavailable("property-manager-service did not return the amended terms.")
	}
	d := opsDomains["manager_assignment"]
	created, revoked := []ids.ID{}, []ids.ID{}
	// Added properties: a property removed earlier keeps its ended link and
	// needs a new agreement to be managed again.
	var added []manager.ScopeItem
	for _, it := range x.Quote.Scope {
		if !slices.Contains(x.AddedPropertyIDs, it.PropertyID) {
			continue
		}
		var state string
		e := tx.QueryRow(ctx, `SELECT r.state FROM manager_agreement_links l JOIN manager_assignment_refs r ON r.organisation_id=l.organisation_id AND r.id=l.assignment_id
			WHERE l.organisation_id=$1 AND l.pm_agreement_id=$2 AND l.property_id=$3`, t.Organisation, g.ID, it.PropertyID).Scan(&state)
		if e == nil && !slices.Contains([]string{"PROPOSED", "ACTIVE", "EXPIRING", "SUSPENDED"}, state) {
			return nil, nil, apperrors.Conflict("REAPPOINTMENT_REQUIRES_NEW_AGREEMENT", "Property "+it.PropertyID.String()+" was removed from this agreement; appoint the manager under a new agreement.")
		}
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return nil, nil, e
		}
		added = append(added, it)
	}
	if len(added) > 0 {
		ga := g
		ga.EndsOn, ga.Digest, ga.Terms = terms.Term.EndsOn, x.Digest, x.Terms
		aa := a
		q := *a.Quote
		q.Scope = added
		aa.Quote = &q
		made, e := h.managerAssignmentsFromAgreement(ctx, tx, ga, aa, narrow)
		if e != nil {
			return nil, nil, e
		}
		created = made
	}
	rows, e := tx.Query(ctx, `SELECT l.property_id,r.id,r.state,r.ends_at FROM manager_agreement_links l JOIN manager_assignment_refs r ON r.organisation_id=l.organisation_id AND r.id=l.assignment_id
		WHERE l.organisation_id=$1 AND l.pm_agreement_id=$2 ORDER BY r.id`, t.Organisation, g.ID)
	if e != nil {
		return nil, nil, e
	}
	type linked struct {
		property, id ids.ID
		state        string
		ends         *time.Time
	}
	var list []linked
	for rows.Next() {
		var l linked
		if e = rows.Scan(&l.property, &l.id, &l.state, &l.ends); e != nil {
			rows.Close()
			return nil, nil, e
		}
		list = append(list, l)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return nil, nil, e
	}
	for _, l := range list {
		live := slices.Contains([]string{"PROPOSED", "ACTIVE", "EXPIRING", "SUSPENDED"}, l.state)
		switch {
		case !live:
		case slices.Contains(x.RemovedPropertyIDs, l.property):
			if e = h.opsSystemTransition(ctx, tx, t, d, l.id, "REVOKED", "REVOKE"); e != nil {
				return nil, nil, e
			}
			revoked = append(revoked, l.id)
		case l.ends == nil || !l.ends.Equal(ends):
			if !ends.After(h.Auth.Service.Now()) || ends.After(h.Auth.Service.Now().AddDate(3, 0, 0)) {
				continue // outside the delegation window: the next amendment or renewal sets it
			}
			if _, e = tx.Exec(ctx, `UPDATE manager_assignment_refs SET ends_at=$3,last_actor_id=$4,last_action='AMEND',version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`,
				t.Organisation, l.id, ends, t.Account); e != nil {
				return nil, nil, e
			}
			rec, e := opsGet[OpsRecord](ctx, tx, d.Table, t.Organisation, l.id)
			if e != nil {
				return nil, nil, e
			}
			if e = h.opsDomainCommit(ctx, tx, t, d, rec, "AMEND", l.state, "Manager agreement amended ("+x.ID.String()+")"); e != nil {
				return nil, nil, e
			}
		}
	}
	if _, e = tx.Exec(ctx, `UPDATE manager_agreement_tasks SET applied_at=coalesce(applied_at,now()),next_attempt_at=now() WHERE organisation_id=$1 AND kind='AMENDMENT' AND pm_amendment_id=$2`, t.Organisation, x.ID); e != nil {
		return nil, nil, e
	}
	return created, revoked, nil
}

// managerAmendmentReject rejects a quoted amendment, or declines to apply an
// accepted one.
func (h *Handler) managerAmendmentReject(w http.ResponseWriter, r *http.Request) {
	var in ManagerAgreementReason
	if !decode(w, r, &in) {
		return
	}
	if !validStaffReason(in.Reason) || len(in.Reason) > 500 {
		reply(w, r, 0, nil, apperrors.InvalidRequest("A reason of 3-500 characters is required."))
		return
	}
	t, g, _, x, e := h.managerAmendmentTarget(r, "managers:write", false)
	var key string
	if e == nil {
		key, e = managerKey(r, t, "manager-amend-reject")
	}
	if e == nil {
		x, e = h.Managers.RejectAmendment(r.Context(), g.ID, x.ID, in.Reason, key)
		e = managerError(e)
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	reply(w, r, 200, managerView(x.Raw), nil)
}

// managerAgreementTerminate revokes the organisation's live assignments under
// the agreement (access ends now) and queues the termination for
// property-manager-service, which then opens the handover.
func (h *Handler) managerAgreementTerminate(w http.ResponseWriter, r *http.Request) {
	var in ManagerAgreementReason
	if !decode(w, r, &in) {
		return
	}
	if !validStaffReason(in.Reason) || len(in.Reason) > 500 {
		reply(w, r, 0, nil, apperrors.InvalidRequest("A reason of 3-500 characters is required."))
		return
	}
	id, e := managerPathID(r)
	var t tenant
	var g manager.Agreement
	var a manager.Appointment
	if e == nil {
		t, g, a, e = h.managerAgreement(r.Context(), id, "managers:write", true)
	}
	var scope []manager.ScopeItem
	if e == nil {
		scope = managerUnion(managerCurrentScope(g, a), a.Quote.Scope)
		t, e = h.managerScope(r.Context(), "managers:write", scope, true)
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	h.execute(w, r, "managers:terminate:"+id.String(), in, "managers:write", "PROPERTY", scope[0].PropertyID, true, func(ctx context.Context, tx pgx.Tx) (int, any, error) {
		out := ManagerAgreementTerminated{AgreementID: id, Revoked: []ids.ID{}, PMTermination: "PENDING"}
		if g.State == "TERMINATED" || g.State == "EXPIRED" {
			out.PMTermination = "RECORDED"
		}
		rows, e := tx.Query(ctx, `SELECT r.id FROM manager_agreement_links l JOIN manager_assignment_refs r ON r.organisation_id=l.organisation_id AND r.id=l.assignment_id
			WHERE l.organisation_id=$1 AND l.pm_agreement_id=$2 AND r.state IN ('PROPOSED','ACTIVE','EXPIRING','SUSPENDED') ORDER BY r.id`, t.Organisation, id)
		if e != nil {
			return 0, nil, e
		}
		var live []ids.ID
		for rows.Next() {
			var rid ids.ID
			if e = rows.Scan(&rid); e != nil {
				rows.Close()
				return 0, nil, e
			}
			live = append(live, rid)
		}
		rows.Close()
		for _, rid := range live {
			if e = h.opsSystemTransition(ctx, tx, t, opsDomains["manager_assignment"], rid, "REVOKED", "REVOKE"); e != nil {
				return 0, nil, e
			}
			out.Revoked = append(out.Revoked, rid)
		}
		if out.PMTermination == "PENDING" {
			if _, e = tx.Exec(ctx, `INSERT INTO manager_agreement_tasks(id,organisation_id,pm_agreement_id,kind,reason,created_by) VALUES($1,$2,$3,'TERMINATION',$4,$5)
				ON CONFLICT (organisation_id,pm_agreement_id) WHERE kind='TERMINATION' DO NOTHING`, ids.New(), t.Organisation, id, in.Reason, t.Account); e != nil {
				return 0, nil, e
			}
		}
		return 200, out, nil
	})
}

// ProcessManagerAgreementTasks completes amendment and termination follow-ups
// at property-manager-service (worker; retried with backoff).
func (h *Handler) ProcessManagerAgreementTasks(ctx context.Context, limit int) error {
	if h.Managers == nil {
		return nil
	}
	rows, e := h.Auth.Service.Pool.Query(ctx, `SELECT id,organisation_id,pm_agreement_id,kind,pm_amendment_id,reason,created_by,applied_at IS NOT NULL,attempts FROM manager_agreement_tasks
		WHERE state='OPEN' AND next_attempt_at<=now() ORDER BY next_attempt_at,id LIMIT $1`, limit)
	if e != nil {
		return e
	}
	type task struct {
		id, org, agreement, actor ids.ID
		kind, reason              string
		amendment                 *ids.ID
		applied                   bool
		attempts                  int
	}
	var batch []task
	for rows.Next() {
		var t task
		if e = rows.Scan(&t.id, &t.org, &t.agreement, &t.kind, &t.amendment, &t.reason, &t.actor, &t.applied, &t.attempts); e != nil {
			rows.Close()
			return e
		}
		batch = append(batch, t)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return e
	}
	for _, t := range batch {
		call := requestcontext.WithOrganization(ctx, t.org)
		call = requestcontext.WithActor(call, requestcontext.Actor{Domain: string(platform.DomainBusinessOperations), ID: t.actor})
		outcome, wait := "", ""
		switch t.kind {
		case "TERMINATION":
			_, err := h.Managers.Terminate(call, t.agreement, t.reason, "business-terminate:"+t.org.String()+":"+t.agreement.String())
			var ae *apperrors.Error
			switch {
			case err == nil:
				outcome = "TERMINATED"
			case errors.As(managerError(err), &ae) && ae.Status == http.StatusConflict:
				outcome = "ALREADY_ENDED"
			default:
				wait = err.Error()
			}
		case "AMENDMENT":
			x, err := h.Managers.GetAmendment(call, t.agreement, *t.amendment)
			switch {
			case err != nil:
				wait = err.Error()
			case slices.Contains([]string{"EFFECTIVE", "REJECTED", "EXPIRED", "CANCELLED"}, x.State):
				outcome = x.State
			case x.State == "PENDING_SOURCE" && !t.applied:
				wait = "accepted by both parties: the organisation applies it (POST .../apply)"
			case x.State == "PENDING_SOURCE":
				done, err := h.Managers.AmendmentEffective(call, t.agreement, x.ID, "business-amend-effective:"+x.ID.String())
				if err != nil {
					wait = err.Error() // e.g. AMENDMENT_SOURCE_PENDING until added assignments are activated and bound
				} else {
					outcome = done.State
				}
			default:
				wait = "waiting for both parties to accept (" + x.State + ")"
			}
		}
		if outcome != "" {
			if _, e = h.Auth.Service.Pool.Exec(ctx, `UPDATE manager_agreement_tasks SET state='DONE',outcome=$2,done_at=now(),last_error='' WHERE id=$1`, t.id, outcome); e != nil {
				return e
			}
			continue
		}
		backoff := min(time.Duration(1<<min(t.attempts, 12))*10*time.Second, time.Hour)
		if len(wait) > 300 {
			wait = wait[:300]
		}
		if _, e = h.Auth.Service.Pool.Exec(ctx, `UPDATE manager_agreement_tasks SET attempts=attempts+1,last_error=$2,next_attempt_at=now()+make_interval(secs=>$3) WHERE id=$1`, t.id, wait, backoff.Seconds()); e != nil {
			return e
		}
	}
	return nil
}
