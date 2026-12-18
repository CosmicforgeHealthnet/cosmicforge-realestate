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
	_, err = tx.Exec(ctx, `UPDATE provider_eligibility_reviews r SET expires_at=clock_timestamp()
 WHERE expires_at>clock_timestamp() AND (($1='verification' AND $2 IN (r.category_verification_id,r.legal_verification_id))
 OR ($1='media' AND (r.category_case_id IN (SELECT id FROM provider_category_verification_cases WHERE evidence_media_ids @> ARRAY[$2::uuid])
 OR r.legal_case_id IN (SELECT id FROM provider_workspace_verification_cases WHERE evidence_media_ids @> ARRAY[$2::uuid]))))`, kind, e.AggregateID)
	return err
}
