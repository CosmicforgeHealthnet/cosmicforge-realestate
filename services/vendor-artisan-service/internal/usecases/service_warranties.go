package usecases

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type warrantyOffer struct {
	Scope         string `json:"scope"`
	Part          string `json:"part,omitempty"`
	Serial        string `json:"serial,omitempty"`
	Batch         string `json:"batch,omitempty"`
	Terms         string `json:"terms"`
	Exclusions    string `json:"exclusions"`
	Transferable  bool   `json:"transferable"`
	Days          int    `json:"days"`
	ResponseHours int    `json:"response_hours"`
}

func (in *warrantyOffer) valid() bool {
	in.Part = strings.TrimSpace(in.Part)
	in.Batch = strings.TrimSpace(in.Batch)
	in.Serial = strings.TrimSpace(in.Serial)
	if in.Days < 1 || in.Days > 36500 || in.ResponseHours < 1 || in.ResponseHours > 8760 || !jobText(strings.TrimSpace(in.Terms)) || len(in.Terms) > 2000 || !jobText(strings.TrimSpace(in.Exclusions)) || len(in.Exclusions) > 1000 {
		return false
	}
	if in.Scope == "WORKMANSHIP" {
		return in.Part == "" && in.Serial == "" && in.Batch == ""
	}
	return in.Scope == "PART" && jobText(in.Part) && len(in.Part) <= 160 && (in.Serial != "" || in.Batch != "") && len(in.Serial) <= 120 && len(in.Batch) <= 120
}

func (s *svc) offerWarranty(w http.ResponseWriter, r *http.Request) {
	booking, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in warrantyOffer
	s.rt.Command(w, r, "service_warranty.offer", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !in.valid() {
			return domainkit.Change{}, apperrors.InvalidRequest("Specify the coverage, exclusions, duration, response time and installed part trace where applicable.")
		}
		id := ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO artisan_service_warranties(id,booking_id,workspace_id,issuer,beneficiary,scope,part,serial,batch,terms,exclusions,transferable,response_hours,starts_at,ends_at,state)
 SELECT $1,b.id,s.workspace_id,coalesce(nullif(ws.legal_name,''),a.display_name),b.buyer_ref,$4,$5,$6,$7,$8,$9,$10,$11,h.created_at,h.created_at+$12::int*interval '24 hours','PROPOSED'
 FROM artisan_service_bookings b JOIN artisan_visit_history h ON h.booking_id=b.id AND h.state='COMPLETED' AND h.action='accept' AND h.digest=b.report_digest
 JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id
 JOIN provider_workspaces ws ON ws.id=s.workspace_id JOIN provider_role_grants g ON g.workspace_id=s.workspace_id AND g.role='ARTISAN' AND g.state='ACTIVE'
 JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id JOIN domain_accounts a ON a.id=m.account_id
 WHERE b.id=$2 AND b.visit_state='COMPLETED' AND h.actor_ref=b.buyer_ref AND h.actor_domain='marketplace'
 AND a.id=$3 AND m.membership='OWNER' AND a.status='ACTIVE' AND h.created_at+$12::int*interval '24 hours'>clock_timestamp()
 AND NOT EXISTS(SELECT FROM provider_intake_paused p WHERE p.workspace_id=s.workspace_id AND p.role='ARTISAN')
 ON CONFLICT DO NOTHING`, id, booking, domainkit.ActorID(ctx), in.Scope, in.Part, in.Serial, in.Batch, in.Terms, in.Exclusions, in.Transferable, in.ResponseHours, in.Days)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, claimConflict()
		}
		return s.logWarranty(ctx, tx, id, "offer")
	})
}

func (s *svc) extendWarranty(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in struct {
		Version int64     `json:"version"`
		Until   time.Time `json:"ends_at"`
	}
	s.rt.Command(w, r, "service_warranty.extend", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		tag, e := tx.Exec(ctx, `UPDATE artisan_service_warranties w SET offered_until=$4,version=version+1
 FROM provider_workspace_memberships m WHERE w.id=$1 AND w.version=$2 AND m.account_id=$3 AND m.workspace_id=w.workspace_id AND m.membership='OWNER'
 AND w.state='ACTIVE' AND w.offered_until IS NULL AND w.offered_to IS NULL AND w.ends_at>clock_timestamp() AND w.ends_at<$4 AND $4<=w.starts_at+interval '100 years'
 AND EXISTS(SELECT FROM provider_role_grants g WHERE g.workspace_id=w.workspace_id AND g.role='ARTISAN' AND g.state='ACTIVE')
 AND NOT EXISTS(SELECT FROM provider_intake_paused p WHERE p.workspace_id=w.workspace_id AND p.role='ARTISAN')`, id, in.Version, domainkit.ActorID(ctx), in.Until)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, claimConflict()
		}
		return s.logWarranty(ctx, tx, id, "extend")
	})
}

// The immutable history is private. Outbox and notification consumers see
// only the obligation identifier and transition, never transferees or media.
func (s *svc) logWarranty(ctx context.Context, tx pgx.Tx, id ids.ID, action string) (domainkit.Change, error) {
	var version int64
	var state string
	var actor *ids.ID
	if a := domainkit.ActorID(ctx); !a.IsZero() {
		actor = &a
	}
	e := tx.QueryRow(ctx, `WITH recorded AS (
 INSERT INTO artisan_service_warranty_history(warranty_id,version,action,actor_ref,beneficiary,ends_at,offered_to,offered_until)
 SELECT id,version,$2,$3,beneficiary,ends_at,offered_to,offered_until FROM artisan_service_warranties WHERE id=$1 RETURNING version)
 SELECT r.version,w.state FROM recorded r CROSS JOIN artisan_service_warranties w WHERE w.id=$1`, id, action, actor).Scan(&version, &state)
	if e != nil {
		return domainkit.Change{}, e
	}
	e = s.emit(ctx, tx, "artisan.service_warranty.changed.v1", "service_warranty", id, map[string]any{"warranty_id": id, "action": action, "version": version})
	return domainkit.Change{Body: domainkit.ServiceWarrantyReceipt{ID: id, Warranty: id, Version: version, State: state}, Audit: &audit.Event{Action: "service_warranty." + action, TargetType: "service_warranty", TargetID: id}}, e
}

type coverage struct {
	Beneficiary                            ids.ID
	State                                  string
	Transferable, Current, Extension, Open bool
	Recipient                              *ids.ID
	ResponseHours                          int
	Batch                                  string
}

func (s *svc) buyerWarranty(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in domainkit.ServiceWarrantyAction
	s.rt.Command(w, r, "service_warranty.respond", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		if !signedBuyer(ctx, actor) {
			return domainkit.Change{}, missingWarranty()
		}
		var c coverage
		e := tx.QueryRow(ctx, `SELECT beneficiary,state,transferable,ends_at>clock_timestamp(),offered_until IS NOT NULL,offered_to,response_hours,coalesce(nullif(batch,''),nullif(serial,''),'WORKMANSHIP')
 FROM artisan_service_warranties WHERE id=$1 AND version=$2 AND (beneficiary=$3 OR offered_to=$3) FOR UPDATE`, id, in.Version, actor).Scan(&c.Beneficiary, &c.State, &c.Transferable, &c.Current, &c.Extension, &c.Recipient, &c.ResponseHours, &c.Batch)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, claimConflict()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		if in.Action == "submit" || in.Action == "accept_claim" || in.Action == "appeal" {
			return s.serviceClaim(ctx, tx, id, c, in)
		}
		if !c.Current || in.Claim != nil || in.ClaimVersion != 0 || in.Media != nil || in.Detail != "" || in.Recipient != nil && in.Action != "transfer" {
			return domainkit.Change{}, claimConflict()
		}
		// Check after locking the warranty so a simultaneous claim or transfer
		// cannot move a live dispute between people.
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM vendor_warranty_claims WHERE service_warranty_id=$1 AND state<>'ACCEPTED')`, id).Scan(&c.Open); e != nil {
			return domainkit.Change{}, e
		}
		var q string
		args := []any{id}
		switch {
		case in.Action == "transfer" && in.Recipient != nil && in.Recipient.ValidateV7() == nil && *in.Recipient != actor && c.State == "ACTIVE" && c.Transferable && c.Recipient == nil && !c.Extension && !c.Open:
			q = "offered_to=$2"
			args = append(args, *in.Recipient)
		case in.Action == "cancel_transfer" && c.Recipient != nil && c.Beneficiary == actor:
			q = "offered_to=NULL"
		case in.Action == "approve" && c.State == "PROPOSED":
			q = "state='ACTIVE'"
		case in.Action == "decline" && c.State == "PROPOSED":
			q = "state='DECLINED'"
		case in.Action == "approve" && c.Extension:
			q = "ends_at=offered_until,offered_until=NULL"
		case in.Action == "decline" && c.Extension:
			q = "offered_until=NULL"
		case in.Action == "approve" && c.Recipient != nil && *c.Recipient == actor && !c.Open:
			q = "beneficiary=offered_to,offered_to=NULL"
		case in.Action == "decline" && c.Recipient != nil && *c.Recipient == actor:
			q = "offered_to=NULL"
		default:
			return domainkit.Change{}, claimConflict()
		}
		if _, e = tx.Exec(ctx, "UPDATE artisan_service_warranties SET version=version+1,"+q+" WHERE id=$1", args...); e != nil {
			return domainkit.Change{}, e
		}
		return s.logWarranty(ctx, tx, id, in.Action)
	})
}
