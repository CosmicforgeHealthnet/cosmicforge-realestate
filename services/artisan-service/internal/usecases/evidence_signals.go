package usecases

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
	"strings"
)

const VerificationConsumer = "artisan-service-verification"
const MediaConsumer = "artisan-service-media"

var verificationSignals = []string{"verification.verified.v1", "verification.rejected.v1", "verification.expired.v1"}
var mediaSignals = []string{"media.scanning.v1", "media.ready.v1", "media.rejected.v1", "media.deleted.v1"}

func VerificationHandler() domainkit.Handler {
	return domainkit.UpstreamHandler(platform.VerificationService, verificationSignals, applyEvidence)
}
func MediaHandler() domainkit.Handler {
	return domainkit.UpstreamHandler(platform.MediaDocumentService, mediaSignals, applyEvidence)
}

// Never persist an upstream event payload. Bind each reference to an
// existing Provider case and its exact subject before recording a signal.
func applyEvidence(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
	var p struct {
		verificationView
		Service string `json:"requested_by_service"`
		Media   ids.ID `json:"media_id"`
		Owner   struct {
			Domain string `json:"owner_domain"`
			Type   string `json:"owner_type"`
			ID     ids.ID `json:"owner_id"`
		} `json:"owner"`
	}
	if err := e.DecodePayload(&p); err != nil {
		return events.Permanent(err)
	}
	malformed := errors.New("mismatched evidence event")
	kind, status, _ := strings.Cut(e.EventType, ".")
	if e.AggregateType != kind || e.AggregateID.IsZero() || status != strings.ToLower(p.Status)+".v1" {
		return events.Permanent(malformed)
	}
	var valid bool
	var err error
	if kind == "verification" {
		if p.Subject.Domain != string(platform.DomainArtisan) || p.Service != string(platform.ArtisanService) {
			return nil
		}
		if e.AggregateID != p.ID {
			return events.Permanent(malformed)
		}
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM `+workspaceVerificationCases+` c WHERE c.verification_id=$1 AND c.subject_id=$2
  AND ($3::text,$4::text)=(CASE c.requirement_key WHEN 'IDENTITY' THEN 'IDENTITY' WHEN 'BUSINESS_REGISTRATION' THEN 'BUSINESS' ELSE 'PROVIDER_CATEGORY' END,
   CASE c.requirement_key WHEN 'IDENTITY' THEN 'USER' WHEN 'BUSINESS_REGISTRATION' THEN 'BUSINESS' ELSE 'PROVIDER_CATEGORY' END))`, p.ID, p.Subject.ID, p.Type, p.Subject.Type).Scan(&valid)
	} else {
		if p.Owner.Domain != string(platform.DomainArtisan) {
			return nil
		}
		if e.AggregateID != p.Media {
			return events.Permanent(malformed)
		}
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM (
   SELECT workspace_id,opened_by FROM `+workspaceVerificationCases+` c WHERE evidence_media_ids @> ARRAY[$1::uuid]
   UNION ALL SELECT workspace_id,opened_by FROM provider_category_verification_uploads WHERE media_id=$1
   UNION ALL SELECT workspace_id,created_by FROM vendor_product_uploads WHERE media_id=$1
  ) refs JOIN provider_workspaces w ON w.id=refs.workspace_id WHERE
  (w.legal_type='INDIVIDUAL' AND $2='USER' AND $3=refs.opened_by) OR (w.legal_type='BUSINESS' AND $2='BUSINESS' AND $3=w.id))`, p.Media, p.Owner.Type, p.Owner.ID).Scan(&valid)
	}
	// Qualifications belong to the individual worker, even in a company
	// workspace. Only the exact case, subject and proof type can affect them.
	var worker ids.ID
	if err == nil && kind == "verification" && p.Subject.Type == "USER" && (p.Type == "IDENTITY" || p.Type == "PROFESSIONAL_CREDENTIAL") {
		worker = p.Subject.ID
	} else if err == nil && kind == "media" && p.Owner.Type == "USER" {
		worker = p.Owner.ID
	}
	var workerProof bool
	if !worker.IsZero() {
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM artisan_worker_checks q
 JOIN provider_staff g ON g.id=q.membership_id AND g.account_id=$1
 WHERE ($2='verification' AND (($3='IDENTITY' AND q.identity_case=$4)
 OR ($3='PROFESSIONAL_CREDENTIAL' AND q.trade_case=$4)))
 OR ($2='media' AND $4 IN (q.identity_media,q.trade_media)))`, worker, kind, p.Type, e.AggregateID).Scan(&workerProof)
		valid = valid || workerProof
	}
	if err != nil || !valid {
		return err
	}
	// Upstream IDs are immutable per scan or case. Terminal transitions
	// dominate delayed success messages even when producer clocks disagree.
	rank := map[string]int{"SCANNING": 1, "READY": 2, "VERIFIED": 2, "REJECTED": 3, "EXPIRED": 4, "DELETED": 4}[p.Status]
	tag, err := tx.Exec(ctx, `INSERT INTO provider_evidence_signals AS current(source_kind,source_id,event_id,status,precedence,observed_at) VALUES($1,$2,$3,$4,$5,$6)
 ON CONFLICT(source_kind,source_id) DO UPDATE SET event_id=excluded.event_id,status=excluded.status,precedence=excluded.precedence,observed_at=excluded.observed_at WHERE current.precedence<excluded.precedence`, kind, e.AggregateID, e.EventID, p.Status, rank, e.OccurredAt)
	if err != nil || tag.RowsAffected() == 0 || rank < 3 {
		return err
	}
	if workerProof {
		// Serialize with the final shift-offer check. Preserve assignments and
		// their history for reassignment, but retire this proof's live access.
		if _, err = tx.Exec(ctx, `SELECT id FROM domain_accounts WHERE id=$1 FOR UPDATE`, worker); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `WITH retired AS (
 UPDATE artisan_worker_shifts sh SET withdrawn_at=clock_timestamp()
 FROM artisan_worker_checks q JOIN provider_staff g ON g.id=q.membership_id AND g.account_id=$1
 WHERE sh.qualification_id=q.id AND sh.withdrawn_at IS NULL AND sh.ends_at>clock_timestamp()
 AND (($2='verification' AND $3 IN(q.identity_case,q.trade_case)) OR ($2='media' AND $3 IN(q.identity_media,q.trade_media)))
 RETURNING sh.id)
 UPDATE artisan_field_grants f SET revoked_at=clock_timestamp()
 FROM artisan_crew_assignments ca JOIN retired x ON x.id=ca.shift_id
 WHERE f.assignment_id=ca.id AND f.actor_id=$1 AND f.revoked_at IS NULL`, worker, kind, e.AggregateID)
		if err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE provider_eligibility_reviews r SET expires_at=clock_timestamp()
 WHERE expires_at>clock_timestamp() AND (($1='verification' AND $2 IN (r.category_verification_id,r.legal_verification_id))
 OR ($1='media' AND (r.category_case_id IN (SELECT id FROM provider_category_verification_cases WHERE evidence_media_ids @> ARRAY[$2::uuid])
 OR r.legal_case_id IN (SELECT id FROM provider_workspace_verification_cases WHERE evidence_media_ids @> ARRAY[$2::uuid]))))`, kind, e.AggregateID)
	return err
}
