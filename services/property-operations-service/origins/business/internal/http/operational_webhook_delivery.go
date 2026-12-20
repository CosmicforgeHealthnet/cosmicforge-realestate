package businesshttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/webhooks"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// Annex D.36 outbound partner webhook delivery: subscription rules, endpoint
// ownership verification, signing-secret rotation, delivery health, delivery
// history and authorized replay. Delivery itself runs in the Business worker
// (internal/integrations/webhooks).

// webhookProtectedAttributes change only through create, VERIFY or the
// signing-secret rotation command, never through a generic transition.
var webhookProtectedAttributes = []string{"url", "signing_secret_reference", "next_signing_secret_reference", "previous_signing_secret_reference", "previous_signing_valid_until", "event_types", "verified_at", "verified_url", "verification_challenge_sha256"}

// WebhookSecretRotationCommand rotates a subscription's signing secret.
// START adds the successor reference (deliveries carry both signatures);
// COMPLETE promotes it and keeps signing with the predecessor for
// previous_valid_hours (default 24); CANCEL withdraws an unfinished rotation.
type WebhookSecretRotationCommand struct {
	Version                    int64  `json:"version"`
	Action                     string `json:"action"`
	NextSigningSecretReference string `json:"next_signing_secret_reference,omitempty"`
	PreviousValidHours         int    `json:"previous_valid_hours,omitempty"`
	Reason                     string `json:"reason"`
}

// WebhookReplayCommand replays a DELIVERED or QUARANTINED delivery with the
// same logical delivery id under a new attempt chain.
type WebhookReplayCommand struct {
	Version int64  `json:"version"`
	Reason  string `json:"reason"`
}

type webhookProofKey struct{}

// webhookProof is non-secret evidence of a successful ownership challenge,
// produced outside the transaction and re-validated against the locked row.
type webhookProof struct {
	Subscription ids.ID
	URL, Secret  string
	Digest       string
	At           time.Time
}

func (h *Handler) registerPartnerWebhooks(r chi.Router) {
	r.Get("/integrations/{id}/webhooks/{record_id}/health", h.webhookSubscriptionHealth)
	r.Get("/integrations/{id}/webhooks/{record_id}/deliveries", h.webhookDeliveries)
	r.Get("/integrations/{id}/webhooks/{record_id}/deliveries/{delivery_id}", h.webhookDeliveryGet)
	r.Post("/integrations/{id}/webhooks/{record_id}/deliveries/{delivery_id}/replay", h.webhookDeliveryReplay)
	r.Post("/integrations/{id}/webhooks/{record_id}/signing-secret-rotation", h.webhookSigningSecretRotation)
}

func webhookSubscriptionRule(ctx context.Context, tx pgx.Tx, h *Handler, t tenant, d *opsDomain, rec *OpsRecord, stage string, cmd *OpsRecordTransition) error {
	m := mergedAttrs(rec, cmd)
	if e := noSecrets(m); e != nil {
		return e
	}
	if strings.HasPrefix(stage, "before:") && cmd != nil {
		for k := range cmd.Attributes {
			if slices.Contains(webhookProtectedAttributes, k) {
				return apperrors.InvalidRequest("Webhook endpoints, signing references, event types and verification evidence change only through their governed commands.")
			}
		}
	}
	switch stage {
	case "create":
		state, e := opsState(ctx, tx, "integration_clients", t.Organisation, *rec.ParentID)
		if e != nil {
			return e
		}
		if state == "REVOKED" {
			return apperrors.Conflict("INTEGRATION_NOT_ACTIVE", "Webhook delivery requires an active integration.")
		}
		for _, k := range webhookProtectedAttributes[2:] {
			if k != "event_types" {
				if _, present := m[k]; present {
					return apperrors.InvalidRequest(k + " is set by the service, not on create.")
				}
			}
		}
		if e = safeWebhookURL(attrString(m, "url")); e != nil {
			return e
		}
		if ref := attrString(m, "signing_secret_reference"); !webhooks.SecretReferencePattern.MatchString(ref) || !credentialRef.MatchString(ref) {
			return apperrors.InvalidRequest("A signing secret-manager reference is required (HMAC-SHA256 signatures, replay window enforced).")
		}
		if _, ok := stringList(m, "event_types", 1, 50, webhooks.TypesFor(rec.Kind)); !ok {
			return apperrors.InvalidRequest("event_types must list supported " + rec.Kind + " event types: " + strings.Join(webhooks.TypesFor(rec.Kind), ", ") + ".")
		}
	case "before:VERIFY", "before:RESUME":
		state, e := opsState(ctx, tx, "integration_clients", t.Organisation, *rec.ParentID)
		if e != nil {
			return e
		}
		if state != "ACTIVE" {
			return apperrors.Conflict("INTEGRATION_NOT_ACTIVE", "Webhook delivery requires an active integration.")
		}
		if stage == "before:RESUME" {
			if attrString(m, "verified_url") != attrString(m, "url") {
				return apperrors.Conflict("WEBHOOK_NOT_VERIFIED", "The endpoint must be verified before delivery resumes.")
			}
			return nil
		}
		proof, ok := ctx.Value(webhookProofKey{}).(webhookProof)
		if !ok || proof.Subscription != rec.ID || proof.URL != attrString(m, "url") || proof.Secret != attrString(m, "signing_secret_reference") {
			return apperrors.Conflict("WEBHOOK_NOT_VERIFIED", "Endpoint ownership was not proven by a signed challenge for this subscription.")
		}
		setCmdAttr(cmd, "verified_at", proof.At.Format(time.RFC3339))
		setCmdAttr(cmd, "verified_url", proof.URL)
		setCmdAttr(cmd, "verification_challenge_sha256", proof.Digest)
	case "after:PAUSE", "after:REVOKE":
		_, e := webhooks.CancelPending(ctx, tx, t.Organisation, &rec.ID, nil, "subscription "+strings.ToLower(rec.State))
		return e
	}
	return nil
}

// webhookSubscriptionPreflight performs the network checks outside the
// owning transaction: DNS vetting of a new endpoint and the signed ownership
// challenge for VERIFY.
func webhookSubscriptionPreflight(ctx context.Context, h *Handler, d *opsDomain, rec *OpsRecord, stage string, create *OpsRecordCreate, cmd *OpsRecordTransition) (context.Context, error) {
	switch stage {
	case "create":
		url := attrString(create.Attributes, "url")
		if e := safeWebhookURL(url); e != nil {
			return ctx, e
		}
		if h.Webhooks != nil && h.Webhooks.Client != nil {
			if e := h.Webhooks.Client.Vet(ctx, url); e != nil {
				return ctx, apperrors.InvalidRequest("Webhook URLs must resolve only to public addresses.")
			}
		}
	case "before:VERIFY":
		if rec.State != "PENDING_VERIFICATION" {
			// Replays and invalid transitions are answered in the transaction.
			return ctx, nil
		}
		if h.Webhooks == nil || h.Webhooks.Client == nil {
			return ctx, apperrors.Unavailable("Webhook endpoint verification is not configured.")
		}
		m := attr(rec)
		url := attrString(m, "url")
		digest, e := h.Webhooks.Verify(ctx, rec.ID, url, webhooks.KeysFromAttributes(m))
		if errors.Is(e, webhooks.ErrSecretUnavailable) {
			return ctx, apperrors.Unavailable("The signing secret reference could not be resolved.")
		}
		if e != nil {
			return ctx, apperrors.Conflict("WEBHOOK_VERIFICATION_FAILED", "The endpoint did not prove ownership by echoing the signed challenge ("+webhooks.ClassOf(e)+").")
		}
		return context.WithValue(ctx, webhookProofKey{}, webhookProof{Subscription: rec.ID, URL: url, Secret: attrString(m, "signing_secret_reference"), Digest: digest, At: h.Auth.Service.Now().UTC()}), nil
	}
	return ctx, nil
}

// webhookSigningSecretRotation applies one governed signing-secret rotation
// step. Secret values are never accepted, stored or returned.
func (h *Handler) webhookSigningSecretRotation(w http.ResponseWriter, r *http.Request) {
	var in WebhookSecretRotationCommand
	if !decode(w, r, &in) {
		return
	}
	if in.PreviousValidHours == 0 {
		in.PreviousValidHours = 24
	}
	if in.Version < 1 || !validStaffReason(in.Reason) || !slices.Contains([]string{"START", "COMPLETE", "CANCEL"}, in.Action) || in.PreviousValidHours < 1 || in.PreviousValidHours > 168 ||
		in.Action == "START" && (!webhooks.SecretReferencePattern.MatchString(in.NextSigningSecretReference) || !credentialRef.MatchString(in.NextSigningSecretReference)) || in.Action != "START" && in.NextSigningSecretReference != "" {
		reply(w, r, 0, nil, apperrors.InvalidRequest("Action START (with next_signing_secret_reference), COMPLETE or CANCEL, the current version and a reason are required."))
		return
	}
	d := opsDomains["webhook_subscription"]
	_, pre, e := h.opsRecordTarget(r, d, "integrations:write", true)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	if in.Action == "START" {
		// The successor must already be resolvable from the secret manager
		// before any receiver is told to expect it.
		if h.Webhooks == nil || h.Webhooks.Secrets == nil {
			reply(w, r, 0, nil, apperrors.Unavailable("Webhook signing secrets are not configured."))
			return
		}
		if _, e = h.Webhooks.Secrets.Resolve(r.Context(), in.NextSigningSecretReference); e != nil {
			reply(w, r, 0, nil, apperrors.Conflict("SECRET_UNRESOLVABLE", "The successor signing secret reference could not be resolved."))
			return
		}
	}
	h.execute(w, r, "ops:webhook_subscription:SIGNING_SECRET_"+in.Action+":"+pre.ID.String(), in, "integrations:write", pre.ScopeKind, pre.ScopeID, true, func(ctx context.Context, tx pgx.Tx) (int, any, error) {
		t, _, e := h.authorize(ctx, tx, "integrations:write", pre.ScopeKind, pre.ScopeID, true)
		if e != nil {
			return 0, nil, e
		}
		rec, e := opsLock[OpsRecord](ctx, tx, d.Table, t.Organisation, pre.ID)
		if e != nil {
			return 0, nil, e
		}
		if rec.Version != in.Version {
			return 0, nil, apperrors.Conflict("VERSION_CONFLICT", "The record version has changed.")
		}
		if rec.State != "ACTIVE" && rec.State != "PAUSED" && rec.State != "PENDING_VERIFICATION" {
			return 0, nil, apperrors.Conflict("INVALID_TRANSITION", "Signing secrets of a revoked subscription cannot rotate.")
		}
		m := attr(&rec)
		current, next := attrString(m, "signing_secret_reference"), attrString(m, "next_signing_secret_reference")
		switch in.Action {
		case "START":
			if next != "" {
				return 0, nil, apperrors.Conflict("ROTATION_IN_PROGRESS", "Complete or cancel the current rotation first.")
			}
			if in.NextSigningSecretReference == current {
				return 0, nil, apperrors.InvalidRequest("The successor reference must differ from the current reference.")
			}
			m["next_signing_secret_reference"] = in.NextSigningSecretReference
		case "COMPLETE":
			if next == "" {
				return 0, nil, apperrors.Conflict("ROTATION_NOT_STARTED", "No signing secret rotation is in progress.")
			}
			m["previous_signing_secret_reference"] = current
			m["previous_signing_valid_until"] = h.Auth.Service.Now().UTC().Add(time.Duration(in.PreviousValidHours) * time.Hour).Format(time.RFC3339Nano)
			m["signing_secret_reference"] = next
			delete(m, "next_signing_secret_reference")
		case "CANCEL":
			if next == "" {
				return 0, nil, apperrors.Conflict("ROTATION_NOT_STARTED", "No signing secret rotation is in progress.")
			}
			delete(m, "next_signing_secret_reference")
		}
		if _, e = tx.Exec(ctx, `UPDATE webhook_subscriptions SET attributes=$3,last_actor_id=$4,last_action=$5,version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`, t.Organisation, rec.ID, marshalCommercial(m), t.Account, "SIGNING_SECRET_"+in.Action); e != nil {
			return 0, nil, e
		}
		out, e := opsGet[OpsRecord](ctx, tx, d.Table, t.Organisation, rec.ID)
		if e != nil {
			return 0, nil, e
		}
		return 200, out, h.opsDomainCommit(ctx, tx, t, d, out, "SIGNING_SECRET_"+in.Action, rec.State, in.Reason)
	})
}

// webhookSubscriptionHealth summarises delivery health for one subscription:
// 24-hour success rate, last success and failure, backlog and quarantine.
func (h *Handler) webhookSubscriptionHealth(w http.ResponseWriter, r *http.Request) {
	t, rec, e := h.opsRecordTarget(r, opsDomains["webhook_subscription"], "integrations:read", false)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	raw, e := oneJSON(r.Context(), h.Auth.Service.Pool, `SELECT jsonb_build_object(
 'subscription_id',$2::uuid,
 'attempts_24h',(SELECT count(*) FROM partner_webhook_delivery_attempts WHERE organisation_id=$1 AND subscription_id=$2 AND outcome IN ('DELIVERED','RETRY','QUARANTINED') AND finished_at>now()-interval '24 hours'),
 'successes_24h',(SELECT count(*) FROM partner_webhook_delivery_attempts WHERE organisation_id=$1 AND subscription_id=$2 AND outcome='DELIVERED' AND finished_at>now()-interval '24 hours'),
 'last_success_at',(SELECT max(finished_at) FROM partner_webhook_delivery_attempts WHERE organisation_id=$1 AND subscription_id=$2 AND outcome='DELIVERED'),
 'last_failure_at',(SELECT max(finished_at) FROM partner_webhook_delivery_attempts WHERE organisation_id=$1 AND subscription_id=$2 AND outcome IN ('RETRY','QUARANTINED')),
 'last_failure_class',(SELECT failure_class FROM partner_webhook_delivery_attempts WHERE organisation_id=$1 AND subscription_id=$2 AND outcome IN ('RETRY','QUARANTINED') ORDER BY finished_at DESC,id DESC LIMIT 1),
 'backlog',(SELECT count(*) FROM partner_webhook_deliveries WHERE organisation_id=$1 AND subscription_id=$2 AND status IN ('PENDING','RETRY','IN_FLIGHT')),
 'quarantined',(SELECT count(*) FROM partner_webhook_deliveries WHERE organisation_id=$1 AND subscription_id=$2 AND status='QUARANTINED'),
 'delivered',(SELECT count(*) FROM partner_webhook_deliveries WHERE organisation_id=$1 AND subscription_id=$2 AND status='DELIVERED'),
 'cancelled',(SELECT count(*) FROM partner_webhook_deliveries WHERE organisation_id=$1 AND subscription_id=$2 AND status='CANCELLED'),
 'oldest_pending_at',(SELECT min(created_at) FROM partner_webhook_deliveries WHERE organisation_id=$1 AND subscription_id=$2 AND status IN ('PENDING','RETRY','IN_FLIGHT')))`, t.Organisation, rec.ID)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	attempts, _ := out["attempts_24h"].(float64)
	successes, _ := out["successes_24h"].(float64)
	var rate any
	if attempts > 0 {
		rate = int64(successes * 10000 / attempts)
	}
	out["success_rate_bps_24h"] = rate
	out["state"] = rec.State
	out["integration_id"] = rec.ParentID
	status := "HEALTHY"
	if rec.State != "ACTIVE" {
		status = map[string]string{"PENDING_VERIFICATION": "NOT_VERIFIED", "PAUSED": "PAUSED", "REVOKED": "REVOKED"}[rec.State]
	} else if q, _ := out["quarantined"].(float64); q > 0 || attempts > 0 && successes < attempts {
		status = "DEGRADED"
	}
	out["status"] = status
	reply(w, r, 200, out, nil)
}

const webhookDeliveryColumns = `id,organisation_id,subscription_id,integration_client_id,subscription_version,source_event_id,source_event_type,schema_version,occurred_at,status,attempt_count,max_attempts,next_attempt_at,replay_chain,ack_status,ack_at,ack_metadata,failure_class,failure_detail,delivered_at,quarantined_at,cancelled_at,version,created_at,updated_at`

// webhookDeliveries lists one subscription's deliveries, newest first, with
// bounded pagination and status/event-type filters.
func (h *Handler) webhookDeliveries(w http.ResponseWriter, r *http.Request) {
	t, rec, e := h.opsRecordTarget(r, opsDomains["webhook_subscription"], "integrations:read", false)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	limit, offset, e := pagination(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	q := r.URL.Query()
	status, eventType := q.Get("status"), q.Get("event_type")
	if status != "" && !slices.Contains([]string{"PENDING", "IN_FLIGHT", "DELIVERED", "RETRY", "QUARANTINED", "CANCELLED"}, status) || len(eventType) > 120 {
		reply(w, r, 0, nil, apperrors.InvalidRequest("Unsupported delivery filter."))
		return
	}
	items, e := commercialJSONRows(r.Context(), h.Auth.Service.Pool, `SELECT to_jsonb(x) FROM (SELECT `+webhookDeliveryColumns+` FROM partner_webhook_deliveries WHERE organisation_id=$1 AND subscription_id=$2 AND ($3='' OR status=$3) AND ($4='' OR source_event_type=$4) ORDER BY created_at DESC,id DESC LIMIT $5 OFFSET $6) x`, t.Organisation, rec.ID, status, eventType, limit, offset)
	reply(w, r, 200, map[string]any{"items": items, "limit": limit, "offset": offset}, e)
}

func pathDeliveryID(r *http.Request) (ids.ID, error) {
	id, e := ids.ParseV7(chi.URLParam(r, "delivery_id"))
	if e != nil {
		return ids.Nil, apperrors.InvalidRequest("A canonical UUIDv7 delivery identifier is required.")
	}
	return id, nil
}

// webhookDeliveryGet returns one delivery with its authorized payload
// snapshot, every attempt across replay chains and the replay records.
func (h *Handler) webhookDeliveryGet(w http.ResponseWriter, r *http.Request) {
	t, rec, e := h.opsRecordTarget(r, opsDomains["webhook_subscription"], "integrations:read", false)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	id, e := pathDeliveryID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	delivery, e := oneJSON(r.Context(), h.Auth.Service.Pool, `SELECT to_jsonb(x) FROM (SELECT `+webhookDeliveryColumns+`,payload FROM partner_webhook_deliveries WHERE organisation_id=$1 AND subscription_id=$2 AND id=$3) x`, t.Organisation, rec.ID, id)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	attempts, e := commercialJSONRows(r.Context(), h.Auth.Service.Pool, `SELECT to_jsonb(x) FROM (SELECT id,replay_chain,attempt_no,fencing_token,outcome,http_status,failure_class,failure_detail,signature_count,duration_ms,started_at,finished_at FROM partner_webhook_delivery_attempts WHERE organisation_id=$1 AND delivery_id=$2 ORDER BY finished_at,id LIMIT 500) x`, t.Organisation, id)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	replays, e := commercialJSONRows(r.Context(), h.Auth.Service.Pool, `SELECT to_jsonb(x) FROM (SELECT id,replay_chain,prior_status,requested_by,reason,created_at FROM partner_webhook_replays WHERE organisation_id=$1 AND delivery_id=$2 ORDER BY replay_chain LIMIT 100) x`, t.Organisation, id)
	reply(w, r, 200, map[string]any{"delivery": delivery, "attempts": attempts, "replays": replays}, e)
}

// webhookDeliveryReplay re-queues a DELIVERED or QUARANTINED delivery for an
// ACTIVE subscription. It requires the elevated integrations:replay
// capability, recent MFA, a reason and an Idempotency-Key; the same logical
// delivery id is resent under a new attempt chain and the request is audited.
func (h *Handler) webhookDeliveryReplay(w http.ResponseWriter, r *http.Request) {
	var in WebhookReplayCommand
	if !decode(w, r, &in) {
		return
	}
	if in.Version < 1 || !validStaffReason(in.Reason) {
		reply(w, r, 0, nil, apperrors.InvalidRequest("The delivery's current version and a reason are required."))
		return
	}
	id, e := pathDeliveryID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	d := opsDomains["webhook_subscription"]
	_, pre, e := h.opsRecordTarget(r, d, "integrations:replay", true)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	h.execute(w, r, "webhook:replay:"+id.String(), in, "integrations:replay", pre.ScopeKind, pre.ScopeID, true, func(ctx context.Context, tx pgx.Tx) (int, any, error) {
		t, _, e := h.authorize(ctx, tx, "integrations:replay", pre.ScopeKind, pre.ScopeID, true)
		if e != nil {
			return 0, nil, e
		}
		var subState string
		if e = tx.QueryRow(ctx, `SELECT state FROM webhook_subscriptions WHERE organisation_id=$1 AND id=$2 FOR SHARE`, t.Organisation, pre.ID).Scan(&subState); e != nil {
			return 0, nil, opsNotFound(e)
		}
		var status string
		var version int64
		var chain int
		if e = tx.QueryRow(ctx, `SELECT status,version,replay_chain FROM partner_webhook_deliveries WHERE organisation_id=$1 AND subscription_id=$2 AND id=$3 FOR UPDATE`, t.Organisation, pre.ID, id).Scan(&status, &version, &chain); e != nil {
			return 0, nil, opsNotFound(e)
		}
		if version != in.Version {
			return 0, nil, apperrors.Conflict("VERSION_CONFLICT", "The delivery version has changed.")
		}
		if status != webhooks.StatusDelivered && status != webhooks.StatusQuarantined {
			return 0, nil, apperrors.Conflict("INVALID_TRANSITION", "Only delivered or quarantined deliveries can be replayed.")
		}
		if subState != "ACTIVE" {
			return 0, nil, apperrors.Conflict("SUBSCRIPTION_NOT_ACTIVE", "Replays are sent only to an active, verified subscription.")
		}
		if _, e = tx.Exec(ctx, `UPDATE partner_webhook_deliveries SET status='PENDING',replay_chain=replay_chain+1,attempt_count=0,next_attempt_at=now(),ack_status=NULL,ack_at=NULL,ack_metadata='{}',failure_class='',failure_detail='',delivered_at=NULL,quarantined_at=NULL,version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`, t.Organisation, id); e != nil {
			return 0, nil, e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO partner_webhook_replays(id,organisation_id,delivery_id,replay_chain,prior_status,requested_by,reason,correlation_id) VALUES($1,$2,$3,$4,$5,$6,$7,left($8,128))`, ids.New(), t.Organisation, id, chain+1, status, t.Account, in.Reason, requestcontext.From(ctx).RequestID); e != nil {
			return 0, nil, e
		}
		if e = h.opsCommit(ctx, tx, t, ids.Nil, id, "partner_webhook_delivery", "DELIVERY_REPLAY_REQUESTED", status, webhooks.StatusPending, "", version+1, map[string]any{"subscription_id": pre.ID, "replay_chain": chain + 1, "prior_status": status, "reason": in.Reason}); e != nil {
			return 0, nil, e
		}
		out, e := oneJSON(ctx, tx, `SELECT to_jsonb(x) FROM (SELECT `+webhookDeliveryColumns+` FROM partner_webhook_deliveries WHERE organisation_id=$1 AND id=$2) x`, t.Organisation, id)
		return 200, out, e
	})
}
