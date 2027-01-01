// Package workspace is PM-12 (spec §§4, 16): termination handover work,
// key custody (references, never secrets), privacy requests with legal
// holds, account closure checks, preferences and insurance incidents. The
// source keeps every authoritative decision (access grants, payouts,
// insurer outcomes); PM records what the manager did and refuses what would
// fabricate an outcome.
package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/commands"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

const tag = "11 Handover, Keys & Privacy"

// Module is the workspace bounded context.
type Module struct {
	rt     *domainkit.Runtime
	stepUp func(context.Context) error
}

// New builds the module.
func New(rt *domainkit.Runtime, stepUp func(context.Context) error) *Module {
	return &Module{rt: rt, stepUp: stepUp}
}

// Routes declares the module's HTTP operations.
func (m *Module) Routes() []api.Route {
	a := func(method, path string, status int, req any, h http.HandlerFunc, summary string) api.Route {
		return api.Route{Method: method, Path: path, Audience: api.Actor, Tag: tag, Status: status, Req: req, Handler: h, Summary: summary}
	}
	in := func(path string, status int, req any, h http.HandlerFunc, summary string) api.Route {
		return api.Route{Method: http.MethodPost, Path: path, Audience: api.Internal, Tag: "_Internal", Status: status, Req: req, Handler: h, Summary: summary, Callers: "admin-service"}
	}
	g, p, put := http.MethodGet, http.MethodPost, http.MethodPut
	return append(m.guideRoutes(), []api.Route{
		{Audience: api.Actor, Tag: tag, Method: g, Path: "/dashboard-preferences", Status: 200, Handler: m.readDashboardPreferences, Query: []api.Param{{Name: "firm_id"}}, Summary: "Read this account and role’s dashboard layout for this workspace. The default has revision zero."},
		{Audience: api.Actor, Tag: tag, Method: put, Path: "/dashboard-preferences", Status: 200, Handler: m.saveDashboardPreferences, Req: DashboardPreferences{}, Query: []api.Param{{Name: "firm_id"}}, Summary: "Save an ordered subset of SCHEDULE, MANDATES, TASKS, WORKLOAD, PERFORMANCE and EARNINGS with the last revision. Choose 7, 30, 90 or 365 days. Does not grant access."},
		in("/legal-holds", 201, legalHoldInput{}, m.placeHold, "Place a legal hold on a manager account (admin-service only): erasure and closure are blocked while it is active."),
		in("/legal-holds/{hold_id}/release", 200, releaseInput{}, m.releaseHold, "Release a legal hold (admin-service only)."),
		in("/admin/privacy-requests/{request_id}/decision", 200, privacyDecisionInput{}, m.decidePrivacy, "Apply Admin's decision on a reviewed privacy request (admin-service only): restriction withdraws the public profile; erasure anonymises the account and profile, ends sessions and closes the account unless a legal hold or open obligation blocks it."),
		a(g, "/handover-cases", 200, nil, m.listHandovers, "Handover cases of the manager or their firms."),
		a(g, "/handover-cases/{case_id}", 200, nil, m.getHandover, "One handover case with its items and events."),
		a(p, "/handover-cases/{case_id}/items", 200, itemInput{}, m.resolveItem, "Mark a handover item (KEYS, DOCUMENTS, OPEN_TASKS, BALANCES) done or not applicable, with evidence."),
		a(p, "/handover-cases/{case_id}/residual", 200, residualInput{}, m.residual, "Grant explicit, time-bound residual work (up to 14 days) during handover; no other operational access."),
		a(p, "/handover-cases/{case_id}/complete", 200, nil, m.completeHandover, "Complete the handover once every item is resolved."),
		a(g, "/keys", 200, nil, m.listKeys, "Key and access references held for the manager's mandates."),
		a(p, "/keys", 201, keyInput{}, m.createKey, "Record a key, card, lockbox or smart-access reference received for a live mandate (never the code itself)."),
		a(p, "/keys/{key_id}/transfer", 200, transferInput{}, m.transferKey, "Transfer a held key within the mandate. OWNER requires a committed ACCESS_KEY_TRANSFER for this exact key, recipient and version."),
		a(p, "/keys/{key_id}/return", 200, noteInput{}, m.returnKey, "Return the key to the owner side."),
		a(p, "/keys/{key_id}/compromised", 200, noteInput{}, m.compromisedKey, "Report a key lost or compromised; the source is told to revoke and re-key."),
		a(g, "/privacy-requests", 200, nil, m.listPrivacy, "The actor's privacy requests."),
		a(p, "/privacy-requests", 201, privacyInput{}, m.createPrivacy, "Request access or export (answered with a PDF of the manager's own records in Media), or rectification, restriction or erasure (reviewed by Admin; erasure is blocked by legal holds and open obligations)."),
		a(g, "/privacy-requests/{request_id}/document", 200, nil, m.privacyDocument, "A short-lived download URL for a fulfilled access or export request's document."),
		a(g, "/consents", 200, nil, m.listConsents, "The current consent per purpose (profile publication, marketing communications, product analytics)."),
		a(p, "/consents", 201, consentInput{}, m.recordConsent, "Grant or withdraw a consent (append-only register); withdrawing profile publication withdraws the published profile."),
		a(p, "/account/closure", 201, closureInput{}, m.requestClosure, "Close the manager account with a recently verified step-up on this session: refused while mandates, fees, handovers or legal holds are open; otherwise access ends and records are retained."),
		a(g, "/preferences", 200, nil, m.getPreferences, "Locale, timezone, channels, quiet hours and accessibility preferences."),
		a(put, "/preferences", 200, preferencesInput{}, m.putPreferences, "Replace preferences (version-checked)."),
		a(g, "/insurance-incidents", 200, nil, m.listIncidents, "Insurance incidents the manager reported."),
		a(p, "/insurance-incidents", 201, incidentInput{}, m.createIncident, "Report an incident on a live mandate with evidence references; insurer outcomes are never recorded by PM."),
		a(p, "/insurance-incidents/{incident_id}/evidence", 200, evidenceInput{}, m.addIncidentEvidence, "Add claim evidence references."),
	}...)
}

// Events declares the event types the module produces.
func (m *Module) Events() []api.Event {
	return []api.Event{
		{Type: "property_manager.handover.updated.v1", Aggregate: "handover_case", Payload: map[string]any{"handover_case_id": api.UUID, "agreement_id": api.UUID,
			"state": api.Str, "residual_until": map[string]any{"type": []any{"string", "null"}, "format": "date-time"}}, Required: []string{"handover_case_id", "agreement_id", "state"}},
		{Type: "property_manager.key.compromised.v1", Aggregate: "key_reference", Payload: map[string]any{"key_id": api.UUID, "mandate_source": api.Enum("OWNER", "BUSINESS"),
			"mandate_id": api.UUID, "property_id": api.UUID, "kind": api.Str, "state": api.Str}, Required: []string{"key_id", "mandate_source", "mandate_id", "property_id", "state"}},
	}
}

func pathID(r *http.Request, name string) (ids.ID, error) {
	id, err := ids.ParseV7(chi.URLParam(r, name))
	if err != nil {
		return ids.Nil, apperrors.InvalidRequest("A canonical " + name + " is required.")
	}
	return id, nil
}

// managerParty checks the actor acts for the manager party (the account, or
// a live member of the firm).
func (m *Module) managerParty(ctx context.Context, q commands.Querier, ownerType string, ownerID ids.ID) error {
	actor := domainkit.ActorID(ctx)
	if ownerType == "ACCOUNT" {
		if ownerID != actor {
			return apperrors.NotFound("NOT_FOUND", "Not found.")
		}
		return nil
	}
	member, err := firms.LiveMember(ctx, q, ownerID, actor, m.rt.Now())
	if err != nil {
		if errors.Is(err, firms.ErrNotMember) {
			return apperrors.NotFound("NOT_FOUND", "Not found.")
		}
		return err
	}
	if member.FirmState != "ACTIVE" || !member.Has(firms.CapMandateRespond) {
		return apperrors.NotFound("NOT_FOUND", "Not found.")
	}
	return nil
}

// ---- handover ----

// Handover is a handover case.
type Handover struct {
	ID            ids.ID          `json:"id"`
	AgreementID   ids.ID          `json:"agreement_id"`
	Source        string          `json:"source"`
	State         string          `json:"state"`
	OpenedBy      string          `json:"opened_by"`
	Reason        string          `json:"reason"`
	Items         json.RawMessage `json:"items"`
	ResidualUntil *time.Time      `json:"residual_until"`
	DueAt         time.Time       `json:"due_at"`
	CompletedAt   *time.Time      `json:"completed_at"`
	Version       int64           `json:"version"`
	Events        json.RawMessage `json:"events,omitempty"`
	ownerType     string
	ownerID       ids.ID
}

const handoverCols = `id,agreement_id,source,state,opened_by,reason,items,residual_until,due_at,completed_at,version,manager_owner_type,manager_owner_id`

func scanHandover(row pgx.Row) (Handover, error) {
	var h Handover
	err := row.Scan(&h.ID, &h.AgreementID, &h.Source, &h.State, &h.OpenedBy, &h.Reason, &h.Items, &h.ResidualUntil, &h.DueAt, &h.CompletedAt, &h.Version, &h.ownerType, &h.ownerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return h, apperrors.NotFound("HANDOVER_NOT_FOUND", "Handover case not found.")
	}
	return h, err
}

func (m *Module) loadHandover(ctx context.Context, q commands.Querier, id ids.ID, lock bool) (Handover, error) {
	sql := `SELECT ` + handoverCols + ` FROM handover_cases WHERE id=$1`
	if lock {
		sql += ` FOR UPDATE`
	}
	h, err := scanHandover(q.QueryRow(ctx, sql, id))
	if err != nil {
		return h, err
	}
	if err = m.managerParty(ctx, q, h.ownerType, h.ownerID); err != nil {
		return h, apperrors.NotFound("HANDOVER_NOT_FOUND", "Handover case not found.")
	}
	var raw []byte
	if err = q.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('kind',kind,'item',item,'note',note,'evidence_media',evidence_media,'actor_id',actor_id,'created_at',created_at) ORDER BY created_at),'[]'::jsonb)
		FROM handover_events WHERE handover_case_id=$1`, id).Scan(&raw); err != nil {
		return h, err
	}
	h.Events = raw
	return h, nil
}

func (m *Module) listHandovers(w http.ResponseWriter, r *http.Request) {
	actor := domainkit.ActorID(r.Context())
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT `+handoverCols+` FROM handover_cases WHERE (manager_owner_type='ACCOUNT' AND manager_owner_id=$1)
		OR (manager_owner_type='FIRM' AND manager_owner_id IN (SELECT s.firm_id FROM staff_memberships s JOIN firm_roles ro ON ro.id=s.role_id JOIN manager_firms f ON f.id=s.firm_id
 WHERE s.account_id=$1 AND s.state='ACTIVE' AND f.state='ACTIVE' AND $2=ANY(ro.capabilities)
 AND s.effective_from<=$3 AND (s.effective_to IS NULL OR s.effective_to>$3))) ORDER BY created_at DESC LIMIT 200`, actor, firms.CapMandateRespond, m.rt.Now())
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Handover{}
	for rows.Next() {
		h, err := scanHandover(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, h)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

func (m *Module) getHandover(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "case_id")
	var h Handover
	if err == nil {
		h, err = m.loadHandover(r.Context(), m.rt.Pool, id, false)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, h)
}

type itemInput struct {
	Item          string   `json:"item" schema:"required,enum=KEYS|DOCUMENTS|OPEN_TASKS|BALANCES"`
	State         string   `json:"state" schema:"required,enum=DONE|NOT_APPLICABLE"`
	Note          string   `json:"note,omitempty" schema:"max=1000"`
	EvidenceMedia []ids.ID `json:"evidence_media,omitempty" schema:"maxItems=20"`
}

func (m *Module) handoverEvent(ctx context.Context, h Handover) (events.Envelope, error) {
	return m.rt.Event(ctx, "property_manager.handover.updated.v1", "handover_case", h.ID, map[string]any{"handover_case_id": h.ID, "agreement_id": h.AgreementID, "state": h.State, "residual_until": h.ResidualUntil})
}

func (m *Module) resolveItem(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "case_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in itemInput
	m.rt.Command(w, r, "workspace.handover.item", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		h, err := m.loadHandover(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if h.State != "OPEN" {
			return domainkit.Change{}, apperrors.Conflict("HANDOVER_CLOSED", "The handover is "+h.State+".")
		}
		var items []map[string]any
		_ = json.Unmarshal(h.Items, &items)
		found := false
		for _, it := range items {
			if it["kind"] == in.Item {
				if it["state"] != "PENDING" {
					return domainkit.Change{}, apperrors.Conflict("HANDOVER_ITEM_RESOLVED", "Another decision has already been recorded. Refresh the checklist.")
				}
				it["state"], found = in.State, true
			}
		}
		if !found {
			return domainkit.Change{}, apperrors.InvalidRequest("The handover has no " + in.Item + " item.")
		}
		if err = m.handoverItemReady(ctx, tx, h.AgreementID, in.Item); err != nil {
			return domainkit.Change{}, err
		}
		if err = m.rt.VerifyScannedEvidence(ctx, domainkit.ActorID(ctx), in.EvidenceMedia); err != nil {
			return domainkit.Change{}, err
		}
		raw, _ := json.Marshal(items)
		kind := "ITEM_DONE"
		if in.State == "NOT_APPLICABLE" {
			kind = "ITEM_NOT_APPLICABLE"
		}
		media := in.EvidenceMedia
		if media == nil {
			media = []ids.ID{}
		}
		if _, err = tx.Exec(ctx, `UPDATE handover_cases SET items=$2,version=version+1,updated_at=now() WHERE id=$1`, id, raw); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO handover_events(id,handover_case_id,kind,item,note,evidence_media,actor_id) VALUES($1,$2,$3,$4,$5,$6,$7)`, ids.New(), id, kind, in.Item, nullStr(in.Note), media, domainkit.ActorID(ctx)); err != nil {
			return domainkit.Change{}, err
		}
		h, err = m.loadHandover(ctx, tx, id, false)
		return domainkit.Change{Body: h, Audit: &audit.Event{Action: "handover.item_" + strings.ToLower(in.State), TargetType: "handover_case", TargetID: id, Metadata: map[string]any{"item": in.Item}}}, err
	})
}

// agreementMandates selects the source mandates of an agreement as
// (mandate_source, mandate_id) pairs; $1 is the agreement.
const agreementMandates = `SELECT 'OWNER', id FROM owner_mandates WHERE agreement_id=$1 UNION ALL SELECT 'BUSINESS', id FROM mandates WHERE agreement_id=$1`

// handoverItemReady refuses to resolve (done or not applicable) KEYS while a
// key of the agreement is still held, and BALANCES while one of its fees is
// unsettled: Payment settles, PM never waves a balance through.
func (m *Module) handoverItemReady(ctx context.Context, tx pgx.Tx, agreementID ids.ID, item string) error {
	switch item {
	case "OPEN_TASKS":
		var open bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM field_tasks WHERE state NOT IN ('COMPLETED','CANCELLED') AND (mandate_source,mandate_id) IN (`+agreementMandates+`))`, agreementID).Scan(&open); err != nil {
			return err
		}
		if open {
			return apperrors.Conflict("OPEN_TASKS_REMAIN", "Close or cancel the remaining field tasks first.")
		}
	case "KEYS":
		var held int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM key_references WHERE state='IN_CUSTODY' AND (mandate_source, mandate_id) IN (`+agreementMandates+`)`, agreementID).Scan(&held); err != nil {
			return err
		}
		if held > 0 {
			return apperrors.Conflict("KEYS_IN_CUSTODY", "Return, or report lost or compromised, every key held for this agreement first.")
		}
	case "BALANCES":
		var open int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM fee_obligations WHERE agreement_id=$1 AND state IN ('DUE','COLLECTION_PENDING','PENDING_READBACK','DISPUTED','VERIFIED')`, agreementID).Scan(&open); err != nil {
			return err
		}
		if open > 0 {
			return apperrors.Conflict("BALANCES_OPEN", "Fees on this agreement are not settled yet; Payment settles them.")
		}
	}
	return nil
}

type residualInput struct {
	Version *int64    `json:"version,omitempty" schema:"min=1"`
	Until   time.Time `json:"until" schema:"required"`
	Reason  string    `json:"reason" schema:"required,min=3,max=500"`
}

func (m *Module) residual(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "case_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in residualInput
	m.rt.Command(w, r, "workspace.handover.residual", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		h, err := m.loadHandover(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		now := m.rt.Now()
		switch {
		case h.State != "OPEN":
			return domainkit.Change{}, apperrors.Conflict("HANDOVER_CLOSED", "The handover is "+h.State+".")
		case in.Version != nil && *in.Version != h.Version:
			return domainkit.Change{}, apperrors.Conflict("HANDOVER_CHANGED", "Refresh the handover and review the current deadline.")
		case !in.Until.After(now) || in.Until.Sub(now) > 14*24*time.Hour || len(strings.TrimSpace(in.Reason)) < 3:
			return domainkit.Change{}, apperrors.InvalidRequest("Residual work needs a reason and an end within 14 days.")
		}
		if _, err = tx.Exec(ctx, `UPDATE handover_cases SET residual_until=$2,version=version+1,updated_at=now() WHERE id=$1`, id, in.Until); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO handover_events(id,handover_case_id,kind,note,actor_id) VALUES($1,$2,'RESIDUAL_GRANTED',$3,$4)`, ids.New(), id, strings.TrimSpace(in.Reason), domainkit.ActorID(ctx)); err != nil {
			return domainkit.Change{}, err
		}
		if h, err = m.loadHandover(ctx, tx, id, false); err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.handoverEvent(ctx, h)
		return domainkit.Change{Body: h, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "handover.residual_granted", TargetType: "handover_case", TargetID: id, Metadata: map[string]any{"until": in.Until}}}, err
	})
}

func (m *Module) completeHandover(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "case_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	m.rt.Command(w, r, "workspace.handover.complete", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		h, err := m.loadHandover(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if h.State != "OPEN" {
			return domainkit.Change{}, apperrors.Conflict("HANDOVER_CLOSED", "The handover is "+h.State+".")
		}
		var items []struct {
			Kind  string
			State string
		}
		if err = json.Unmarshal(h.Items, &items); err != nil {
			return domainkit.Change{}, err
		}
		resolved := map[string]bool{}
		for _, it := range items {
			resolved[it.Kind] = it.State == "DONE" || it.State == "NOT_APPLICABLE"
		}
		var pending []string
		required := []string{"KEYS", "DOCUMENTS", "OPEN_TASKS", "BALANCES"}
		for _, kind := range required {
			if !resolved[kind] {
				pending = append(pending, kind)
			}
		}
		if len(pending) > 0 {
			return domainkit.Change{}, apperrors.Conflict("HANDOVER_ITEMS_PENDING", "Resolve the remaining items first: "+strings.Join(pending, ", ")+".")
		}
		// A fee, key or task may have changed since the checklist was saved.
		for _, kind := range required {
			if err = m.handoverItemReady(ctx, tx, h.AgreementID, kind); err != nil {
				return domainkit.Change{}, err
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE handover_cases SET state='COMPLETED',completed_at=now(),residual_until=NULL,version=version+1,updated_at=now() WHERE id=$1`, id); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO handover_events(id,handover_case_id,kind,actor_id) VALUES($1,$2,'COMPLETED',$3)`, ids.New(), id, domainkit.ActorID(ctx)); err != nil {
			return domainkit.Change{}, err
		}
		if h, err = m.loadHandover(ctx, tx, id, false); err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.handoverEvent(ctx, h)
		return domainkit.Change{Body: h, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "handover.completed", TargetType: "handover_case", TargetID: id}}, err
	})
}

func nullStr(s string) *string {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return &s
}

// ---- keys ----

// Key is a key or access reference.
type Key struct {
	ID            ids.ID    `json:"id"`
	MandateSource string    `json:"mandate_source"`
	MandateID     ids.ID    `json:"mandate_id"`
	PropertyID    ids.ID    `json:"property_id"`
	Kind          string    `json:"kind"`
	Label         string    `json:"label"`
	ExternalRef   *string   `json:"external_ref"`
	CustodianID   *ids.ID   `json:"custodian_id"`
	State         string    `json:"state"`
	Version       int64     `json:"version"`
	CreatedAt     time.Time `json:"created_at"`
}

const keyCols = `id,mandate_source,mandate_id,property_id,kind,label,external_ref,custodian_id,state,version,created_at`

func scanKey(row pgx.Row) (Key, error) {
	var k Key
	err := row.Scan(&k.ID, &k.MandateSource, &k.MandateID, &k.PropertyID, &k.Kind, &k.Label, &k.ExternalRef, &k.CustodianID, &k.State, &k.Version, &k.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return k, apperrors.NotFound("KEY_NOT_FOUND", "Key reference not found.")
	}
	return k, err
}

type keyInput struct {
	MandateSource string `json:"mandate_source" schema:"required,enum=OWNER|BUSINESS"`
	MandateID     ids.ID `json:"mandate_id" schema:"required"`
	Kind          string `json:"kind" schema:"required,enum=PHYSICAL_KEY|ACCESS_CARD|LOCKBOX|SMART_ACCESS_GRANT|REMOTE_CONTROL"`
	Label         string `json:"label" schema:"required,min=2,max=120"`
	ExternalRef   string `json:"external_ref,omitempty" schema:"max=200"`
}

type transferInput struct {
	ToAccountID ids.ID `json:"to_account_id" schema:"required"`
	Version     int64  `json:"version" schema:"required"`
	Note        string `json:"note,omitempty" schema:"max=500"`
}

type noteInput struct {
	Version int64  `json:"version" schema:"required"`
	Note    string `json:"note,omitempty" schema:"max=500"`
}

// secretLike refuses values that look like codes or PINs: references only.
var secretLike = regexp.MustCompile(`(?i)(^\s*\d{4,8}\s*$|pin|password|passcode|secret|(code|combination)\s*(?:[:=]|(?:is\s+)?\d))`)

func (m *Module) createKey(w http.ResponseWriter, r *http.Request) {
	var in keyInput
	m.rt.Command(w, r, "workspace.key.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		md, err := commands.ResolveMandate(ctx, m.rt, tx, in.MandateSource, in.MandateID, firms.CapInspection)
		if err != nil {
			return domainkit.Change{}, err
		}
		if !md.Live {
			return domainkit.Change{}, apperrors.PermissionDenied(md.NotLiveReason)
		}
		if m.rt.Now().Sub(md.SyncedAt) > commands.FreshFor {
			return domainkit.Change{}, apperrors.Conflict("MANDATE_STALE", "Refresh authority before recording custody.")
		}
		if secretLike.MatchString(in.ExternalRef) || secretLike.MatchString(in.Label) {
			return domainkit.Change{}, apperrors.InvalidRequest("Record a reference only, never a code, PIN or secret.")
		}
		var ref *string
		if s := strings.TrimSpace(in.ExternalRef); s != "" {
			ref = &s
		}
		id, actor := ids.New(), domainkit.ActorID(ctx)
		if _, err = tx.Exec(ctx, `INSERT INTO key_references(id,mandate_source,mandate_id,property_id,kind,label,external_ref,custodian_id,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$8)`,
			id, md.Source, md.ID, md.PropertyID, in.Kind, strings.TrimSpace(in.Label), ref, actor); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO key_custody_events(id,key_id,kind,to_account,actor_id) VALUES($1,$2,'RECEIVED',$3,$3)`, ids.New(), id, actor); err != nil {
			return domainkit.Change{}, err
		}
		k, err := scanKey(tx.QueryRow(ctx, `SELECT `+keyCols+` FROM key_references WHERE id=$1`, id))
		return domainkit.Change{Status: http.StatusCreated, Body: k, Audit: &audit.Event{Action: "key.received", TargetType: "key_reference", TargetID: id}}, err
	})
}

// keyCommand runs fn on a key the actor may handle.
func (m *Module) keyCommand(w http.ResponseWriter, r *http.Request, scope string, in any, version func() int64, fn func(ctx context.Context, tx pgx.Tx, k Key, md commands.Mandate) (string, []events.Envelope, error)) {
	id, err := pathID(r, "key_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	m.rt.Command(w, r, scope, in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		k, err := scanKey(tx.QueryRow(ctx, `SELECT `+keyCols+` FROM key_references WHERE id=$1 FOR UPDATE`, id))
		if err != nil {
			return domainkit.Change{}, err
		}
		md, err := commands.ResolveMandate(ctx, m.rt, tx, k.MandateSource, k.MandateID, firms.CapInspection)
		if err != nil {
			return domainkit.Change{}, apperrors.NotFound("KEY_NOT_FOUND", "Key reference not found.")
		}
		switch {
		case k.Version != version():
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The key reference changed; reload.")
		case k.State != "IN_CUSTODY":
			return domainkit.Change{}, apperrors.Conflict("KEY_NOT_IN_CUSTODY", "The key is "+k.State+".")
		}
		if k.CustodianID == nil || *k.CustodianID != domainkit.ActorID(ctx) {
			return domainkit.Change{}, apperrors.PermissionDenied("Only the current custodian can change custody.")
		}
		var note string
		switch input := in.(type) {
		case *noteInput:
			note = input.Note
		case *transferInput:
			note = input.Note
		}
		if secretLike.MatchString(note) {
			return domainkit.Change{}, apperrors.InvalidRequest("Do not include access codes, PINs or secrets in a custody note.")
		}
		action, evs, err := fn(ctx, tx, k, md)
		if err != nil {
			return domainkit.Change{}, err
		}
		k, err = scanKey(tx.QueryRow(ctx, `SELECT `+keyCols+` FROM key_references WHERE id=$1`, id))
		return domainkit.Change{Body: k, Events: evs, Audit: &audit.Event{Action: "key." + action, TargetType: "key_reference", TargetID: id}}, err
	})
}

func (m *Module) transferKey(w http.ResponseWriter, r *http.Request) {
	var in transferInput
	m.keyCommand(w, r, "workspace.key.transfer", &in, func() int64 { return in.Version }, func(ctx context.Context, tx pgx.Tx, k Key, md commands.Mandate) (string, []events.Envelope, error) {
		if !md.Live {
			return "", nil, apperrors.PermissionDenied(md.NotLiveReason)
		}
		if in.ToAccountID == domainkit.ActorID(ctx) {
			return "", nil, apperrors.InvalidRequest("Choose a different custodian.")
		}
		if m.rt.Now().Sub(md.SyncedAt) > commands.FreshFor {
			return "", nil, apperrors.Conflict("MANDATE_STALE", "Refresh authority before transferring custody.")
		}
		// The source contact for a firm may since have left or lost property access.
		allowed := md.FirmID == nil && in.ToAccountID == md.ManagerAccountID
		if md.FirmID != nil {
			d, err := firms.Authorize(ctx, tx, *md.FirmID, in.ToAccountID, firms.CapInspection, &firms.MandateRef{Source: md.Source, ID: md.ID}, m.rt.Now())
			if err != nil {
				return "", nil, err
			}
			allowed = d.Allowed
		}
		if !allowed {
			return "", nil, apperrors.Unprocessable("CUSTODIAN_NOT_IN_SCOPE", "Keys pass only to someone within scope on this mandate.")
		}
		if md.Source == "OWNER" {
			payload := map[string]any{"key_id": k.ID.String(), "to": in.ToAccountID.String(), "version": k.Version}
			var approved bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM delegated_commands WHERE action='ACCESS_KEY_TRANSFER' AND mandate_source='OWNER'
			AND mandate_id=$1 AND property_id=$2 AND source_assignment_id=$3 AND actor_account_id=$4 AND state='COMMITTED' AND approval_request_id IS NOT NULL AND digest=$5
			AND permission_version=$6 AND membership_version IS NOT DISTINCT FROM $7 AND firm_id IS NOT DISTINCT FROM $8 AND result->>'state'='APPROVED_BY_OWNER'
            AND result->>'key_id'=$9 AND result->>'to'=$10 AND 'access.grant'=ANY($11::text[]))`, md.ID, k.PropertyID, md.AssignmentID, domainkit.ActorID(ctx),
				commands.Digest("ACCESS_KEY_TRANSFER", md.AssignmentID, payload), md.PermissionVersion, md.MembershipVersion, md.FirmID, k.ID.String(), in.ToAccountID.String(), md.Capabilities).Scan(&approved); err != nil {
				return "", nil, err
			}
			if !approved {
				return "", nil, apperrors.Conflict("APPROVAL_REQUIRED", "Record owner approval for this exact key and recipient first.")
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE key_references SET custodian_id=$2,version=version+1,updated_at=now() WHERE id=$1`, k.ID, in.ToAccountID); err != nil {
			return "", nil, err
		}
		_, err := tx.Exec(ctx, `INSERT INTO key_custody_events(id,key_id,kind,from_account,to_account,note,actor_id) VALUES($1,$2,'TRANSFERRED',$3,$4,$5,$6)`, ids.New(), k.ID, k.CustodianID, in.ToAccountID, nullStr(in.Note), domainkit.ActorID(ctx))
		return "transferred", nil, err
	})
}

func (m *Module) returnKey(w http.ResponseWriter, r *http.Request) {
	var in noteInput
	m.keyCommand(w, r, "workspace.key.return", &in, func() int64 { return in.Version }, func(ctx context.Context, tx pgx.Tx, k Key, md commands.Mandate) (string, []events.Envelope, error) {
		if _, err := tx.Exec(ctx, `UPDATE key_references SET state='RETURNED',custodian_id=NULL,version=version+1,updated_at=now() WHERE id=$1`, k.ID); err != nil {
			return "", nil, err
		}
		_, err := tx.Exec(ctx, `INSERT INTO key_custody_events(id,key_id,kind,from_account,note,actor_id) VALUES($1,$2,'RETURNED',$3,$4,$5)`, ids.New(), k.ID, k.CustodianID, nullStr(in.Note), domainkit.ActorID(ctx))
		return "returned", nil, err
	})
}

func (m *Module) compromisedKey(w http.ResponseWriter, r *http.Request) {
	var in noteInput
	m.keyCommand(w, r, "workspace.key.compromised", &in, func() int64 { return in.Version }, func(ctx context.Context, tx pgx.Tx, k Key, md commands.Mandate) (string, []events.Envelope, error) {
		if _, err := tx.Exec(ctx, `UPDATE key_references SET state='COMPROMISED',version=version+1,updated_at=now() WHERE id=$1`, k.ID); err != nil {
			return "", nil, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO key_custody_events(id,key_id,kind,from_account,note,actor_id) VALUES($1,$2,'COMPROMISED',$3,$4,$5)`, ids.New(), k.ID, k.CustodianID, nullStr(in.Note), domainkit.ActorID(ctx)); err != nil {
			return "", nil, err
		}
		ev, err := m.rt.Event(ctx, "property_manager.key.compromised.v1", "key_reference", k.ID, map[string]any{"key_id": k.ID, "mandate_source": k.MandateSource, "mandate_id": k.MandateID,
			"property_id": k.PropertyID, "kind": k.Kind, "state": "COMPROMISED"})
		if err != nil {
			return "", nil, err
		}
		return "compromised", []events.Envelope{ev}, nil
	})
}

func (m *Module) listKeys(w http.ResponseWriter, r *http.Request) {
	actor := domainkit.ActorID(r.Context())
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT `+keyCols+` FROM key_references k WHERE custodian_id=$1 OR created_by=$1
		OR (state='RETURNED' AND EXISTS (SELECT 1 FROM key_custody_events e WHERE e.key_id=k.id AND e.kind='RETURNED' AND e.from_account=$1 AND e.actor_id=$1))
		ORDER BY created_at DESC, id DESC LIMIT 200`, actor)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Key{}
	for rows.Next() {
		k, err := scanKey(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, k)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows.Close()
	// Being the original recorder is not continuing authority after staff removal.
	valid := map[firms.MandateRef]ids.ID{}
	visible := out[:0]
	for _, k := range out {
		ref := firms.MandateRef{Source: k.MandateSource, ID: k.MandateID}
		property, seen := valid[ref]
		if !seen {
			md, e := commands.ResolveMandate(r.Context(), m.rt, m.rt.Pool, k.MandateSource, k.MandateID, firms.CapInspection)
			if e != nil {
				var ae *apperrors.Error
				if !errors.As(e, &ae) || (ae.Status != 403 && ae.Status != 404) {
					domainkit.Fail(w, r, e)
					return
				}
				valid[ref] = property
				continue
			}
			property = md.PropertyID
			valid[ref] = property
		}
		if property == k.PropertyID {
			visible = append(visible, k)
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"items": visible})
}

// ---- privacy and closure ----

// obligations lists what keeps an account from being erased or closed.
func (m *Module) obligations(ctx context.Context, q commands.Querier, account ids.ID) ([]string, error) {
	var holds, mandates, fees, handovers int
	if err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM legal_holds WHERE account_id=$1 AND active),
		(SELECT count(*) FROM owner_mandates WHERE manager_account_id=$1 AND owner_status IN ('PROPOSED','ACCEPTED','ACTIVE','EXPIRING','SUSPENDED'))+(SELECT count(*) FROM mandates WHERE manager_account_id=$1 AND state IN ('OFFERED','ACTIVE','SUSPENDED')),
		(SELECT count(*) FROM fee_obligations WHERE manager_owner_type='ACCOUNT' AND manager_owner_id=$1 AND state IN ('DUE','COLLECTION_PENDING','PENDING_READBACK','DISPUTED','VERIFIED')),
		(SELECT count(*) FROM handover_cases WHERE manager_owner_type='ACCOUNT' AND manager_owner_id=$1 AND state='OPEN')`, account).Scan(&holds, &mandates, &fees, &handovers); err != nil {
		return nil, err
	}
	var out []string
	if holds > 0 {
		out = append(out, "LEGAL_HOLD")
	}
	if mandates > 0 {
		out = append(out, "OPEN_MANDATES")
	}
	if fees > 0 {
		out = append(out, "OPEN_FEES")
	}
	if handovers > 0 {
		out = append(out, "OPEN_HANDOVERS")
	}
	return out, nil
}

type closureInput struct {
	Reason string `json:"reason,omitempty" schema:"max=500"`
}

// requestClosure closes the account when nothing is open: access ends
// (sessions revoked) and records are retained for their retention period.
func (m *Module) requestClosure(w http.ResponseWriter, r *http.Request) {
	var in closureInput
	m.rt.Command(w, r, "workspace.account.closure", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		blockers, err := m.obligations(ctx, tx, actor)
		if err != nil {
			return domainkit.Change{}, err
		}
		raw, _ := json.Marshal(blockers)
		if blockers == nil {
			raw = []byte("[]")
		}
		id := ids.New()
		state := "CLOSED"
		if len(blockers) > 0 {
			state = "BLOCKED"
		} else {
			if m.stepUp == nil {
				return domainkit.Change{}, apperrors.New(http.StatusForbidden, "STEP_UP_REQUIRED", "Confirm your identity before closing your account.")
			}
			if err = m.stepUp(ctx); err != nil {
				return domainkit.Change{}, err
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE account_closures SET state='CANCELLED' WHERE account_id=$1 AND state='BLOCKED'`, actor); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO account_closures(id,account_id,state,blockers,reason,closed_at) VALUES($1,$2,$3,$4,$5,CASE WHEN $3='CLOSED' THEN now() END)`, id, actor, state, raw, nullStr(in.Reason)); err != nil {
			return domainkit.Change{}, err
		}
		if state == "CLOSED" {
			if err = m.rt.Accounts.SetStatus(ctx, tx, actor, "SUSPENDED"); err != nil {
				return domainkit.Change{}, err
			}
		}
		status := http.StatusCreated
		body := map[string]any{"id": id, "state": state, "blockers": blockers, "retention": "Records are retained for their legal retention period; access ends now."}
		if state == "BLOCKED" {
			return domainkit.Change{}, apperrors.Conflict("CLOSURE_BLOCKED", "The account cannot close yet: "+strings.Join(blockers, ", ")+".")
		}
		return domainkit.Change{Status: status, Body: body, Audit: &audit.Event{Action: "account.closed", TargetType: "account", TargetID: actor}}, nil
	})
}

// ---- legal holds (Admin / Compliance) ----

type legalHoldInput struct {
	AccountID ids.ID `json:"account_id" schema:"required"`
	Reason    string `json:"reason" schema:"required,min=3,max=500"`
}

type releaseInput struct {
	Reason string `json:"reason" schema:"required,min=3,max=500"`
}

// adminCaller admits only admin-service; it returns the placing reference.
func adminCaller(ctx context.Context) (string, error) {
	p, ok := serviceauth.PrincipalFrom(ctx)
	if !ok {
		return "", apperrors.AuthenticationRequired()
	}
	if p.Service != platform.AdminService {
		return "", apperrors.PermissionDenied("Only admin-service places or releases legal holds.")
	}
	ref := string(p.Service)
	if !p.Delegation.ActorID.IsZero() {
		ref += ":" + p.Delegation.ActorID.String()
	}
	return ref, nil
}

func (m *Module) placeHold(w http.ResponseWriter, r *http.Request) {
	var in legalHoldInput
	m.rt.Command(w, r, "workspace.legal_hold.place", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		by, err := adminCaller(ctx)
		if err != nil {
			return domainkit.Change{}, err
		}
		var exists bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM domain_accounts WHERE id=$1)`, in.AccountID).Scan(&exists); err != nil {
			return domainkit.Change{}, err
		}
		if !exists {
			return domainkit.Change{}, apperrors.NotFound("ACCOUNT_NOT_FOUND", "Account not found.")
		}
		id := ids.New()
		if _, err = tx.Exec(ctx, `INSERT INTO legal_holds(id,account_id,reason,placed_by) VALUES($1,$2,$3,$4)`, id, in.AccountID, strings.TrimSpace(in.Reason), by); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: map[string]any{"id": id, "account_id": in.AccountID, "active": true, "placed_by": by},
			Audit: &audit.Event{Action: "legal_hold.placed", TargetType: "account", TargetID: in.AccountID, Metadata: map[string]any{"hold_id": id, "reason": in.Reason}}}, nil
	})
}

func (m *Module) releaseHold(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "hold_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in releaseInput
	m.rt.Command(w, r, "workspace.legal_hold.release", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if _, err := adminCaller(ctx); err != nil {
			return domainkit.Change{}, err
		}
		var account ids.ID
		err := tx.QueryRow(ctx, `UPDATE legal_holds SET active=false,released_at=now() WHERE id=$1 AND active RETURNING account_id`, id).Scan(&account)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("LEGAL_HOLD_NOT_FOUND", "No active legal hold with this id.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: map[string]any{"id": id, "account_id": account, "active": false},
			Audit: &audit.Event{Action: "legal_hold.released", TargetType: "account", TargetID: account, Metadata: map[string]any{"hold_id": id, "reason": in.Reason}}}, nil
	})
}

// ---- preferences ----

type QuietHours struct {
	Start string `json:"start" schema:"required,pattern=^([01][0-9]|2[0-3]):[0-5][0-9]$"`
	End   string `json:"end" schema:"required,pattern=^([01][0-9]|2[0-3]):[0-5][0-9]$"`
}
type preferencesInput struct {
	Locale        string          `json:"locale" schema:"required,pattern=^[a-z]{2}(-[A-Z]{2})?$"`
	Timezone      string          `json:"timezone" schema:"required,max=64"`
	Channels      []string        `json:"channels" schema:"required,maxItems=4"`
	QuietHours    *QuietHours     `json:"quiet_hours,omitempty"`
	Accessibility json.RawMessage `json:"accessibility,omitempty"`
	Version       int64           `json:"version"`
}

func (m *Module) getPreferences(w http.ResponseWriter, r *http.Request) {
	var raw []byte
	err := m.rt.Pool.QueryRow(r.Context(), `SELECT jsonb_build_object('locale',locale,'timezone',timezone,'channels',channels,'quiet_hours',quiet_hours,'accessibility',accessibility,'version',version)
		FROM account_preferences WHERE account_id=$1`, domainkit.ActorID(r.Context())).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		domainkit.Data(w, http.StatusOK, map[string]any{"locale": "en-NG", "timezone": "Africa/Lagos", "channels": []string{"EMAIL", "IN_APP"}, "accessibility": map[string]any{}, "version": 0})
		return
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, json.RawMessage(raw))
}

func (m *Module) putPreferences(w http.ResponseWriter, r *http.Request) {
	var in preferencesInput
	m.rt.Command(w, r, "workspace.preferences", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if _, err := time.LoadLocation(in.Timezone); err != nil {
			return domainkit.Change{}, apperrors.InvalidRequest("timezone must be an IANA zone.")
		}
		if in.QuietHours != nil {
			start, err1 := time.Parse("15:04", in.QuietHours.Start)
			end, err2 := time.Parse("15:04", in.QuietHours.End)
			if err1 != nil || err2 != nil || start.Equal(end) || len(in.QuietHours.Start) != 5 || len(in.QuietHours.End) != 5 {
				return domainkit.Change{}, apperrors.InvalidRequest("Choose distinct start and end times in 24-hour HH:MM format.")
			}
		}
		seen := map[string]bool{}
		for _, c := range in.Channels {
			if seen[c] {
				return domainkit.Change{}, apperrors.InvalidRequest("Each notification channel may appear only once.")
			}
			seen[c] = true
			if !slices.Contains([]string{"EMAIL", "IN_APP", "SMS", "WHATSAPP"}, c) {
				return domainkit.Change{}, apperrors.InvalidRequest("channels are EMAIL, IN_APP, SMS or WHATSAPP.")
			}
		}
		acc := in.Accessibility
		if len(acc) == 0 {
			acc = []byte("{}")
		}
		var quiet any
		if in.QuietHours != nil {
			quiet = in.QuietHours
		}
		tag, err := tx.Exec(ctx, `INSERT INTO account_preferences(account_id,locale,timezone,channels,quiet_hours,accessibility) VALUES($1,$2,$3,$4,$5,$6)
			ON CONFLICT (account_id) DO UPDATE SET locale=EXCLUDED.locale,timezone=EXCLUDED.timezone,channels=EXCLUDED.channels,quiet_hours=EXCLUDED.quiet_hours,accessibility=EXCLUDED.accessibility,
			version=account_preferences.version+1,updated_at=now() WHERE account_preferences.version=$7`, domainkit.ActorID(ctx), in.Locale, in.Timezone, in.Channels, quiet, []byte(acc), in.Version)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() == 0 {
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "Preferences changed; reload.")
		}
		return domainkit.Change{Body: map[string]any{"locale": in.Locale, "timezone": in.Timezone, "channels": in.Channels, "version": in.Version + 1}}, nil
	})
}

// ---- insurance incidents ----

type incidentInput struct {
	MandateSource string    `json:"mandate_source" schema:"required,enum=OWNER|BUSINESS"`
	MandateID     ids.ID    `json:"mandate_id" schema:"required"`
	IncidentType  string    `json:"incident_type" schema:"required,enum=WATER_DAMAGE|FIRE|THEFT|STORM|ACCIDENTAL_DAMAGE|LIABILITY|OTHER"`
	OccurredAt    time.Time `json:"occurred_at" schema:"required"`
	Description   string    `json:"description" schema:"required,min=3,max=4000"`
	PolicyRef     string    `json:"policy_ref,omitempty" schema:"max=120"`
	EvidenceMedia []ids.ID  `json:"evidence_media,omitempty" schema:"maxItems=50"`
}

type evidenceInput struct {
	EvidenceMedia []ids.ID `json:"evidence_media" schema:"required,maxItems=50"`
	ClaimRef      string   `json:"claim_ref,omitempty" schema:"max=120"`
}

func (m *Module) createIncident(w http.ResponseWriter, r *http.Request) {
	var in incidentInput
	m.rt.Command(w, r, "workspace.incident.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		md, err := commands.ResolveMandate(ctx, m.rt, tx, in.MandateSource, in.MandateID, firms.CapInspection)
		if err != nil {
			return domainkit.Change{}, err
		}
		if !md.Live {
			return domainkit.Change{}, apperrors.PermissionDenied(md.NotLiveReason)
		}
		if in.OccurredAt.After(m.rt.Now().Add(5 * time.Minute)) {
			return domainkit.Change{}, apperrors.InvalidRequest("occurred_at cannot be in the future.")
		}
		if err = m.rt.VerifyScannedEvidence(ctx, domainkit.ActorID(ctx), in.EvidenceMedia); err != nil {
			return domainkit.Change{}, err
		}
		media := in.EvidenceMedia
		if media == nil {
			media = []ids.ID{}
		}
		id := ids.New()
		if _, err = tx.Exec(ctx, `INSERT INTO insurance_incidents(id,mandate_source,mandate_id,property_id,incident_type,occurred_at,description,policy_ref,evidence_media,reported_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			id, md.Source, md.ID, md.PropertyID, in.IncidentType, in.OccurredAt, strings.TrimSpace(in.Description), nullStr(in.PolicyRef), media, domainkit.ActorID(ctx)); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: m.incident(ctx, tx, id), Audit: &audit.Event{Action: "incident.reported", TargetType: "insurance_incident", TargetID: id}}, nil
	})
}

func (m *Module) incident(ctx context.Context, q commands.Querier, id ids.ID) json.RawMessage {
	var raw []byte
	_ = q.QueryRow(ctx, `SELECT jsonb_build_object('id',id,'mandate_source',mandate_source,'mandate_id',mandate_id,'property_id',property_id,'incident_type',incident_type,'occurred_at',occurred_at,
		'description',description,'policy_ref',policy_ref,'claim_ref',claim_ref,'evidence_media',evidence_media,'state',state,'version',version,
		'settlement','Insurer outcomes are recorded by the insurer or the property source, never by PM.') FROM insurance_incidents WHERE id=$1`, id).Scan(&raw)
	return raw
}

func (m *Module) addIncidentEvidence(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "incident_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in evidenceInput
	m.rt.Command(w, r, "workspace.incident.evidence", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var source string
		var mandate ids.ID
		if err := tx.QueryRow(ctx, `SELECT mandate_source,mandate_id FROM insurance_incidents WHERE id=$1 FOR UPDATE`, id).Scan(&source, &mandate); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, apperrors.NotFound("INCIDENT_NOT_FOUND", "Incident not found.")
			}
			return domainkit.Change{}, err
		}
		if md, err := commands.ResolveMandate(ctx, m.rt, tx, source, mandate, firms.CapInspection); err != nil || !md.Live {
			return domainkit.Change{}, apperrors.NotFound("INCIDENT_NOT_FOUND", "Incident not found.")
		}
		if len(in.EvidenceMedia) == 0 {
			return domainkit.Change{}, apperrors.InvalidRequest("evidence_media is required.")
		}
		if err := m.rt.VerifyScannedEvidence(ctx, domainkit.ActorID(ctx), in.EvidenceMedia); err != nil {
			return domainkit.Change{}, err
		}
		state := "EVIDENCE_SUBMITTED"
		if strings.TrimSpace(in.ClaimRef) != "" {
			state = "CLAIM_LODGED_EXTERNALLY"
		}
		if _, err := tx.Exec(ctx, `UPDATE insurance_incidents SET evidence_media=evidence_media||$2,claim_ref=coalesce($3,claim_ref),state=$4,version=version+1,updated_at=now() WHERE id=$1`,
			id, in.EvidenceMedia, nullStr(in.ClaimRef), state); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: m.incident(ctx, tx, id), Audit: &audit.Event{Action: "incident.evidence_added", TargetType: "insurance_incident", TargetID: id}}, nil
	})
}

func (m *Module) listIncidents(w http.ResponseWriter, r *http.Request) {
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT id FROM insurance_incidents WHERE reported_by=$1 ORDER BY created_at DESC LIMIT 200`, domainkit.ActorID(r.Context()))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var list []ids.ID
	for rows.Next() {
		var id ids.ID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			domainkit.Fail(w, r, err)
			return
		}
		list = append(list, id)
	}
	rows.Close()
	out := []json.RawMessage{}
	for _, id := range list {
		out = append(out, m.incident(r.Context(), m.rt.Pool, id))
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}
