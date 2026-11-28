// Package verification holds a manager's verification references. The
// Verification Service owns each case, its evidence and its decision; this
// service opens cases for its own accounts (identity, licence, insurance
// cover), forwards Media evidence references, requests processing and
// keeps only the status read back with its expiry. Nothing here can mark a
// case verified.
package verification

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

const tag = "01 Profile & Verification"

// Client is the verification-service internal API client.
type Client interface {
	Do(ctx context.Context, req httpx.Request, out any) error
}

// Module is the verification bounded context.
type Module struct {
	rt *domainkit.Runtime
	vc Client
}

// New builds the module; vc nil means verification-service is not configured.
func New(rt *domainkit.Runtime, vc Client) *Module { return &Module{rt: rt, vc: vc} }

// Routes declares the module's HTTP operations.
func (m *Module) Routes() []api.Route {
	return []api.Route{
		{Method: http.MethodGet, Path: "/verification-cases", Audience: api.Actor, Tag: tag, Status: 200, Handler: m.list,
			Summary: "The manager's verification references (status as last read back from verification-service)."},
		{Method: http.MethodPost, Path: "/verification-cases", Audience: api.Actor, Tag: tag, Status: 201, Req: createInput{}, Handler: m.create,
			Summary: "Open a verification case at verification-service: for the signed-in manager IDENTITY, PROFESSIONAL_CREDENTIAL (reference licence:<SCHEME>) or INSURANCE_COVER (reference insurance:<KIND>); for a firm, BUSINESS (KYB) with firm_id (firm.manage). A firm becomes ACTIVE only when its KYB is VERIFIED."},
		{Method: http.MethodGet, Path: "/verification-cases/{id}", Audience: api.Actor, Tag: tag, Status: 200, Handler: m.get,
			Summary: "One verification reference, refreshed live from verification-service."},
		{Method: http.MethodPost, Path: "/verification-cases/{id}/evidence", Audience: api.Actor, Tag: tag, Status: 201, Req: evidenceInput{}, Handler: m.evidence,
			Summary: "Attach an uploaded Media document as evidence (verification-service validates the media and its ownership)."},
		{Method: http.MethodPost, Path: "/verification-cases/{id}/submit", Audience: api.Actor, Tag: tag, Status: 200, Req: versionInput{}, Handler: m.submit,
			Summary: "Submit the case and request processing; the decision is verification-service's and is read back."},
	}
}

// Events declares the event types the module produces.
func (m *Module) Events() []api.Event {
	return []api.Event{{Type: "property_manager.verification.changed.v1", Aggregate: "verification_ref",
		Payload: map[string]any{"account_id": api.UUID, "verification_ref_id": api.UUID, "verification_id": api.UUID,
			"verification_type": api.Enum("IDENTITY", "PROFESSIONAL_CREDENTIAL", "INSURANCE_COVER", "BUSINESS"), "reference": api.Str, "firm_id": map[string]any{"type": []any{"string", "null"}, "format": "uuid"},
			"status":     api.Enum("DRAFT", "SUBMITTED", "PROCESSING", "MANUAL_REVIEW", "VERIFIED", "REJECTED", "EXPIRED"),
			"expires_at": map[string]any{"type": []any{"string", "null"}, "format": "date-time"}},
		Required: []string{"account_id", "verification_ref_id", "verification_type", "status"}}}
}

// Ref is a verification reference.
type Ref struct {
	ID               ids.ID     `json:"id"`
	VerificationType string     `json:"verification_type"`
	Reference        string     `json:"reference"`
	FirmID           *ids.ID    `json:"firm_id"`
	VerificationID   ids.ID     `json:"verification_id"`
	Status           string     `json:"status"`
	ReasonCode       *string    `json:"reason_code"`
	DecidedAt        *time.Time `json:"decided_at"`
	ExpiresAt        *time.Time `json:"expires_at"`
	LastSyncedAt     time.Time  `json:"last_synced_at"`
	Version          int64      `json:"version"`
	CreatedAt        time.Time  `json:"created_at"`
}

const cols = `id,verification_type,reference,firm_id,verification_id,status,reason_code,decided_at,expires_at,last_synced_at,version,created_at`

func scan(row pgx.Row) (Ref, error) {
	var r Ref
	err := row.Scan(&r.ID, &r.VerificationType, &r.Reference, &r.FirmID, &r.VerificationID, &r.Status, &r.ReasonCode, &r.DecidedAt, &r.ExpiresAt, &r.LastSyncedAt, &r.Version, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, apperrors.NotFound("VERIFICATION_REF_NOT_FOUND", "Verification case not found.")
	}
	return r, err
}

// remoteCase is the verification-service Case subset read back.
type remoteCase struct {
	VerificationID   ids.ID     `json:"verification_id"`
	VerificationType string     `json:"verification_type"`
	Status           string     `json:"status"`
	CallerReference  string     `json:"caller_reference"`
	ReasonCode       *string    `json:"reason_code"`
	DecidedAt        *time.Time `json:"decided_at"`
	ExpiresAt        *time.Time `json:"expires_at"`
}

func (m *Module) call(ctx context.Context, method, path, key string, body, out any) error {
	if m.vc == nil {
		return apperrors.New(http.StatusServiceUnavailable, "FEATURE_UNAVAILABLE", "Verification is not configured.")
	}
	var env struct {
		Data remoteCase `json:"data"`
	}
	if err := m.vc.Do(ctx, httpx.Request{Method: method, Path: "/internal/v1/verifications" + path, Body: body, IdempotencyKey: key}, &env); err != nil {
		return httpx.ToAppError(err)
	}
	if rc, ok := out.(*remoteCase); ok {
		*rc = env.Data
	}
	return nil
}

func (m *Module) owned(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id ids.ID, lock bool) (Ref, error) {
	sql := `SELECT ` + cols + ` FROM verification_refs WHERE id=$1 AND account_id=$2`
	if lock {
		sql += ` FOR UPDATE`
	}
	return scan(q.QueryRow(ctx, sql, id, domainkit.ActorID(ctx)))
}

func pathID(r *http.Request) (ids.ID, error) {
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		return ids.Nil, apperrors.InvalidRequest("A canonical identifier is required.")
	}
	return id, nil
}

func (m *Module) list(w http.ResponseWriter, r *http.Request) {
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT `+cols+` FROM verification_refs WHERE account_id=$1 ORDER BY created_at DESC LIMIT 100`, domainkit.ActorID(r.Context()))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Ref{}
	for rows.Next() {
		ref, err := scan(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, ref)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

var references = map[string]*regexp.Regexp{
	"IDENTITY":                regexp.MustCompile(`^$`),
	"PROFESSIONAL_CREDENTIAL": regexp.MustCompile(`^licence:[A-Z][A-Z0-9_]{1,63}$`),
	"INSURANCE_COVER":         regexp.MustCompile(`^insurance:[A-Z][A-Z0-9_]{1,63}$`),
	"BUSINESS":                regexp.MustCompile(`^$`),
}

type createInput struct {
	VerificationType string  `json:"verification_type" schema:"required,enum=IDENTITY|PROFESSIONAL_CREDENTIAL|INSURANCE_COVER|BUSINESS"`
	Reference        string  `json:"reference" schema:"pattern=^((licence|insurance):[A-Z][A-Z0-9_]{1,63})?$"`
	FirmID           *ids.ID `json:"firm_id,omitempty"`
}

func (m *Module) create(w http.ResponseWriter, r *http.Request) {
	var in createInput
	var rc remoteCase
	key := r.Header.Get("Idempotency-Key")
	pre := func(ctx context.Context) error {
		re, ok := references[in.VerificationType]
		if !ok || !re.MatchString(in.Reference) {
			return apperrors.InvalidRequest("verification_type must be IDENTITY, PROFESSIONAL_CREDENTIAL (reference licence:<SCHEME>) or INSURANCE_COVER (reference insurance:<KIND>).")
		}
		account := domainkit.ActorID(ctx)
		subject := map[string]any{"subject_type": "USER", "subject_domain": platform.DomainPropertyManager, "subject_id": account}
		if (in.VerificationType == "BUSINESS") != (in.FirmID != nil) {
			return apperrors.InvalidRequest("firm_id is required for BUSINESS (KYB) and only for it.")
		}
		if in.FirmID != nil {
			mem, err := firms.LiveMember(ctx, m.rt.Pool, *in.FirmID, account, m.rt.Now())
			if err != nil {
				return apperrors.NotFound("FIRM_NOT_FOUND", "Firm not found.")
			}
			if !mem.Has(firms.CapFirmManage) {
				return apperrors.PermissionDenied("Your firm role does not include " + firms.CapFirmManage + ".")
			}
			subject = map[string]any{"subject_type": "BUSINESS", "subject_domain": platform.DomainPropertyManager, "subject_id": *in.FirmID}
		}
		body := map[string]any{"verification_type": in.VerificationType, "subject": subject}
		if in.Reference != "" {
			body["caller_reference"] = in.Reference
		}
		return m.call(ctx, http.MethodPost, "", "pm-verification:"+account.String()+":"+key, body, &rc)
	}
	m.rt.CommandWithPre(w, r, "verification.create", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		account := domainkit.ActorID(ctx)
		if rc.VerificationID.IsZero() || rc.VerificationType != in.VerificationType {
			return domainkit.Change{}, apperrors.Unavailable("verification-service returned an unexpected case.")
		}
		ref := Ref{ID: ids.New(), VerificationType: in.VerificationType, Reference: in.Reference, VerificationID: rc.VerificationID, Status: rc.Status}
		err := tx.QueryRow(ctx, `INSERT INTO verification_refs(id,account_id,verification_type,reference,firm_id,verification_id,status,reason_code,decided_at,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
			ON CONFLICT (verification_id) DO UPDATE SET updated_at=now() RETURNING `+cols, ref.ID, account, ref.VerificationType, ref.Reference, in.FirmID, rc.VerificationID, rc.Status, rc.ReasonCode, rc.DecidedAt, rc.ExpiresAt).
			Scan(&ref.ID, &ref.VerificationType, &ref.Reference, &ref.FirmID, &ref.VerificationID, &ref.Status, &ref.ReasonCode, &ref.DecidedAt, &ref.ExpiresAt, &ref.LastSyncedAt, &ref.Version, &ref.CreatedAt)
		if err != nil {
			return domainkit.Change{}, err
		}
		return m.changed(ctx, tx, account, ref, http.StatusCreated, "verification.opened")
	})
}

type evidenceInput struct {
	MediaID      ids.ID `json:"media_id" schema:"required"`
	EvidenceType string `json:"evidence_type" schema:"required,pattern=^[A-Z][A-Z0-9_]{1,63}$"`
}

var evidenceType = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,63}$`)

func (m *Module) evidence(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in evidenceInput
	var ref Ref
	key := r.Header.Get("Idempotency-Key")
	pre := func(ctx context.Context) error {
		if in.MediaID.ValidateV7() != nil || !evidenceType.MatchString(in.EvidenceType) {
			return apperrors.InvalidRequest("media_id (UUIDv7) and evidence_type (A-Z, 0-9, _) are required.")
		}
		var err error
		if ref, err = m.owned(ctx, m.rt.Pool, id, false); err != nil {
			return err
		}
		if ref.Status != "DRAFT" {
			return apperrors.Conflict("INVALID_TRANSITION", "Evidence can only be attached before submission.")
		}
		return m.call(ctx, http.MethodPost, "/"+ref.VerificationID.String()+"/evidence", "pm-verification-evidence:"+ref.ID.String()+":"+key,
			map[string]any{"media_id": in.MediaID, "evidence_type": in.EvidenceType}, nil)
	}
	m.rt.CommandWithPre(w, r, "verification.evidence", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Status: http.StatusCreated, Body: map[string]any{"verification_ref_id": ref.ID, "media_id": in.MediaID, "evidence_type": in.EvidenceType},
			Audit: &audit.Event{Action: "verification.evidence_attached", TargetType: "verification_ref", TargetID: ref.ID, Metadata: map[string]any{"media_id": in.MediaID, "evidence_type": in.EvidenceType}}}, nil
	})
}

type versionInput struct {
	Version int64 `json:"version" schema:"required"`
}

func (m *Module) submit(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in versionInput
	var rc remoteCase
	key := r.Header.Get("Idempotency-Key")
	pre := func(ctx context.Context) error {
		ref, err := m.owned(ctx, m.rt.Pool, id, false)
		if err != nil {
			return err
		}
		if in.Version != ref.Version {
			return apperrors.Conflict("VERSION_CONFLICT", "The verification case has changed; reload and retry.")
		}
		if ref.Status != "DRAFT" {
			return apperrors.Conflict("INVALID_TRANSITION", "Only a draft case can be submitted.")
		}
		path := "/" + ref.VerificationID.String()
		k := "pm-verification-submit:" + ref.ID.String() + ":" + key
		if err = m.call(ctx, http.MethodPost, path+"/submit", k, nil, nil); err != nil {
			return err
		}
		if err = m.call(ctx, http.MethodPost, path+"/process", k+":process", nil, nil); err != nil {
			return err
		}
		return m.call(ctx, http.MethodGet, path, "", nil, &rc)
	}
	m.rt.CommandWithPre(w, r, "verification.submit", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		ref, err := m.owned(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		ref, _, err = m.apply(ctx, tx, ref, rc)
		if err != nil {
			return domainkit.Change{}, err
		}
		return m.changed(ctx, tx, domainkit.ActorID(ctx), ref, http.StatusOK, "verification.submitted")
	})
}

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ref, err := m.owned(r.Context(), m.rt.Pool, id, false)
	if err == nil && m.vc != nil {
		ref, err = m.refresh(r.Context(), ref)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, ref)
}

// refresh reads the case back and records any change (with an event).
func (m *Module) refresh(ctx context.Context, ref Ref) (Ref, error) {
	var rc remoteCase
	if err := m.call(ctx, http.MethodGet, "/"+ref.VerificationID.String(), "", nil, &rc); err != nil {
		return ref, err
	}
	var account ids.ID
	err := m.tx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT account_id FROM verification_refs WHERE id=$1 FOR UPDATE`, ref.ID).Scan(&account); err != nil {
			return err
		}
		locked, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM verification_refs WHERE id=$1`, ref.ID))
		if err != nil {
			return err
		}
		var changed bool
		if ref, changed, err = m.apply(ctx, tx, locked, rc); err != nil || !changed {
			return err
		}
		c, err := m.changed(ctx, tx, account, ref, 0, "verification.status_read_back")
		if err != nil {
			return err
		}
		return m.rt.Commit(ctx, tx, c)
	})
	return ref, err
}

func (m *Module) tx(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx) error) error {
	return database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, fn)
}

// apply records the read-back status on ref (row locked by the caller).
func (m *Module) apply(ctx context.Context, tx pgx.Tx, ref Ref, rc remoteCase) (Ref, bool, error) {
	if rc.VerificationID != ref.VerificationID || rc.Status == "" {
		return ref, false, apperrors.Unavailable("verification-service returned an unexpected case.")
	}
	changed := rc.Status != ref.Status || !sameTime(rc.ExpiresAt, ref.ExpiresAt)
	q := `UPDATE verification_refs SET last_synced_at=now() WHERE id=$1 RETURNING ` + cols
	args := []any{ref.ID}
	if changed {
		q = `UPDATE verification_refs SET status=$2,reason_code=$3,decided_at=$4,expires_at=$5,last_synced_at=now(),version=version+1,updated_at=now() WHERE id=$1 RETURNING ` + cols
		args = append(args, rc.Status, rc.ReasonCode, rc.DecidedAt, rc.ExpiresAt)
	}
	ref, err := scan(tx.QueryRow(ctx, q, args...))
	return ref, changed, err
}

func sameTime(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}

// changed recomputes the account's onboarding state from its identity
// verification and emits property_manager.verification.changed.v1.
func (m *Module) changed(ctx context.Context, tx pgx.Tx, account ids.ID, ref Ref, status int, action string) (domainkit.Change, error) {
	if _, err := tx.Exec(ctx, `UPDATE account_profiles SET onboarding_state = CASE
			WHEN EXISTS (SELECT 1 FROM verification_refs WHERE account_id=$1 AND verification_type='IDENTITY' AND status='VERIFIED' AND (expires_at IS NULL OR expires_at>now())) THEN 'VERIFIED'
			WHEN EXISTS (SELECT 1 FROM verification_refs WHERE account_id=$1 AND verification_type='IDENTITY' AND status IN ('SUBMITTED','PROCESSING','MANUAL_REVIEW')) THEN 'VERIFICATION_PENDING'
			WHEN onboarding_state IN ('VERIFIED','VERIFICATION_PENDING') THEN 'CONTACT_VERIFIED'
			ELSE onboarding_state END,
		version=version+1, updated_at=now() WHERE account_id=$1`, account); err != nil {
		return domainkit.Change{}, err
	}
	ev, err := m.rt.Event(ctx, "property_manager.verification.changed.v1", "verification_ref", ref.ID, map[string]any{"account_id": account, "verification_ref_id": ref.ID,
		"verification_id": ref.VerificationID, "verification_type": ref.VerificationType, "reference": ref.Reference, "firm_id": ref.FirmID, "status": ref.Status, "expires_at": ref.ExpiresAt})
	if err != nil {
		return domainkit.Change{}, err
	}
	evs := []events.Envelope{ev}
	if ref.FirmID != nil {
		fe, err := firms.ApplyKYB(ctx, m.rt, tx, *ref.FirmID, ref.Status)
		if err != nil {
			return domainkit.Change{}, err
		}
		if fe != nil {
			evs = append(evs, *fe)
		}
	}
	return domainkit.Change{Status: status, Body: ref, Events: evs,
		Audit: &audit.Event{Action: action, TargetType: "verification_ref", TargetID: ref.ID, Changes: map[string]any{"status": ref.Status}, Metadata: map[string]any{"verification_id": ref.VerificationID}}}, nil
}

// Sweep reads back cases still in progress and verified cases (to observe
// expiry), at most once a minute each.
func (m *Module) Sweep(ctx context.Context) error {
	if m.vc == nil {
		return nil
	}
	rows, err := m.rt.Pool.Query(ctx, `SELECT `+cols+` FROM verification_refs WHERE status IN ('SUBMITTED','PROCESSING','MANUAL_REVIEW','VERIFIED') AND last_synced_at<now()-interval '1 minute' ORDER BY last_synced_at LIMIT 50`)
	if err != nil {
		return err
	}
	var due []Ref
	for rows.Next() {
		ref, err := scan(rows)
		if err != nil {
			rows.Close()
			return err
		}
		due = append(due, ref)
	}
	rows.Close()
	var errs []error
	for _, ref := range due {
		if _, err := m.refresh(ctx, ref); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
