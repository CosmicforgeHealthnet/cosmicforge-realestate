package usecases

import (
	"context"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

const coverCols = ` p.id,p.verification_id,p.subject_id,p.subject_type,p.reference,p.ends_at `

// Reconcile read models asynchronously. Dispatch and commerce use a fresh
// Verification read, so this cache cannot grant authority after revocation.
func (s *svc) sweepCover(ctx context.Context) error {
	rows, err := s.rt.Pool.Query(ctx, `WITH due AS (SELECT policy_id FROM provider_cover_checks WHERE next_check<=now() ORDER BY next_check,policy_id LIMIT 20 FOR UPDATE SKIP LOCKED)
 UPDATE provider_cover_checks c SET next_check=now()+interval '1 minute'
 FROM due, provider_cover_versions p WHERE p.id=c.policy_id AND c.policy_id=due.policy_id
 RETURNING `+coverCols)
	if err != nil {
		return err
	}
	batch, err := pgx.CollectRows(rows, pgx.RowToStructByPos[coverProof])
	if err != nil {
		return err
	}
	var failures error
	for _, p := range batch {
		state, until, e := s.readCover(ctx, p)
		if e != nil {
			failures = errors.Join(failures, e)
			continue
		}
		e = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			var changed bool
			if err := tx.QueryRow(ctx, `SELECT status<>$2 OR valid_until IS DISTINCT FROM $3 FROM provider_cover_checks WHERE policy_id=$1 FOR UPDATE`, p.ID, state, until).Scan(&changed); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE provider_cover_checks SET status=$2,valid_until=CASE WHEN $2='EXPIRED' THEN least(valid_until,coalesce($3,valid_until)) ELSE $3 END,version=version+($4::boolean)::int,checked_at=clock_timestamp(),
   next_check=CASE WHEN $2 IN ('EXPIRED','REVOKED','REJECTED') THEN 'infinity'::timestamptz
   WHEN $2 IN ('SUBMITTED','PROCESSING') THEN least($5,now()+interval '15 seconds') ELSE least($5,$3,now()+interval '5 minutes') END WHERE policy_id=$1`, p.ID, state, until, changed, p.End)
			if err != nil || !changed {
				return err
			}
			return s.coverEvent(ctx, tx, p.ID, state)
		})
		failures = errors.Join(failures, e)
	}
	return failures
}

func (s *svc) activeCover(ctx context.Context, category ids.ID, kind string, member *ids.ID) (time.Time, error) {
	rows, err := s.rt.Pool.Query(ctx, `SELECT `+coverCols+` FROM provider_cover_versions p JOIN provider_cover_checks c ON c.policy_id=p.id
 WHERE p.category_case_id=$1 AND p.kind=$2 AND p.membership_id IS NOT DISTINCT FROM $3 AND p.starts_at<=now() AND p.ends_at>now() AND c.status NOT IN ('EXPIRED','REJECTED','REVOKED')
 AND NOT EXISTS(SELECT FROM provider_evidence_signals sig WHERE sig.source_kind='media' AND sig.source_id=p.evidence AND sig.precedence>=3)
 ORDER BY (c.status='VERIFIED') DESC,p.ends_at DESC LIMIT 10`, category, kind, member)
	if err != nil {
		return time.Time{}, err
	}
	proofs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[coverProof])
	if err != nil {
		return time.Time{}, err
	}
	var best time.Time
	for _, p := range proofs {
		state, until, e := s.readCover(ctx, p)
		if e != nil {
			return time.Time{}, e
		}
		if state == "VERIFIED" && until.After(best) {
			best = *until
		}
	}
	if best.IsZero() {
		return best, coverRequired()
	}
	return best, nil
}

func (s *svc) requiredCover(ctx context.Context, v saleScope, until time.Time) (time.Time, error) {
	var kinds []string
	if err := s.rt.Pool.QueryRow(ctx, `SELECT ARRAY(SELECT jsonb_array_elements_text(policy->'required_cover')) FROM provider_publication_policies WHERE id=$1`, v.Policy).Scan(&kinds); err != nil {
		return until, err
	}
	for _, kind := range kinds {
		if kind == "EMPLOYEE" {
			continue
		}
		expiry, err := s.activeCover(ctx, v.Category, kind, nil)
		if err != nil {
			return until, err
		}
		if expiry.Before(until) {
			until = expiry
		}
	}
	return until, nil
}

func (s *svc) crewCover(ctx context.Context, booking ids.ID, crew []workerCheck, end time.Time) error {
	var category ids.ID
	var required bool
	err := s.rt.Pool.QueryRow(ctx, `SELECT r.category_case_id,coalesce(p.policy->'required_cover' ? 'EMPLOYEE',false)
 FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id
 JOIN artisan_service_reviews r ON r.service_id=t.service_id AND r.version=t.service_version
 JOIN provider_publication_policies p ON p.id=r.policy_id WHERE b.id=$1`, booking).Scan(&category, &required)
	if err != nil || !required {
		return err
	}
	if len(crew) == 0 {
		return coverRequired()
	}
	for _, worker := range crew {
		expiry, err := s.activeCover(ctx, category, "EMPLOYEE", &worker.Member)
		if err != nil {
			return err
		}
		if !expiry.After(end) {
			return coverRequired()
		}
	}
	return nil
}
