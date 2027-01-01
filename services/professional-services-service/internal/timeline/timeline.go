// Package timeline shows a client, wherever they are, everything that their
// own mandates for a property or project have reached, in one order. It reads
// records of other modules and changes nothing. Purchase, transfer, budgets
// and handover to a manager are decided by the property's own service, so the
// timeline names that service instead of guessing their state.
package timeline

import (
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Step is one thing that happened or is planned. Amounts keep the currency
// they were agreed in.
type Step struct {
	Kind        string    `json:"kind"`
	ID          ids.ID    `json:"id"`
	MandateID   ids.ID    `json:"mandate_id"`
	Title       string    `json:"title"`
	State       string    `json:"state"`
	At          time.Time `json:"at"`
	Timezone    string    `json:"timezone"`
	Remote      bool      `json:"remote"`
	Digest      string    `json:"digest"`
	AmountMinor int64     `json:"amount_minor"`
	Currency    string    `json:"currency"`
	Action      string    `json:"action"`
}

// Work is one mandate with the practice that carries it.
type Work struct {
	ID          ids.ID     `json:"id"`
	Title       string     `json:"title"`
	Service     string     `json:"service"`
	State       string     `json:"state"`
	Practice    string     `json:"practice"`
	PropertyRef *ids.ID    `json:"property_ref"`
	ProjectRef  *ids.ID    `json:"project_ref"`
	StartsOn    *time.Time `json:"starts_on"`
	EndsOn      *time.Time `json:"ends_on"`
}

// Money adds up one currency. Different currencies are never added.
type Money struct {
	Currency      string `json:"currency"`
	AwaitingMinor int64  `json:"awaiting_approval_minor"`
	ApprovedMinor int64  `json:"approved_minor"`
	PaidMinor     int64  `json:"paid_minor"`
	RefundedMinor int64  `json:"refunded_minor"`
	DisputedMinor int64  `json:"disputed_minor"`
}

// View is the whole timeline, newest first.
type View struct {
	Mandates   []Work  `json:"mandates"`
	Steps      []Step  `json:"steps"`
	Money      []Money `json:"money"`
	More       bool    `json:"more"`
	Conversion string  `json:"conversion"`
	Decisions  string  `json:"decisions"`
}

const limit = 300

// steps lists what a client may see: no drafts, no internal appointments,
// no private notes and no evidence that was not shared.
const steps = `(SELECT * FROM (
 SELECT 'MANDATE' AS kind,m.id,m.id AS mandate_id,m.title,m.state,coalesce(m.completed_at,m.provider_accepted_at,m.created_at) AS at,'' AS timezone,false AS remote,m.terms_digest AS digest,0::bigint AS amount_minor,'' AS currency,CASE WHEN m.state='PENDING' AND m.client_accepted_at IS NULL THEN 'ACCEPT_TERMS' ELSE '' END AS action FROM mandates m WHERE m.id=ANY($1)
 UNION ALL SELECT 'APPOINTMENT',b.id,b.mandate_id,b.title,b.state,b.starts_at,b.timezone,b.mode='REMOTE','',0,'','' FROM bookings b WHERE b.mandate_id=ANY($1) AND b.kind NOT IN ('INTERNAL','LEAVE')
 UNION ALL SELECT 'SITE_EVIDENCE',v.id,b.mandate_id,b.title,v.kind,v.recorded_at,b.timezone,false,'',0,'','' FROM visit_records v JOIN bookings b ON b.id=v.booking_id WHERE b.mandate_id=ANY($1) AND v.kind IN ('CHECK_IN','CHECK_OUT','NO_ACCESS')
 UNION ALL SELECT 'DOCUMENT',e.id,e.mandate_id,e.label,e.state,e.updated_at,'',false,e.sha256,0,'',CASE WHEN e.state='REQUESTED' AND e.requested_from='CLIENT' THEN 'PROVIDE_DOCUMENT' ELSE '' END FROM evidence_items e WHERE e.mandate_id=ANY($1) AND (e.client_visible OR e.source='CLIENT' OR e.requested_from='CLIENT')
 UNION ALL SELECT 'REPORT',r.id,r.mandate_id,r.title,r.state,r.delivered_at,'',false,r.manifest_digest,0,'',CASE WHEN r.state='SIGNED' AND r.acknowledged_at IS NULL THEN 'ACKNOWLEDGE_REPORT' ELSE '' END FROM reports r WHERE r.mandate_id=ANY($1) AND r.delivered_at IS NOT NULL
 UNION ALL SELECT 'DECISION',a.id,a.mandate_id,a.title,a.state,coalesce(a.decided_at,a.created_at),'',false,a.digest,a.amount_minor,a.currency,CASE WHEN a.state='PENDING' THEN 'DECIDE' ELSE '' END FROM approvals a WHERE a.mandate_id=ANY($1)
 UNION ALL SELECT 'CHARGE',h.id,h.mandate_id,h.label,h.state,coalesce(h.approved_at,h.created_at),'',false,h.digest,h.amount_minor,h.currency,CASE h.state WHEN 'PROPOSED' THEN 'APPROVE_CHARGE' WHEN 'APPROVED' THEN 'PAY_CHARGE' ELSE '' END FROM charges h JOIN invoices i ON i.id=h.invoice_id WHERE h.mandate_id=ANY($1) AND i.state<>'DRAFT'
 UNION ALL SELECT 'REFUND',f.id,h.mandate_id,h.label,f.state,f.updated_at,'',false,'',f.amount_minor,f.currency,'' FROM refunds f JOIN charges h ON h.id=f.charge_id WHERE h.mandate_id=ANY($1)
 UNION ALL SELECT 'WORK_HANDOVER',o.id,o.to_mandate,o.reason,'DONE',o.created_at,'',false,'',0,'','' FROM handovers o WHERE o.to_mandate=ANY($1)
) q ORDER BY at DESC,id DESC LIMIT 301) steps`

func read(c *core.C, p engagements.Party) (View, error) {
	out := View{Conversion: "NOT_ENABLED", Decisions: "Purchase, transfer, budget, milestone payment and property management are decided and shown by the service that holds the property."}
	ref := func(name string) (ids.ID, error) {
		if c.Query(name) == "" {
			return ids.Nil, nil
		}
		id, err := ids.ParseV7(c.Query(name))
		if err != nil {
			err = core.Bad("INVALID_REFERENCE", "%s is not a valid reference", name)
		}
		return id, err
	}
	property, err := ref("property_ref")
	if err != nil {
		return out, err
	}
	project, err := ref("project_ref")
	if err != nil {
		return out, err
	}
	mine, args := p.MatchMandates(3)
	if out.Mandates, err = core.All[Work](c, `(SELECT m.id,m.title,m.service,m.state,w.name AS practice,m.property_ref,m.project_ref,m.starts_on,m.ends_on FROM (SELECT * FROM mandates WHERE `+mine+` AND ($1::uuid IS NULL OR property_ref=$1) AND ($2::uuid IS NULL OR project_ref=$2) ORDER BY id DESC LIMIT 200) m JOIN workspaces w ON w.id=m.workspace_id ORDER BY m.id DESC) q`, append([]any{property, project}, args...)...); err != nil {
		return out, err
	}
	mandates := make([]ids.ID, len(out.Mandates))
	for i, m := range out.Mandates {
		mandates[i] = m.ID
	}
	if out.Steps, err = core.All[Step](c, steps, mandates); err != nil {
		return out, err
	}
	for i := range out.Steps {
		out.Steps[i].At = out.Steps[i].At.UTC()
	}
	if out.More = len(out.Steps) > limit; out.More {
		out.Steps = out.Steps[:limit]
	}
	out.Money, err = core.All[Money](c, `(SELECT h.currency,coalesce(sum(h.amount_minor) FILTER (WHERE h.state='PROPOSED'),0)::bigint AS awaiting_approval_minor,coalesce(sum(h.amount_minor) FILTER (WHERE h.state IN ('APPROVED','COLLECTING','UNKNOWN')),0)::bigint AS approved_minor,coalesce(sum(h.amount_minor) FILTER (WHERE h.state IN ('PAID','PAID_EXTERNAL')),0)::bigint AS paid_minor,sum(h.refunded_minor)::bigint AS refunded_minor,coalesce(sum(h.amount_minor) FILTER (WHERE h.disputed_at IS NOT NULL),0)::bigint AS disputed_minor FROM charges h JOIN invoices i ON i.id=h.invoice_id WHERE h.mandate_id=ANY($1) AND i.state<>'DRAFT' GROUP BY h.currency ORDER BY h.currency) q`, mandates)
	return out, err
}

// Routes lists the module's operations.
func Routes() []core.Route {
	return core.Tagged("Client timeline", engagements.Reads("/timeline", "Follow all your professional work for a property or project", read, core.Q("property_ref", "Only this property, as your service knows it."), core.Q("project_ref", "Only this project."))...)
}
