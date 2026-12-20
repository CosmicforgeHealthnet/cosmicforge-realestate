package businesshttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func (h *Handler) internalAssetHistory(w http.ResponseWriter, r *http.Request) {
	h.assignmentAsset(w, r, true, nil)
}
func (h *Handler) internalAssetReport(w http.ResponseWriter, r *http.Request) {
	var in domainkit.AssetServiceReport
	if !decode(w, r, &in) {
		return
	}
	h.assignmentAsset(w, r, true, &in)
}
func (h *Handler) staffAssetHistory(w http.ResponseWriter, r *http.Request) {
	h.assignmentAsset(w, r, false, nil)
}
func (h *Handler) assignmentAsset(w http.ResponseWriter, r *http.Request, partner bool, in *domainkit.AssetServiceReport) {
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var out domainkit.AssetHistory
	ctx := r.Context()
	var org, actor ids.ID
	if partner {
		p, err := partnerCaller(r)
		if err != nil || p.Service != platform.ArtisanService {
			reply(w, r, 0, nil, apperrors.PermissionDenied("Assigned Artisan required."))
			return
		}
		org = p.Delegation.OrganizationID
		actor, e = ids.ParseV7(r.URL.Query().Get("account_id"))
		if e != nil {
			reply(w, r, 0, nil, apperrors.InvalidRequest("Specify the assigned account."))
			return
		}
	} else {
		t, _, err := h.authorize(ctx, h.Auth.Service.Pool, "maintenance:read", "COMPANY", ids.Nil, false)
		if err != nil {
			reply(w, r, 0, nil, err)
			return
		}
		org = t.Organisation
	}
	e = withServiceTx(ctx, h, func(ctx context.Context, tx pgx.Tx) error {
		pair, err := opsLock[OpsRecord](ctx, tx, "provider_assignment_refs", org, id)
		if err != nil {
			return opsNotFound(err)
		}
		if partner {
			err = partnerOwns(platform.ArtisanService, opsDomains["provider_assignment"], pair, actor)
		} else {
			_, _, err = h.authorize(ctx, tx, "maintenance:read", "PROPERTY", pair.ScopeID, false)
		}
		if err != nil {
			return err
		}
		var evidence json.RawMessage
		var verified bool
		err = tx.QueryRow(ctx, `WITH RECURSIVE tree(id) AS (
 SELECT $3::uuid UNION SELECT g.child_id FROM tree t JOIN inventory_edges g ON g.parent_id=t.id WHERE g.organisation_id=$1 AND g.relation='CONTAINS')
 SELECT n.id,a.id,w.id,a.version,n.name,coalesce(n.attributes->>'model',''),coalesce(n.attributes->>'serial',''),coalesce(n.attributes->>'installed_at',''),coalesce(n.attributes->>'warranty_until',''),
 n.currency,a.state,coalesce(a.attributes->>'warranty_reference',''),coalesce(l.state,''),coalesce(l.ends_at::date::text,''),CASE WHEN l.last_action IN ('CLAIM','RECORD_CLAIM_OUTCOME') THEN l.last_action ELSE '' END,a.evidence_refs,w.state='VERIFIED',
 (SELECT jsonb_build_object('id',p.id,'version',p.version,'kind',p.kind,'state',p.state,'due_on',o.due_on,
 'next_due_on',CASE WHEN p.state='ACTIVE' THEN p.attributes->>'next_due_on' END)
 FROM preventive_occurrences o JOIN preventive_schedules p ON p.id=o.schedule_id AND p.organisation_id=o.organisation_id AND p.property_id=o.property_id
 WHERE o.organisation_id=w.organisation_id AND o.property_id=w.property_id AND o.work_order_id=w.id AND p.subject_id=n.id AND w.kind='PREVENTIVE')
 FROM provider_assignment_refs a JOIN work_orders w ON w.id=a.parent_id AND w.organisation_id=a.organisation_id AND w.property_id=a.property_id
 JOIN inventory_nodes n ON n.id=w.subject_id AND n.organisation_id=w.organisation_id AND n.kind='ASSET'
 JOIN tree ON tree.id=n.id
 LEFT JOIN LATERAL(SELECT id,state,ends_at,last_action FROM warranties WHERE organisation_id=a.organisation_id AND property_id=a.property_id AND subject_id=n.id AND kind='WORKMANSHIP' AND counterparty_reference=a.counterparty_reference AND attributes->>'work_order_id'=w.id::text ORDER BY created_at DESC LIMIT 1)l ON true
 WHERE a.organisation_id=$1 AND a.id=$2 AND a.kind='ARTISAN' AND a.state IN ('ACCEPTED','ON_SITE','COMPLETED') AND w.state<>'CANCELLED'
 FOR SHARE OF w,n`, org, id, pair.ScopeID).Scan(&out.AssetID, &out.JobID, &out.RequestID, &out.Version, &out.Name, &out.Model, &out.Serial, &out.Installed, &out.WarrantyUntil, &out.Currency, &out.State, &out.WarrantyRef, &out.WarrantyState, &out.CoverageThrough, &out.ClaimState, &evidence, &verified, &out.Plan)
		if err != nil {
			return opsNotFound(err)
		}
		if out.Plan != nil && !out.Plan.Valid() {
			return apperrors.Conflict("PREVENTIVE_CHANGED", "Check the current preventive schedule before recording this visit.")
		}
		if in != nil {
			if !in.Valid() {
				return apperrors.InvalidRequest("Specify the assigned asset, current job version and technical findings.")
			}
			if in.AssetID != out.AssetID || out.State != "COMPLETED" || !verified || len(evidence) <= 2 {
				return apperrors.Conflict("ASSET_CHANGED", "Verified work and its original completion evidence are required.")
			}
			if err = readAssetReports(ctx, tx, &out); err != nil {
				return err
			}
			if out.RecordDigest == in.Digest() {
				return nil
			}
			if out.RecordDigest != "" || in.Version != out.Version || in.NextDue != nil && !in.NextDue.After(time.Now()) {
				return apperrors.Conflict("ASSET_CHANGED", "Review the existing report and assignment version.")
			}
			if _, err = tx.Exec(ctx, "INSERT INTO provider_asset_service_records(job_id,asset_id,provider_ref,source_version,source_evidence,report) VALUES($1,$2,$3,$4,$5,$6)", id, out.AssetID, actor, in.Version, evidence, in); err != nil {
				return err
			}
		}
		return readAssetReports(ctx, tx, &out)
	})
	w.Header().Set("Cache-Control", "private, no-store")
	reply(w, r, 200, out, e)
}

const historySQL = `SELECT coalesce(jsonb_agg(jsonb_build_object('recorded_at',h.recorded_at,'report',h.report) ORDER BY h.recorded_at DESC,h.job_id),'[]'::jsonb) FROM
 (SELECT job_id,recorded_at,report FROM provider_asset_service_records WHERE asset_id=$1 ORDER BY recorded_at DESC,job_id LIMIT 25) h`

func readAssetReports(ctx context.Context, tx pgx.Tx, out *domainkit.AssetHistory) error {
	if e := tx.QueryRow(ctx, historySQL, out.AssetID).Scan(&out.History); e != nil {
		return e
	}
	var own domainkit.AssetServiceReport
	e := tx.QueryRow(ctx, "SELECT report FROM provider_asset_service_records WHERE job_id=$1 AND asset_id=$2", out.JobID, out.AssetID).Scan(&own)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil
	}
	if e != nil {
		return e
	}
	out.RecordDigest = own.Digest()
	return tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM provider_asset_service_records WHERE asset_id=$1 AND job_id<>$2 AND lower(report->>'fault')=lower($3::text))", out.AssetID, out.JobID, own.Fault).Scan(&out.RepeatedFault)
}
