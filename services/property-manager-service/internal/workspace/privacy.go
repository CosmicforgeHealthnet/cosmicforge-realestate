package workspace

// Privacy (spec §16, S16-03). Access and export requests are answered by the
// worker with a PDF of the manager's own PM records (third parties' details
// are left out), stored in the Media service and downloaded through a
// short-lived Media URL. Rectification, restriction and erasure are reviewed
// by Admin (a PRIVACY_REQUEST case) and applied back through the admin-only
// decision route: restriction withdraws the public profile; erasure is
// refused while a legal hold or an open obligation exists and otherwise
// anonymises the account and profile, ends every session and closes the
// account, while records under retention are kept. The consent register is
// append-only; withdrawing consent to profile publication withdraws the
// published profile at once.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/admincases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/documents"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/notify"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// TemplatePrivacyUpdated is the notification-service template for a privacy
// request's progress (variables: request_ref, status).
const TemplatePrivacyUpdated = "manager.privacy_request_updated"

// ConsentPurposes are the purposes the register records.
var ConsentPurposes = []string{"PROFILE_PUBLICATION", "MARKETING_COMMUNICATIONS", "PRODUCT_ANALYTICS"}

type privacyInput struct {
	Kind    string `json:"kind" schema:"required,enum=ACCESS|EXPORT|RECTIFICATION|RESTRICTION|ERASURE"`
	Details string `json:"details,omitempty" schema:"max=2000"`
}

type privacyDecisionInput struct {
	Decision string `json:"decision" schema:"required,enum=APPROVED|REJECTED"`
	Note     string `json:"note,omitempty" schema:"max=2000"`
}

type consentInput struct {
	Purpose string `json:"purpose" schema:"required,enum=PROFILE_PUBLICATION|MARKETING_COMMUNICATIONS|PRODUCT_ANALYTICS"`
	Granted bool   `json:"granted"`
}

const privacyCols = `jsonb_build_object('id',id,'kind',kind,'state',state,'reason_code',reason_code,'due_at',due_at,'document_state',document_state,
	'decision_note',decision_note,'decided_at',decided_at,'fulfilled_at',fulfilled_at,'version',version,'created_at',created_at)`

func (m *Module) createPrivacy(w http.ResponseWriter, r *http.Request) {
	var in privacyInput
	m.rt.Command(w, r, "workspace.privacy.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		var open bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM privacy_requests WHERE account_id=$1 AND kind=$2 AND state IN ('RECEIVED','IN_REVIEW'))`, actor, in.Kind).Scan(&open); err != nil {
			return domainkit.Change{}, err
		}
		if open {
			return domainkit.Change{}, apperrors.Conflict("PRIVACY_REQUEST_OPEN", "A request of this kind is already in progress.")
		}
		state, reason := "IN_REVIEW", ""
		var document *string
		switch in.Kind {
		case "ACCESS", "EXPORT":
			pending := "PENDING"
			state, document = "RECEIVED", &pending
		case "ERASURE":
			blockers, err := m.obligations(ctx, tx, actor)
			if err != nil {
				return domainkit.Change{}, err
			}
			switch {
			case slices.Contains(blockers, "LEGAL_HOLD"):
				state, reason = "BLOCKED_LEGAL_HOLD", "LEGAL_HOLD"
			case len(blockers) > 0:
				state, reason = "BLOCKED_OBLIGATIONS", strings.Join(blockers, ",")
			}
		}
		id := ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO privacy_requests(id,account_id,kind,details,state,reason_code,due_at,document_state) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
			id, actor, in.Kind, nullStr(in.Details), state, nullStr(reason), m.rt.Now().Add(30*24*time.Hour), document); err != nil {
			return domainkit.Change{}, err
		}
		if state == "IN_REVIEW" {
			if err := admincases.Enqueue(ctx, tx, admincases.Request{Kind: "PRIVACY_REQUEST", Reference: "privacy_request:" + id.String(),
				Title: "Manager privacy request: " + strings.ToLower(in.Kind), Summary: strings.TrimSpace(in.Details), SubjectAccountID: &actor,
				Attributes: map[string]any{"kind": in.Kind}}); err != nil {
				return domainkit.Change{}, err
			}
		}
		return domainkit.Change{Status: http.StatusCreated, Body: map[string]any{"id": id, "kind": in.Kind, "state": state, "reason_code": nullStr(reason), "document_state": document},
			Audit: &audit.Event{Action: "privacy.requested", TargetType: "privacy_request", TargetID: id, Metadata: map[string]any{"kind": in.Kind, "state": state}}}, nil
	})
}

func (m *Module) listPrivacy(w http.ResponseWriter, r *http.Request) {
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT `+privacyCols+` FROM privacy_requests WHERE account_id=$1 ORDER BY created_at DESC LIMIT 100`, domainkit.ActorID(r.Context()))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []json.RawMessage{}
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, raw)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

// privacyDocument issues a short-lived download URL for the actor's own
// fulfilled access or export request.
func (m *Module) privacyDocument(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "request_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	var state *string
	var media *ids.ID
	err = m.rt.Pool.QueryRow(ctx, `SELECT document_state,document_media_id FROM privacy_requests WHERE id=$1 AND account_id=$2`, id, domainkit.ActorID(ctx)).Scan(&state, &media)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		err = apperrors.NotFound("PRIVACY_REQUEST_NOT_FOUND", "Privacy request not found.")
	case err == nil && state == nil:
		err = apperrors.NotFound("DOCUMENT_NOT_FOUND", "Only access and export requests produce a document.")
	case err == nil && (*state != "READY" || media == nil):
		err = apperrors.Conflict("DOCUMENT_NOT_READY", "The document is "+strings.ToLower(*state)+".")
	}
	var download map[string]any
	if err == nil {
		download, err = documents.DownloadURL(ctx, m.rt, *media, "PRIVACY_EXPORT")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"request_id": id, "state": *state, "media_id": media, "download": download})
}

// decidePrivacy applies Admin's decision on a reviewed request.
func (m *Module) decidePrivacy(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "request_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in privacyDecisionInput
	m.rt.Command(w, r, "workspace.privacy.decide", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		by, err := adminCaller(ctx)
		if err != nil {
			return domainkit.Change{}, err
		}
		var account ids.ID
		var kind, state string
		err = tx.QueryRow(ctx, `SELECT account_id,kind,state FROM privacy_requests WHERE id=$1 FOR UPDATE`, id).Scan(&account, &kind, &state)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("PRIVACY_REQUEST_NOT_FOUND", "Privacy request not found.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if state != "IN_REVIEW" {
			return domainkit.Change{}, apperrors.Conflict("PRIVACY_REQUEST_DECIDED", "The request is "+state+".")
		}
		to, reason := "REJECTED", ""
		var evs []events.Envelope
		if in.Decision == "APPROVED" {
			to = "FULFILLED"
			switch kind {
			case "RESTRICTION":
				if evs, err = m.withdrawProfile(ctx, tx, account, "PRIVACY_RESTRICTION", false); err != nil {
					return domainkit.Change{}, err
				}
			case "ERASURE":
				blockers, err := m.obligations(ctx, tx, account)
				if err != nil {
					return domainkit.Change{}, err
				}
				switch {
				case slices.Contains(blockers, "LEGAL_HOLD"):
					to, reason = "BLOCKED_LEGAL_HOLD", "LEGAL_HOLD"
				case len(blockers) > 0:
					to, reason = "BLOCKED_OBLIGATIONS", strings.Join(blockers, ",")
				default:
					if evs, err = m.erase(ctx, tx, account); err != nil {
						return domainkit.Change{}, err
					}
				}
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE privacy_requests SET state=$2,reason_code=$3,decided_by=$4,decision_note=$5,decided_at=now(),
			fulfilled_at=CASE WHEN $2='FULFILLED' THEN now() END,version=version+1,updated_at=now() WHERE id=$1`, id, to, nullStr(reason), by, nullStr(in.Note)); err != nil {
			return domainkit.Change{}, err
		}
		if !(kind == "ERASURE" && to == "FULFILLED") { // an erased account has no address left to notify
			if err = notify.Enqueue(ctx, tx, account, TemplatePrivacyUpdated, map[string]string{"request_ref": id.String(), "status": to}, "privacy:"+id.String()+":"+to); err != nil {
				return domainkit.Change{}, err
			}
		}
		return domainkit.Change{Body: map[string]any{"id": id, "kind": kind, "state": to, "reason_code": nullStr(reason)}, Events: evs,
			Audit: &audit.Event{Action: "privacy." + strings.ToLower(to), TargetType: "privacy_request", TargetID: id, Metadata: map[string]any{"kind": kind, "decided_by": by, "reason_code": reason}}}, nil
	})
}

// withdrawProfile pauses the account's published profile (a restricted one
// stays restricted); erase also removes its public details.
func (m *Module) withdrawProfile(ctx context.Context, tx pgx.Tx, account ids.ID, reason string, erase bool) ([]events.Envelope, error) {
	var id ids.ID
	var was string
	err := tx.QueryRow(ctx, `SELECT id,state FROM manager_profiles WHERE owner_type='ACCOUNT' AND owner_id=$1 FOR UPDATE`, account).Scan(&id, &was)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, `UPDATE manager_profiles SET state=CASE WHEN state IN ('PUBLISHED','REVIEW') THEN 'PAUSED' ELSE state END,
		display_name=CASE WHEN $2 THEN 'Erased manager' ELSE display_name END, bio=CASE WHEN $2 THEN '' ELSE bio END,
		logo_media_id=CASE WHEN $2 THEN NULL ELSE logo_media_id END, version=version+1, updated_at=now() WHERE id=$1`, id, erase); err != nil {
		return nil, err
	}
	if was != "PUBLISHED" {
		return nil, nil
	}
	ev, err := m.rt.Event(ctx, "property_manager.profile.withdrawn.v1", "manager_profile", id, map[string]any{"profile_id": id, "state": "PAUSED", "reason": reason})
	if err != nil {
		return nil, err
	}
	return []events.Envelope{ev}, nil
}

// erase anonymises the account and its profile, ends every session and
// closes the account. Records under retention (agreements, fees, audit)
// keep their references to the now anonymous account.
func (m *Module) erase(ctx context.Context, tx pgx.Tx, account ids.ID) ([]events.Envelope, error) {
	evs, err := m.withdrawProfile(ctx, tx, account, "ACCOUNT_ERASED", true)
	if err != nil {
		return nil, err
	}
	stmts := []string{
		`UPDATE domain_accounts SET email='erased-'||id::text||'@erased.invalid',display_name='Erased account',status='CLOSED',version=version+1,updated_at=now() WHERE id=$1`,
		`UPDATE auth_sessions SET revoked_at=now(),revoke_reason='ACCOUNT_ERASED' WHERE account_id=$1 AND revoked_at IS NULL`,
		`UPDATE notification_requests SET variables='{}'::jsonb,updated_at=now() WHERE account_id=$1`,
	}
	for _, s := range stmts {
		if _, err = tx.Exec(ctx, s, account); err != nil {
			return nil, err
		}
	}
	return evs, nil
}

// ---- consent register ----

func (m *Module) consents(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, account ids.ID) ([]map[string]any, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (purpose) purpose,granted,source,created_at FROM account_consents WHERE account_id=$1 ORDER BY purpose,created_at DESC,id DESC`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	current := map[string]map[string]any{}
	for rows.Next() {
		var purpose, source string
		var granted bool
		var at time.Time
		if err = rows.Scan(&purpose, &granted, &source, &at); err != nil {
			return nil, err
		}
		current[purpose] = map[string]any{"purpose": purpose, "granted": granted, "source": source, "recorded_at": at}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(ConsentPurposes))
	for _, p := range ConsentPurposes {
		if c, ok := current[p]; ok {
			out = append(out, c)
		} else {
			out = append(out, map[string]any{"purpose": p, "granted": false, "source": nil, "recorded_at": nil})
		}
	}
	return out, nil
}

func (m *Module) listConsents(w http.ResponseWriter, r *http.Request) {
	out, err := m.consents(r.Context(), m.rt.Pool, domainkit.ActorID(r.Context()))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

func (m *Module) recordConsent(w http.ResponseWriter, r *http.Request) {
	var in consentInput
	m.rt.Command(w, r, "workspace.consent.record", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		if _, err := tx.Exec(ctx, `INSERT INTO account_consents(id,account_id,purpose,granted,source) VALUES($1,$2,$3,$4,'ACCOUNT')`, ids.New(), actor, in.Purpose, in.Granted); err != nil {
			return domainkit.Change{}, err
		}
		var evs []events.Envelope
		if in.Purpose == "PROFILE_PUBLICATION" && !in.Granted {
			var err error
			if evs, err = m.withdrawProfile(ctx, tx, actor, "CONSENT_WITHDRAWN", false); err != nil {
				return domainkit.Change{}, err
			}
		}
		out, err := m.consents(ctx, tx, actor)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: map[string]any{"items": out}, Events: evs,
			Audit: &audit.Event{Action: "consent.recorded", TargetType: "account", TargetID: actor, Metadata: map[string]any{"purpose": in.Purpose, "granted": in.Granted}}}, nil
	})
}

// ---- export worker ----

// exportSections are the manager's own records in the export: third
// parties' details (raters, complainants' text, counterparties' contacts)
// are left out.
var exportSections = []struct{ title, sql string }{
	{"Account", `SELECT jsonb_build_object('id',a.id,'email',a.email,'display_name',a.display_name,'status',a.status,'created_at',a.created_at,
		'account_type',p.account_type,'onboarding_state',p.onboarding_state,'locale',p.locale,'timezone',p.timezone) FROM domain_accounts a LEFT JOIN account_profiles p ON p.account_id=a.id WHERE a.id=$1`},
	{"Preferences", `SELECT to_jsonb(x)-'account_id' FROM account_preferences x WHERE account_id=$1`},
	{"Consents", `SELECT jsonb_build_object('purpose',purpose,'granted',granted,'source',source,'recorded_at',created_at) FROM account_consents WHERE account_id=$1 ORDER BY created_at`},
	{"Verifications", `SELECT jsonb_build_object('type',verification_type,'status',status,'decided_at',decided_at,'expires_at',expires_at) FROM verification_refs WHERE account_id=$1 ORDER BY created_at`},
	{"Public profile", `SELECT jsonb_build_object('id',id,'state',state,'display_name',display_name,'bio',bio,'languages',languages,'specialisations',specialisations,'published_at',published_at) FROM manager_profiles WHERE owner_type='ACCOUNT' AND owner_id=$1`},
	{"Firm memberships", `SELECT jsonb_build_object('firm_id',firm_id,'state',state,'is_signatory',is_signatory,'effective_from',effective_from,'effective_to',effective_to) FROM staff_memberships WHERE account_id=$1 ORDER BY created_at`},
	{"Owner mandates", `SELECT jsonb_build_object('id',id,'property_id',property_id,'role_type',role_type,'status',owner_status,'starts_at',starts_at,'ends_at',ends_at) FROM owner_mandates WHERE manager_account_id=$1 ORDER BY created_at`},
	{"Business mandates", `SELECT jsonb_build_object('id',id,'organisation_id',organisation_id,'property_id',property_id,'kind',kind,'state',state,'ends_at',ends_at) FROM mandates WHERE manager_account_id=$1 ORDER BY created_at`},
	{"Management agreements", `SELECT jsonb_build_object('id',id,'source',source,'state',state,'starts_on',starts_on,'ends_on',ends_on) FROM management_agreements WHERE manager_owner_type='ACCOUNT' AND manager_owner_id=$1 ORDER BY created_at`},
	{"Fee obligations", `SELECT jsonb_build_object('id',id,'charge_type',charge_type,'period_start',period_start,'period_end',period_end,'currency',currency,'amount_minor',amount_minor,'state',state) FROM fee_obligations WHERE manager_owner_type='ACCOUNT' AND manager_owner_id=$1 ORDER BY created_at`},
	{"Reports authored", `SELECT jsonb_build_object('id',id,'kind',kind,'state',state,'window_start',window_start,'window_end',window_end,'submitted_at',submitted_at) FROM manager_reports WHERE author_id=$1 ORDER BY created_at`},
	{"Ratings received", `SELECT jsonb_build_object('score',score,'comment',comment,'state',state,'created_at',created_at) FROM manager_ratings WHERE manager_account_id=$1 ORDER BY created_at`},
	{"Complaints decided about the account", `SELECT jsonb_build_object('category',category,'state',state,'restricted',restricted,'created_at',created_at) FROM manager_complaints WHERE manager_account_id=$1 ORDER BY created_at`},
	{"Sessions (latest 50)", `SELECT jsonb_build_object('created_at',created_at,'expires_at',expires_at,'revoked_at',revoked_at,'user_agent',user_agent) FROM auth_sessions WHERE account_id=$1 ORDER BY created_at DESC LIMIT 50`},
	{"Privacy requests", `SELECT jsonb_build_object('id',id,'kind',kind,'state',state,'created_at',created_at) FROM privacy_requests WHERE account_id=$1 ORDER BY created_at`},
}

// exportLines renders the account's records as text lines.
func (m *Module) exportLines(ctx context.Context, request, account ids.ID, kind string) ([]string, error) {
	lines := []string{"CosmicForge Property Manager - personal data " + strings.ToLower(kind), "Request: " + request.String(), "Account: " + account.String(),
		"Generated: " + m.rt.Now().UTC().Format(time.RFC3339), ""}
	for _, s := range exportSections {
		q := s.sql
		if !strings.Contains(q, "LIMIT") {
			q += ` LIMIT 500`
		}
		rows, err := m.rt.Pool.Query(ctx, q, account)
		if err != nil {
			return nil, fmt.Errorf("export %s: %w", s.title, err)
		}
		var items []string
		for rows.Next() {
			var raw []byte
			if err = rows.Scan(&raw); err != nil {
				rows.Close()
				return nil, err
			}
			items = append(items, string(raw))
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return nil, err
		}
		lines = append(lines, fmt.Sprintf("%s (%d)", s.title, len(items)))
		for _, it := range items {
			lines = append(lines, documents.Wrap(it, 95)...)
		}
		lines = append(lines, "")
	}
	return append(lines, "Records held by other CosmicForge services (owner, Business, Payment, Media) are requested from those services."), nil
}

// Sweep renders due access and export documents, uploads them to Media and
// fulfils the request once Media has scanned the document.
func (m *Module) Sweep(ctx context.Context) error {
	if m.rt.Media == nil {
		return nil // Media not configured: requests stay received
	}
	rows, err := m.rt.Pool.Query(ctx, `SELECT id,account_id,kind,document_state,document_media_id FROM privacy_requests WHERE document_state IN ('PENDING','UPLOADED') AND next_attempt_at<=now() ORDER BY next_attempt_at LIMIT 20`)
	if err != nil {
		return err
	}
	type job struct {
		id, account ids.ID
		kind, state string
		media       *ids.ID
	}
	var jobs []job
	for rows.Next() {
		var j job
		if err = rows.Scan(&j.id, &j.account, &j.kind, &j.state, &j.media); err != nil {
			rows.Close()
			return err
		}
		jobs = append(jobs, j)
	}
	rows.Close()
	for _, j := range jobs {
		var err error
		if j.state == "PENDING" {
			err = m.uploadExport(ctx, j.id, j.account, j.kind)
		} else {
			err = m.confirmExport(ctx, j.id, j.account, *j.media)
		}
		if err != nil {
			msg := err.Error()
			if len(msg) > 500 {
				msg = msg[:500]
			}
			_, _ = m.rt.Pool.Exec(ctx, `UPDATE privacy_requests SET attempts=attempts+1,last_error=$2,next_attempt_at=now()+least(interval '1 hour',interval '10 seconds'*power(2,least(attempts,8))),
				document_state=CASE WHEN attempts>=20 THEN 'FAILED' ELSE document_state END,updated_at=now() WHERE id=$1`, j.id, msg)
		}
	}
	return nil
}

func (m *Module) uploadExport(ctx context.Context, id, account ids.ID, kind string) error {
	lines, err := m.exportLines(ctx, id, account, kind)
	if err != nil {
		return err
	}
	media, err := documents.Upload(ctx, m.rt, documents.Doc{OwnerType: "PRIVACY_EXPORT", OwnerID: id, DocumentType: "PRIVACY_EXPORT", Title: "Personal data " + strings.ToLower(kind),
		Filename: "privacy-" + strings.ToLower(kind) + "-" + id.String() + ".pdf", Key: "pm-privacy-export:" + id.String(), Body: documents.RenderPDF(lines)})
	if err != nil {
		return err
	}
	_, err = m.rt.Pool.Exec(ctx, `UPDATE privacy_requests SET document_state='UPLOADED',document_media_id=$2,next_attempt_at=now(),updated_at=now() WHERE id=$1 AND document_state='PENDING'`, id, media)
	return err
}

func (m *Module) confirmExport(ctx context.Context, id, account, media ids.ID) error {
	state, err := documents.Scanned(ctx, m.rt, media)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, m.rt.Pool, func(tx pgx.Tx) error {
		if state == "FAILED" {
			_, err := tx.Exec(ctx, `UPDATE privacy_requests SET document_state='FAILED',last_error='Media rejected the document',updated_at=now() WHERE id=$1`, id)
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE privacy_requests SET document_state='READY',state='FULFILLED',fulfilled_at=now(),version=version+1,updated_at=now() WHERE id=$1 AND document_state='UPLOADED'`, id)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return notify.Enqueue(ctx, tx, account, TemplatePrivacyUpdated, map[string]string{"request_ref": id.String(), "status": "FULFILLED"}, "privacy:"+id.String()+":FULFILLED")
	})
}
