package usecases

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func validStepNames(steps []string) bool {
	if len(steps) > 16 {
		return false
	}
	seen := map[string]bool{}
	for _, name := range steps {
		key := strings.ToLower(name)
		if !jobText(name) || name != strings.TrimSpace(name) || len(name) > 160 || seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}

func validateWork(work, prior *domainkit.VisitWork, approved []string, submit bool) error {
	invalid := apperrors.InvalidRequest("Report each agreed step and a consistent cumulative material balance. Submission requires completed work, test results and cleanup.")
	if work == nil {
		if len(approved) > 0 || prior != nil || !submit {
			return invalid
		}
		return nil
	}
	if len(work.Steps) == 0 || len(work.Materials) > 32 || work.Receipt && (submit || len(work.Materials) == 0) {
		return invalid
	}
	if submit && (!jobText(work.TestResult) || !jobText(work.Cleanup)) || len(work.TestResult) > 1500 || len(work.Cleanup) > 1500 {
		return invalid
	}
	names := make([]string, 0, len(work.Steps))
	for _, step := range work.Steps {
		if step.Status != "DONE" && (submit || !slices.Contains([]string{"PENDING", "BLOCKED"}, step.Status)) {
			return invalid
		}
		names = append(names, step.Name)
	}
	if !validStepNames(names) || len(approved) > 0 && !slices.Equal(names, approved) {
		return invalid
	}
	materials := map[string]domainkit.WorkMaterial{}
	for _, item := range work.Materials {
		key := strings.ToLower(item.Name)
		if !jobText(item.Name) || len(item.Name) > 160 || item.Name != strings.TrimSpace(item.Name) || strings.TrimSpace(item.Unit) == "" || len(item.Unit) > 32 ||
			item.Supplied < 1 || item.Supplied > 1_000_000_000 || item.Used < 0 || item.Used > item.Supplied || item.Remaining != item.Supplied-item.Used || materials[key].Name != "" {
			return invalid
		}
		materials[key] = item
	}
	if prior != nil {
		for _, step := range prior.Steps {
			if !slices.Contains(names, step.Name) {
				return invalid
			}
		}
		for _, item := range prior.Materials {
			latest := materials[strings.ToLower(item.Name)]
			if latest.Unit != item.Unit || latest.Supplied < item.Supplied || latest.Used < item.Used {
				return invalid
			}
		}
	}
	return nil
}

// Locking the booking serializes progress, submission and acceptance. Keep
// single-report digests compatible for visits with no structured work log.
func workDigest(ctx context.Context, tx pgx.Tx, id ids.ID, in domainkit.VisitInput, submit bool) (string, error) {
	var approved []string
	var prior *domainkit.VisitWork
	var booking string
	err := tx.QueryRow(ctx, `SELECT snapshot#>'{quote,steps}',digest,
 (SELECT report FROM artisan_visit_work WHERE booking_id=$1 ORDER BY version DESC LIMIT 1)
 FROM artisan_service_bookings WHERE id=$1`, id).Scan(&approved, &booking, &prior)
	if err != nil {
		return "", err
	}
	if err = validateWork(in.Work, prior, approved, submit); err != nil {
		return "", err
	}
	if !submit {
		return "", nil
	}
	parts := []any{id, in.Version + 1, strings.TrimSpace(in.Detail), in.Media}
	if in.Work != nil {
		var earlier json.RawMessage
		err = tx.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('version',h.version,'action',h.action,'detail',h.detail,'work',w.report,
 'media',(SELECT jsonb_agg(e.media_id ORDER BY e.media_id) FROM artisan_visit_evidence e WHERE e.booking_id=h.booking_id AND e.version=h.version))
 ORDER BY h.version),'[]'::jsonb) FROM artisan_visit_history h LEFT JOIN artisan_visit_work w USING(booking_id,version) WHERE h.booking_id=$1`, id).Scan(&earlier)
		if err != nil {
			return "", err
		}
		parts = append(parts, booking, earlier, in.Work)
	}
	raw, err := json.Marshal(parts)
	if err != nil {
		return "", err
	}
	return security.SHA256Hex(raw), nil
}

func issueWorkRecord(ctx context.Context, tx pgx.Tx, id ids.ID, version int64) error {
	tag, err := tx.Exec(ctx, `INSERT INTO artisan_job_certificates(id,booking_id,acceptance_version,booking_digest,report_digest,accepted_by_domain)
 SELECT $1,b.id,h.version,b.digest,h.digest,h.actor_domain FROM artisan_service_bookings b
 JOIN artisan_visit_history h ON h.booking_id=b.id AND h.version=b.version
 WHERE b.id=$2 AND b.version=$3 AND b.visit_state='COMPLETED' AND h.action='accept' AND h.actor_domain<>'artisan'
 AND h.digest=b.report_digest AND EXISTS(SELECT FROM artisan_visit_history sub WHERE sub.booking_id=b.id AND sub.action='submit' AND sub.digest=h.digest)`, ids.New(), id, version)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return visitChanged()
	}
	return nil
}
