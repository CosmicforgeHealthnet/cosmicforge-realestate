package businesshttp

// Delegated listing and viewing commands (PM spec §10, PM-07). A manager
// under a live delegation with content:write drafts and edits listing
// content, submits it for the organisation's review (publication stays with
// the organisation's publication approval), pauses distribution and records
// an availability confirmation; with leads:write it schedules, confirms,
// reschedules, cancels and records viewings. Each runs the Business rules
// staff use, with authority narrowed to the delegated property; content and
// distribution writes need the manager's step-up, as staff need MFA.

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// managerLettingCapabilities are the staff capabilities each action may use.
var managerLettingCapabilities = map[string][]string{
	"LISTING_CREATE":               {"content:write"},
	"LISTING_EDIT":                 {"content:write"},
	"LISTING_PUBLISH":              {"content:write"},
	"LISTING_PAUSE":                {"publication:write"},
	"LISTING_AVAILABILITY_CONFIRM": {},
	"VIEWING_CREATE":               {},
	"VIEWING_CONFIRM":              {},
	"VIEWING_RESCHEDULE":           {},
	"VIEWING_CANCEL":               {},
	"VIEWING_ATTEND":               {},
	"VIEWING_COMPLETE":             {},
}

var managerViewingTransitions = map[string]string{"VIEWING_CONFIRM": "CONFIRM", "VIEWING_CANCEL": "CANCEL", "VIEWING_ATTEND": "ATTEND", "VIEWING_COMPLETE": "COMPLETE"}

func (h *Handler) dispatchManagerLetting(ctx context.Context, tx pgx.Tx, org ids.ID, a OpsRecord, in ManagerCommandEnvelope) (any, error) {
	if a.CreatedBy == nil {
		return nil, apperrors.Unavailable("The delegation has no organisation author to act on behalf of.")
	}
	ctx = withManagerActing(ctx, managerActing{Organisation: org, Assignment: a.ID, Property: a.ScopeID, Manager: in.AccountID, Delegator: *a.CreatedBy,
		Capabilities: managerLettingCapabilities[in.Action], StepUp: in.StepUp})
	p := in.Payload
	reason := payloadText(p, "reason", "Delegated property manager "+in.Action+" (command "+in.CommandID.String()+")")
	result := func(_ int, out any, err error) (any, error) { return out, err }
	listing := func() (CommercialListing, error) {
		id, err := payloadID(p, "listing_id")
		if err != nil {
			return CommercialListing{}, err
		}
		l, err := loadListing(ctx, tx, org, id)
		if err != nil || l.PropertyID != a.ScopeID {
			return l, apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
		}
		return l, nil
	}
	version := func() (int64, error) {
		v, ok := hotelInt(p, "version")
		if !ok || v < 1 {
			return 0, apperrors.InvalidRequest("payload.version (the record's current version) is required.")
		}
		return v, nil
	}
	switch in.Action {
	case "LISTING_CREATE", "LISTING_EDIT":
		var cmd CommercialListingCommand
		raw, _ := json.Marshal(p)
		if err := json.Unmarshal(raw, &cmd); err != nil {
			return nil, apperrors.InvalidRequest("The payload does not match the action.")
		}
		cmd.PropertyID = a.ScopeID
		if cmd.Reason == "" {
			cmd.Reason = reason
		}
		if cmd.Content.validate() != nil || cmd.ProductID.ValidateV7() != nil || cmd.PropertyVersion < 1 {
			return nil, apperrors.InvalidRequest("payload.product_id, payload.property_version and valid payload.content are required.")
		}
		id := ids.New()
		if in.Action == "LISTING_EDIT" {
			l, err := listing()
			if err != nil {
				return nil, err
			}
			id = l.ID
		}
		return result(h.writeListingContent(ctx, tx, cmd, in.Action == "LISTING_EDIT", id))
	case "LISTING_PUBLISH":
		// Publication is the organisation's decision: the manager submits the
		// current content for its review.
		l, err := listing()
		if err != nil {
			return nil, err
		}
		v, err := version()
		if err != nil {
			return nil, err
		}
		out, err := result(h.submitListing(ctx, tx, a.ScopeID, l.ID, CommercialStateChange{Version: v, Reason: reason}))
		if err != nil {
			return nil, err
		}
		return map[string]any{"listing": out, "publication": "SUBMITTED_FOR_ORGANISATION_REVIEW"}, nil
	case "LISTING_PAUSE":
		l, err := listing()
		if err != nil {
			return nil, err
		}
		v, err := version()
		if err != nil {
			return nil, err
		}
		return result(h.stopListing(ctx, tx, a.ScopeID, l.ID, CommercialStateChange{Version: v, Reason: reason}, "PAUSED"))
	case "LISTING_AVAILABILITY_CONFIRM":
		// Availability is the canonical inventory; the receipt records that
		// the manager checked the listing as it stands now.
		l, err := listing()
		if err != nil {
			return nil, err
		}
		v, err := latestListingVersion(ctx, tx, org, l.ID)
		if err != nil {
			return nil, err
		}
		score, issues, err := h.listingQuality(ctx, tx, l, v)
		if err != nil {
			return nil, err
		}
		pubs, err := commercialJSONRows(ctx, tx, `SELECT to_jsonb(p) FROM listing_publication p WHERE organisation_id=$1 AND listing_id=$2 ORDER BY connection_id`, org, l.ID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"listing": l, "listing_version_id": v.ID, "content_ready": len(issues) == 0, "score": score, "issues": issues, "publications": pubs,
			"confirmed_at": h.Auth.Service.Now().UTC(), "note": payloadText(p, "note", "")}, nil
	case "VIEWING_CREATE":
		d := opsDomains["viewing"]
		l, err := listing()
		if err != nil {
			return nil, err
		}
		starts, err := time.Parse(time.RFC3339, payloadText(p, "starts_at", ""))
		if err != nil || !starts.After(h.Auth.Service.Now()) {
			return nil, apperrors.InvalidRequest("payload.starts_at must be a future RFC 3339 time.")
		}
		prospect := payloadText(p, "prospect_reference", "")
		kind := payloadText(p, "kind", "IN_PERSON")
		if !opsText(prospect, 3, 300) || !slices.Contains(d.Kinds, kind) {
			return nil, apperrors.InvalidRequest("payload.prospect_reference (a lead or customer reference, never personal data) and payload.kind (IN_PERSON or VIRTUAL) are required.")
		}
		var subject *ids.ID
		if raw, _ := p["unit_id"].(string); raw != "" {
			id, err := payloadID(p, "unit_id")
			if err != nil {
				return nil, err
			}
			if err = opsSubject(ctx, tx, org, d, "PROPERTY", a.ScopeID, id); err != nil {
				return nil, err
			}
			subject = &id
		}
		var ends *time.Time
		if raw := payloadText(p, "ends_at", ""); raw != "" {
			e, err := time.Parse(time.RFC3339, raw)
			if err != nil || !e.After(starts) {
				return nil, apperrors.InvalidRequest("payload.ends_at must be after starts_at.")
			}
			ends = &e
		}
		rid := ids.New()
		attrs := marshalCommercial(map[string]any{"listing_id": l.ID.String(), "delegated_by_assignment": a.ID.String(), "manager_account": in.AccountID.String(), "pm_command_id": in.CommandID.String()})
		if _, err = tx.Exec(ctx, `INSERT INTO viewings(id,organisation_id,scope_kind,scope_id,property_id,subject_id,kind,state,title,counterparty_reference,external_reference,starts_at,ends_at,attributes) VALUES($1,$2,'PROPERTY',$3,$3,$4,$5,'REQUESTED',$6,$7,$8,$9,$10,$11)`,
			rid, org, a.ScopeID, subject, kind, payloadText(p, "title", "Property viewing"), prospect, "pm-command:"+in.CommandID.String(), starts, ends, attrs); err != nil {
			return nil, err
		}
		rec, err := opsGet[OpsRecord](ctx, tx, d.Table, org, rid)
		if err != nil {
			return nil, err
		}
		return rec, h.opsDomainCommit(ctx, tx, workerTenant(org), d, rec, "CREATED_BY_DELEGATED_MANAGER", "", reason)
	case "VIEWING_RESCHEDULE":
		d := opsDomains["viewing"]
		id, err := payloadID(p, "viewing_id")
		if err != nil {
			return nil, err
		}
		starts, err := time.Parse(time.RFC3339, payloadText(p, "starts_at", ""))
		if err != nil || !starts.After(h.Auth.Service.Now()) {
			return nil, apperrors.InvalidRequest("payload.starts_at must be a future RFC 3339 time.")
		}
		rec, err := opsLock[OpsRecord](ctx, tx, d.Table, org, id)
		if err != nil {
			return nil, opsNotFound(err)
		}
		if rec.PropertyID == nil || *rec.PropertyID != a.ScopeID {
			return nil, apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
		}
		if err := checkDelegatedVersion(in, rec); err != nil {
			return nil, err
		}
		if rec.State != "REQUESTED" && rec.State != "CONFIRMED" {
			return nil, apperrors.Conflict("INVALID_TRANSITION", "Only a requested or confirmed viewing can be rescheduled.")
		}
		// A confirmed viewing goes back to REQUESTED: the new time needs confirming.
		if _, err = tx.Exec(ctx, `UPDATE viewings SET state='REQUESTED',starts_at=$3,ends_at=NULL,last_action='RESCHEDULE',version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`, org, id, starts); err != nil {
			return nil, err
		}
		out, err := opsGet[OpsRecord](ctx, tx, d.Table, org, id)
		if err != nil {
			return nil, err
		}
		return out, h.opsDomainCommit(ctx, tx, workerTenant(org), d, out, "RESCHEDULE", rec.State, reason+" (manager "+in.AccountID.String()+")")
	}
	if action, ok := managerViewingTransitions[in.Action]; ok {
		id, err := payloadID(p, "viewing_id")
		if err != nil {
			return nil, err
		}
		return h.managerTransition(ctx, tx, org, a, in, "viewing", id, action)
	}
	return nil, apperrors.Unprocessable("ACTION_NOT_SUPPORTED_BY_SOURCE", in.Action+" is not available for Business properties yet.")
}

// managerOpsCreate creates a governed record for a delegated manager on the
// delegated property with the same subject checks and create hooks as staff
// creation; the record is attributed to the service and names the manager.
func (h *Handler) managerOpsCreate(ctx context.Context, tx pgx.Tx, org ids.ID, a OpsRecord, in ManagerCommandEnvelope, key string, rec OpsRecordCreate) (any, error) {
	d := opsDomains[key]
	if !slices.Contains(d.Kinds, rec.Kind) || !opsText(rec.Title, 3, 200) || d.CounterpartyRequired && !opsText(rec.CounterpartyReference, 3, 300) || d.SubjectRequired && rec.SubjectID == nil {
		return nil, apperrors.InvalidRequest("payload: a supported kind (" + strings.Join(d.Kinds, ", ") + "), title and the record's subject are required.")
	}
	t := workerTenant(org)
	if rec.SubjectID != nil {
		if err := opsSubject(ctx, tx, org, d, "PROPERTY", a.ScopeID, *rec.SubjectID); err != nil {
			return nil, err
		}
	}
	if rec.Attributes == nil {
		rec.Attributes = map[string]any{}
	}
	rec.Attributes["delegated_by_assignment"], rec.Attributes["manager_account"], rec.Attributes["pm_command_id"] = a.ID.String(), in.AccountID.String(), in.CommandID.String()
	id := ids.New()
	property := a.ScopeID
	out := OpsRecord{ID: id, ScopeKind: "PROPERTY", ScopeID: a.ScopeID, PropertyID: &property, SubjectID: rec.SubjectID, Kind: rec.Kind, State: d.Initial, Title: rec.Title,
		CounterpartyReference: rec.CounterpartyReference, Attributes: marshalCommercial(rec.Attributes)}
	if hook := opsHooks[d.Key]; hook != nil {
		if err := hook(ctx, tx, h, t, d, &out, "create", &OpsRecordTransition{Attributes: rec.Attributes}); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO `+d.Table+`(id,organisation_id,scope_kind,scope_id,property_id,subject_id,kind,state,title,counterparty_reference,external_reference,attributes) VALUES($1,$2,'PROPERTY',$3,$3,$4,$5,$6,$7,$8,$9,$10)`,
		id, org, a.ScopeID, rec.SubjectID, rec.Kind, d.Initial, rec.Title, rec.CounterpartyReference, "pm-command:"+in.CommandID.String(), out.Attributes); err != nil {
		return nil, err
	}
	created, err := opsGet[OpsRecord](ctx, tx, d.Table, org, id)
	if err != nil {
		return nil, err
	}
	if hook := opsHooks[d.Key]; hook != nil {
		if err = hook(ctx, tx, h, t, d, &created, "after:CREATE", &OpsRecordTransition{Attributes: rec.Attributes}); err != nil {
			return nil, err
		}
	}
	return created, h.opsDomainCommit(ctx, tx, t, d, created, "CREATED_BY_DELEGATED_MANAGER", "", "Created by the delegated property manager")
}
