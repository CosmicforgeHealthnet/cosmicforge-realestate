package usecases

import (
	"context"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type assignedAssetWork struct {
	Job          ids.ID
	Request      ids.ID
	Organisation *ids.ID
}

func assignedAsset(ctx context.Context, q querier, id ids.ID) (assignedAssetWork, error) {
	var work assignedAssetWork
	e := q.QueryRow(ctx, `SELECT job_id,owner_request_id,NULL::uuid FROM owner_work_requests
 WHERE id=$1 AND provider_ref=$2 AND job_id IS NOT NULL AND status IN ('ASSIGNED','IN_PROGRESS','COMPLETION_REVIEW','COMPLETED','REWORK','DISPUTED')
 UNION ALL SELECT business_assignment_id,work_order_id,organisation_id FROM work_requests
 WHERE id=$1 AND artisan_account_id=$2 AND state IN ('ACCEPTED','ON_SITE','COMPLETED')`, id, domainkit.ActorID(ctx)).Scan(&work.Job, &work.Request, &work.Organisation)
	if errors.Is(e, pgx.ErrNoRows) {
		return work, apperrors.NotFound("ASSET_WORK_NOT_FOUND", "No assigned asset service job.")
	}
	return work, e
}
func (s *svc) assetSource(ctx context.Context, work assignedAssetWork, in *domainkit.AssetServiceReport) (out domainkit.AssetHistory, e error) {
	actor := domainkit.ActorID(ctx)
	method, key := "GET", ""
	var body any
	if in != nil {
		if !in.Valid() {
			return out, apperrors.InvalidRequest("Specify the assigned asset, current job version, technical findings and any replaced part identifiers.")
		}
		key = "asset-" + work.Job.String() + "-" + in.Digest()
		method = "POST"
		body = in
	}
	if work.Organisation == nil {
		e = s.rt.CallOwner(ctx, actor, method, "/maintenance-jobs/"+work.Job.String()+"/asset-service", key, body, &out)
	} else {
		e = s.rt.CallBusiness(ctx, *work.Organisation, method, "/provider-assignments/"+work.Job.String()+"/asset-service?account_id="+actor.String(), key, body, &out)
	}
	if e != nil {
		return out, e
	}
	if out.Plan != nil && (work.Organisation == nil || !out.Plan.Valid()) || out.JobID != work.Job || out.RequestID != work.Request || out.AssetID.ValidateV7() != nil || out.Version < 1 || out.State == "" || in != nil && (out.AssetID != in.AssetID || out.RecordDigest != in.Digest() || out.State != "ACCEPTED" && out.State != "COMPLETED") {
		return out, apperrors.Conflict("ASSET_CHANGED", "Source assignment or service record changed.")
	}
	return out, nil
}
func (s *svc) assetHistory(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	work, e := assignedAsset(r.Context(), s.rt.Pool, id)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	out, e := s.assetSource(r.Context(), work, nil)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, out)
}
func (s *svc) recordAsset(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var work assignedAssetWork
	var in domainkit.AssetServiceReport
	var out domainkit.AssetHistory
	pre := func(ctx context.Context) error {
		var err error
		work, err = assignedAsset(ctx, s.rt.Pool, id)
		if err != nil {
			return err
		}
		out, err = s.assetSource(ctx, work, &in)
		return err
	}
	s.rt.CommandWithPre(w, r, "asset.service_record", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		current, err := assignedAsset(ctx, tx, id)
		if err != nil {
			return domainkit.Change{}, err
		}
		if current.Job != work.Job || current.Request != work.Request {
			return domainkit.Change{}, apperrors.Conflict("ASSET_CHANGED", "Review the current source assignment.")
		}
		var owner, business *ids.ID
		if work.Organisation == nil {
			owner = &id
		} else {
			business = &id
		}
		// Business owns the preventive schedule, including pauses and
		// retirement. Keep the report recommendation without a second alarm.
		due := in.NextDue
		if out.Plan != nil {
			due = nil
		}
		tag, err := tx.Exec(ctx, `INSERT INTO artisan_asset_service_refs(id,owner_work_id,business_work_id,account_id,asset_id,source_job,report_digest,next_due)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`, id, owner, business, domainkit.ActorID(ctx), out.AssetID, work.Job, out.RecordDigest, due)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() == 0 {
			var same bool
			if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM artisan_asset_service_refs WHERE id=$1 AND source_job=$2 AND account_id=$3 AND report_digest=$4)", id, work.Job, domainkit.ActorID(ctx), out.RecordDigest).Scan(&same); err != nil {
				return domainkit.Change{}, err
			}
			if !same {
				return domainkit.Change{}, apperrors.Conflict("ASSET_CHANGED", "This work already has a different service report.")
			}
			return domainkit.Change{Body: out}, nil
		}
		if err = s.emit(ctx, tx, "artisan.asset.serviced.v1", "asset_service", id, map[string]any{"id": id, "state": "RECORDED"}); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: out, Audit: &audit.Event{Action: "asset.service_recorded", TargetType: "asset_service", TargetID: id}}, nil
	})
}

func (s *svc) sweepAssetServices(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `WITH due AS(SELECT id FROM artisan_asset_service_refs WHERE next_due<=now() AND due_sent_at IS NULL ORDER BY next_due,id LIMIT 100 FOR UPDATE SKIP LOCKED)
 UPDATE artisan_asset_service_refs a SET due_sent_at=now() FROM due WHERE a.id=due.id RETURNING a.id`)
		if e != nil {
			return e
		}
		list, e := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
		if e != nil {
			return e
		}
		for _, id := range list {
			if e = s.emit(ctx, tx, "artisan.asset.serviced.v1", "asset_service", id, map[string]any{"id": id, "state": "DUE"}); e != nil {
				return e
			}
		}
		return nil
	})
}

func (s *svc) artisanWarranties(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT w1.id,`+workmanshipProjection+`||jsonb_build_object('booking_id',b.id)
 FROM artisan_workmanship_warranties w1 JOIN artisan_service_bookings b ON b.id=w1.booking_id
 JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id
 WHERE m.account_id=$1 AND m.membership='OWNER' AND ($2::uuid IS NULL OR w1.id<$2) ORDER BY w1.id DESC LIMIT 51`)
}
