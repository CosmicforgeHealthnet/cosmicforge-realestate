package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// These are the individual's own records in Provider. Property references,
// third-party identifiers, internal notes, contact details, private media,
// verification documents and bank details are outside this projection.
var personalRecords = map[string]string{
	"BUSINESS_WORK": `SELECT id,jsonb_build_object('id',id,'kind',kind,'state',state,'source_state',business_state,
  'source_version',business_version,'warranty_days',warranty_days,'created_at',created_at,'updated_at',updated_at)
  FROM work_requests WHERE artisan_account_id=$1`,
	"OWNER_WORK": `SELECT id,jsonb_build_object('id',id,'state',status,'source_version',owner_version,
  'created_at',created_at,'updated_at',updated_at) FROM owner_work_requests WHERE provider_ref=$1`,
	"OWNER_QUOTES": `SELECT id,jsonb_build_object('id',id,'amount_minor',amount_minor,'currency',currency,
  'valid_until',valid_until,'warranty_days',warranty_days,'created_at',created_at)
  FROM owner_work_quotes WHERE artisan_account_id=$1`,
	"MEMBERSHIPS": `SELECT id,jsonb_build_object('id',id,'permissions',permissions,'state',state,'created_at',created_at,
  'accepted_at',accepted_at,'ended_at',ended_at) FROM provider_staff WHERE account_id=$1`,
	"TIMESHEETS": `SELECT id,jsonb_build_object('id',id,'state',state,'break_seconds',break_seconds,'worked_seconds',worked_seconds,
  'amount_minor',amount_minor,'currency',currency,'submitted_at',submitted_at,'reviewed_at',reviewed_at)
  FROM artisan_timesheets WHERE submitted_by=$1`,
	"ATTENDANCE": `SELECT ca.id,jsonb_build_object('id',ca.id,'lead',ca.lead_worker,'assigned_at',ca.assigned_at,
  'arrived_at',ca.arrived_at,'departed_at',ca.departed_at,'released_at',ca.released_at)` + attendanceFrom + `
  WHERE g.account_id=$1`,
	"POLICIES": `SELECT id,jsonb_build_object('id',id,'kind',kind,'starts_at',starts_at,'ends_at',ends_at)
  FROM provider_cover_versions WHERE subject_type='USER' AND subject_id=$1`,
	"WORKSPACES": `SELECT id,jsonb_build_object('id',id,'legal_type',legal_type,'closed_at',closed_at)
  FROM provider_workspaces WHERE created_by=$1`,
	"REQUESTS": `SELECT id,jsonb_build_object('id',id,'action',action,'state',state,'policy',policy,'created_at',created_at,
  'resolved_at',resolved_at) FROM provider_privacy_requests WHERE owner_id=$1`,
}

func (s *svc) privacyRecords(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	source := r.URL.Query().Get("source")
	query, ok := personalRecords[source]
	if !ok {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a supported personal record source."))
		return
	}
	var before *ids.ID
	if cursor := r.URL.Query().Get("before"); cursor != "" {
		v, e := ids.ParseV7(cursor)
		if e != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Invalid record cursor."))
			return
		}
		before = &v
	}
	var data []json.RawMessage
	var next *ids.ID
	err = database.WithTx(r.Context(), s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return e
		}
		actor := domainkit.ActorID(ctx)
		var allowed bool
		e := tx.QueryRow(ctx, `SELECT true FROM provider_privacy_requests WHERE id=$1 AND owner_id=$2 AND state='COMPLETED'
  AND action IN ('ACCESS','EXPORT') AND outcome='APPROVED' AND valid_until>clock_timestamp() FOR SHARE`, id, actor).Scan(&allowed)
		if errors.Is(e, pgx.ErrNoRows) {
			return privacyMissing()
		}
		if e != nil {
			return e
		}
		rows, e := tx.Query(ctx, "SELECT page.id,page.data FROM ("+query+") AS page(id,data) WHERE ($2::uuid IS NULL OR page.id<$2) ORDER BY page.id DESC LIMIT 51", actor, before)
		if e != nil {
			return e
		}
		data = []json.RawMessage{}
		var last ids.ID
		for rows.Next() {
			if len(data) == 50 {
				next = &last
				break
			}
			var row json.RawMessage
			if e = rows.Scan(&last, &row); e != nil {
				rows.Close()
				return e
			}
			data = append(data, row)
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return e
		}
		return s.rt.Commit(ctx, tx, domainkit.Change{Audit: &audit.Event{Action: "privacy.records_read", TargetType: "privacy_request", TargetID: id, Changes: map[string]any{"source": source, "record_count": len(data)}}})
	})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"source": source, "items": data, "next_before": next})
}

// The outcome is immutable evidence of a past decision. It does not expose
// the account details that are available only in the temporary export.
func recordPrivacyOutcome(ctx context.Context, tx pgx.Tx, p privacyTask) error {
	var retired int64
	if p.Action != "CORRECT" {
		tag, e := tx.Exec(ctx, `UPDATE provider_privacy_requests SET valid_until=clock_timestamp()
 WHERE owner_id=$1 AND action IN ('ACCESS','EXPORT') AND valid_until>clock_timestamp()`, p.Owner)
		if e != nil {
			return e
		}
		retired = tag.RowsAffected()
	}
	_, e := tx.Exec(ctx, `INSERT INTO provider_privacy_outcomes(request_id,action,account_version,profile_version,optional_contact_blocked,
 assistance_revoked,unlisted,display_name_erased,retired_exports)
 SELECT $1,$2,a.version,f.version,coalesce(x.restricted AND NOT x.consent,false),x.assistant_id IS NULL,
 NOT coalesce(f.listed,false),$2='ERASE' AND a.display_name='Former provider' AND
  (f.account_id IS NULL OR (f.display_name='Former provider' AND cardinality(f.skills)=0 AND cardinality(f.regions)=0)),$4
 FROM domain_accounts a LEFT JOIN provider_privacy_preferences x ON x.account_id=a.id
 LEFT JOIN artisan_profiles f ON f.account_id=a.id WHERE a.id=$3`, p.ID, p.Action, p.Owner, retired)
	return e
}
