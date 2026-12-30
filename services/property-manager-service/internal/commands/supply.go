package commands

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

type supplyClient interface {
	Do(context.Context, httpx.Request, any) error
}

func (m *Module) WithSupply(c supplyClient) *Module { m.supply = c; return m }

type supplyInput struct {
	Source   string         `json:"mandate_source" schema:"required,enum=OWNER|BUSINESS"`
	Approval ids.ID         `json:"approval_request_id" schema:"required"`
	Terms    map[string]any `json:"payload" schema:"required"`
}

func (m *Module) requestSupply(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in supplyInput
		if !decode(w, r, &in) {
			return
		}
		id, e := ids.ParseV7(chi.URLParam(r, "id"))
		if e != nil || in.Approval.ValidateV7() != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Canonical mandate and approval IDs required."))
			return
		}
		m.submit(w, r, commandInput{MandateSource: in.Source, MandateID: id, Action: action, ApprovalRequestID: &in.Approval, Payload: in.Terms})
	}
}

type supplyReceipt struct {
	SourceVersion int64                    `json:"source_version,omitempty"`
	Remedy        string                   `json:"remedy,omitempty"`
	Source        Command                  `json:"source_command"`
	State         string                   `json:"dispatch_state,omitempty"`
	Provider      *domainkit.ManagedResult `json:"provider,omitempty"`
	Observed      *time.Time               `json:"observed_at,omitempty"`
	Code          *string                  `json:"last_code,omitempty"`
}

func (m *Module) currentSupply(ctx context.Context, c Command) error {
	return m.supplyAuthority(ctx, c, nil)
}

func (m *Module) supplyAuthority(ctx context.Context, c Command, version *int64) error {
	md, e := m.resolve(ctx, m.rt.Pool, c.MandateSource, c.MandateID, firms.CapMaintenance)
	if e != nil {
		return e
	}
	if !md.Live || md.PropertyID != c.PropertyID || md.AssignmentID != c.SourceAssignmentID || md.ManagerAccountID != c.ManagerAccountID || md.MembershipVersion != nil && (c.membershipVersion == nil || *md.MembershipVersion != *c.membershipVersion) {
		return apperrors.PermissionDenied("Refresh the active mandate and staff authority.")
	}
	a, ok := Lookup(c.Action)
	if !ok || !domainkit.ManagedAction(c.Action) {
		return apperrors.PermissionDenied("Not a supply command.")
	}
	var raw map[string]any
	if e = json.Unmarshal(c.Payload, &raw); e != nil {
		return e
	}
	if e = check(a, md, raw); e != nil || version == nil {
		return e
	}
	// An owner's permission version need not equal the projection's event
	// version. Use the same authority as the current supplier directory.
	if md.PermissionVersion != nil {
		*version = *md.PermissionVersion
		return nil
	}
	return m.rt.Pool.QueryRow(ctx, "SELECT business_version FROM mandates WHERE id=$1", md.ID).Scan(version)
}

// The manager transmits only a command identifier. The Provider fetches the
// approved terms from the source and checks mandate validity independently.
func (m *Module) deliverSupply(ctx context.Context, c Command) error {
	var env struct{ Data domainkit.ManagedResult }
	e := m.currentSupply(ctx, c)
	state, code := "ACCEPTED", ""
	if e == nil && m.supply == nil {
		e = apperrors.Unavailable("Supplier service unavailable.")
	} else if e == nil {
		e = m.supply.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/vendor-artisan/managed-supply", Body: domainkit.ManagedDispatch{Source: c.MandateSource, Command: c.ID, Organisation: c.organisation}, IdempotencyKey: "managed-supply:" + c.ID.String()}, &env)
		if e == nil && (env.Data.Command != c.ID || env.Data.ID.ValidateV7() != nil || env.Data.State == "") {
			e = apperrors.Unavailable("Unconfirmed supply response.")
		}
	}
	var projection *domainkit.ManagedResult
	if e != nil {
		var ae *apperrors.Error
		if !errors.As(e, &ae) {
			e = httpx.ToAppError(e)
		}
		state, code = "PENDING", "UNAVAILABLE"
		if errors.As(e, &ae) {
			code = ae.Code
			if ae.Status == 403 || ae.Status == 404 {
				state = "BLOCKED"
			} else if ae.Status == http.StatusConflict && ae.Code == apperrors.CodeIdempotencyInProgress {
				// Another attempt holds the same Provider key. Only its eventual
				// outcome can confirm or reject this approved command.
				state = "PENDING"
			} else if ae.Status == 400 || ae.Status == 409 || ae.Status == 422 {
				state = "REJECTED"
			}
		}
	} else {
		projection = &env.Data
	}
	_, e = m.rt.Pool.Exec(ctx, `UPDATE manager_supply_dispatch SET state=$2,provider_result=$3,observed_at=now(),attempts=attempts+1,retry_at=now()+interval '1 minute',last_code=nullif($4,'')
 WHERE command_id=$1 AND state='PENDING'`, c.ID, state, projection, code)
	return e
}
func (m *Module) sweepSupply(ctx context.Context) error {
	// Lease due rows in one statement. Never hold a transaction open while
	// asking the Provider to resolve a prior attempt.
	rows, e := m.rt.Pool.Query(ctx, `WITH due AS (
 SELECT command_id FROM manager_supply_dispatch WHERE state='PENDING' AND retry_at<=now()
 ORDER BY retry_at,command_id LIMIT 50 FOR UPDATE SKIP LOCKED
 ), leased AS (
 UPDATE manager_supply_dispatch d SET retry_at=clock_timestamp()+interval '1 minute'
 FROM due WHERE d.command_id=due.command_id RETURNING d.command_id
 ) SELECT `+cmdCols+` FROM delegated_commands WHERE id IN (SELECT command_id FROM leased)`)
	if e != nil {
		return e
	}
	var due []Command
	for rows.Next() {
		c, e := scanCommand(rows)
		if e != nil {
			rows.Close()
			return e
		}
		due = append(due, c)
	}
	if e = rows.Err(); e != nil {
		return e
	}
	for _, c := range due {
		// Recheck the original actor's account and membership before a retry.
		var active bool
		if e = m.rt.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM domain_accounts WHERE id=$1 AND status='ACTIVE')", c.ActorAccountID).Scan(&active); e != nil {
			return e
		}
		if !active {
			if _, e = m.rt.Pool.Exec(ctx, "UPDATE manager_supply_dispatch SET state='BLOCKED',last_code='ACCOUNT_INACTIVE',observed_at=now() WHERE command_id=$1 AND state='PENDING'", c.ID); e != nil {
				return e
			}
			continue
		}
		actor := requestcontext.Actor{Domain: string(platform.DomainPropertyManager), ID: c.ActorAccountID}
		if e = m.deliverSupply(requestcontext.WithActor(ctx, actor), c); e != nil {
			return e
		}
	}
	return nil
}
func (m *Module) supplyView(ctx context.Context, c Command) (supplyReceipt, error) {
	view := supplyReceipt{Source: c}
	if c.State != "COMMITTED" {
		return view, nil
	}
	e := m.rt.Pool.QueryRow(ctx, "SELECT state,provider_result,observed_at,last_code FROM manager_supply_dispatch WHERE command_id=$1", c.ID).Scan(&view.State, &view.Provider, &view.Observed, &view.Code)
	return view, e
}
func (m *Module) getSupply(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	mandate, e := ids.ParseV7(chi.URLParam(r, "id"))
	id, ce := ids.ParseV7(chi.URLParam(r, "command_id"))
	if e != nil || ce != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Canonical mandate and command IDs required."))
		return
	}
	c, e := m.own(ctx, id)
	if e == nil && (c.MandateID != mandate || !domainkit.ManagedAction(c.Action)) {
		e = apperrors.NotFound("SUPPLY_NOT_FOUND", "No matching command.")
	}
	if e == nil {
		e = m.currentSupply(ctx, c)
	}
	if e == nil && c.State == "UNKNOWN_PENDING_READBACK" {
		c, e = m.readback(ctx, c)
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	view, e := m.supplyView(ctx, c)
	if e == nil && view.State == "ACCEPTED" {
		if m.supply == nil {
			domainkit.Fail(w, r, apperrors.Unavailable("Supplier service unavailable."))
			return
		}
		var env struct{ Data domainkit.ManagedResult }
		if e = m.supply.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/vendor-artisan/managed-supply/" + c.ID.String()}, &env); e != nil {
			domainkit.Fail(w, r, httpx.ToAppError(e))
			return
		}
		if view.Provider == nil || env.Data.Command != c.ID || env.Data.ID != view.Provider.ID || env.Data.Version < view.Provider.Version || env.Data.State == "" {
			domainkit.Fail(w, r, apperrors.Unavailable("Supplier response does not match the recorded command."))
			return
		}
		if _, e = m.rt.Pool.Exec(ctx, `UPDATE manager_supply_dispatch SET provider_result=$2,observed_at=now() WHERE command_id=$1 AND state='ACCEPTED' AND (provider_result->>'version')::bigint<=$3`, c.ID, env.Data, env.Data.Version); e == nil {
			view, e = m.supplyView(ctx, c)
		}
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	// Recheck scope after the supplier round trip. A contact, original listing
	// revision or cached list entry cannot authorize a subsequent return.
	if e = m.supplyAuthority(ctx, c, &view.SourceVersion); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	view.Remedy = view.proposal()
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, view)
}

// proposal identifies the form that may be offered. Dispatch still requires
// a separate exact approval and authoritative acceptance by both services.
func (v supplyReceipt) proposal() string {
	p := v.Provider
	if v.SourceVersion <= 0 || v.Source.State != "COMMITTED" || v.State != "ACCEPTED" || p == nil || p.Command != v.Source.ID || p.Version < 1 {
		return ""
	}
	switch v.Source.Action {
	case domainkit.ManagedRental:
		if p.State == "HELD" {
			return "RELEASE"
		}
	case domainkit.ManagedPurchase:
		if p.State == "HELD" || p.State == "RESERVED" {
			return "RELEASE"
		}
		if p.State == "ACCEPTED" && len(p.Delivery) == 64 {
			return "CLAIM"
		}
	}
	return ""
}

func (m *Module) listSupply(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		id, e := ids.ParseV7(r.URL.Query().Get("mandate_id"))
		if e != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Mandate ID required."))
			return
		}
		md, e := m.resolve(ctx, m.rt.Pool, r.URL.Query().Get("mandate_source"), id, firms.CapMaintenance)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		if !md.Live {
			domainkit.Fail(w, r, apperrors.PermissionDenied(md.NotLiveReason))
			return
		}
		rows, e := m.rt.Pool.Query(ctx, `SELECT `+cmdCols+` FROM delegated_commands WHERE mandate_source=$1 AND mandate_id=$2 AND actor_account_id=$3 AND (action=$4 OR ($4='SUPPLY_PURCHASE' AND action='SUPPLY_SERVICE')) ORDER BY created_at DESC LIMIT 50`, md.Source, id, domainkit.ActorID(ctx), action)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var commands []Command
		for rows.Next() {
			c, e := scanCommand(rows)
			if e != nil {
				rows.Close()
				domainkit.Fail(w, r, e)
				return
			}
			commands = append(commands, c)
		}
		if e = rows.Err(); e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		out := []supplyReceipt{}
		for _, c := range commands {
			if e = m.currentSupply(ctx, c); e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			view, e := m.supplyView(ctx, c)
			if e != nil && !errors.Is(e, pgx.ErrNoRows) {
				domainkit.Fail(w, r, e)
				return
			}
			out = append(out, view)
		}
		w.Header().Set("Cache-Control", "private, no-store")
		domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
	}
}
