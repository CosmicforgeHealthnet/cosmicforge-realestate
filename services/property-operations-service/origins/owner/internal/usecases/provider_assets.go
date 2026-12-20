package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func (s *Service) ProviderAsset(ctx context.Context, subj authz.Subject, job ids.ID, in *domainkit.AssetServiceReport) (out domainkit.AssetHistory, err error) {
	provider, err := s.requireProvider(ctx, subj, platform.DomainArtisan)
	if err != nil {
		return out, err
	}
	return s.assetHistory(ctx, job, provider, in)
}
func (s *Service) MaintenanceAsset(ctx context.Context, subj authz.Subject, id ids.ID) (out domainkit.AssetHistory, err error) {
	m, err := s.GetMaintenance(ctx, subj, id)
	if err != nil {
		return out, err
	}
	if m.Job == nil || m.Job.ProviderRef == nil {
		return out, notFound("maintenance_job")
	}
	return s.assetHistory(ctx, m.Job.ID, *m.Job.ProviderRef, nil)
}

func (s *Service) assetHistory(ctx context.Context, job, provider ids.ID, in *domainkit.AssetServiceReport) (out domainkit.AssetHistory, err error) {
	err = s.InTx(ctx, func(ctx context.Context) error {
		tx := mustTx(ctx)
		var evidence json.RawMessage
		e := tx.QueryRow(ctx, `SELECT a.id,j.id,m.id,j.version,a.name,coalesce(a.model,''),coalesce(a.serial_number,''),coalesce(a.installed_on::text,''),coalesce(a.warranty_until::text,''),
 j.currency,j.status,coalesce(w.id::text,''),coalesce(w.status,''),coalesce(w.ends_on::text,''),coalesce(c.status,''),
 coalesce((SELECT to_jsonb(e.evidence_media_ids) FROM maintenance_job_events e WHERE e.job_id=j.id AND e.event_type='COMPLETION_SUBMITTED' AND e.source='ARTISAN_SERVICE' ORDER BY e.recorded_at DESC,e.id DESC LIMIT 1),'[]'::jsonb)
 FROM maintenance_jobs j JOIN maintenance_requests m ON m.id=j.request_id JOIN property_assets a ON a.id=m.asset_id AND a.property_id=m.property_id
 LEFT JOIN maintenance_warranties w ON w.job_id=j.id AND w.provider_ref=j.provider_ref
 LEFT JOIN maintenance_requests c ON c.id=w.claim_request_id
 WHERE j.id=$1 AND j.provider_ref=$2 AND j.status<>'CANCELLED' AND m.status<>'CANCELLED'
 FOR UPDATE OF j`, job, provider).Scan(&out.AssetID, &out.JobID, &out.RequestID, &out.Version, &out.Name, &out.Model, &out.Serial, &out.Installed, &out.WarrantyUntil, &out.Currency, &out.State, &out.WarrantyRef, &out.WarrantyState, &out.CoverageThrough, &out.ClaimState, &evidence)
		if isNoRows(e) {
			return notFound("maintenance_job")
		}
		if e != nil {
			return e
		}
		if in != nil {
			if !in.Valid() {
				return apperrors.InvalidRequest("Specify the assigned asset, current job version and technical findings.")
			}
			if in.AssetID != out.AssetID || out.State != "ACCEPTED" || len(evidence) <= 2 {
				return conflict("ASSET_CHANGED", "Accepted maintenance and its original completion evidence are required.")
			}
			if e = readAssetReports(ctx, tx, &out); e != nil {
				return e
			}
			if out.RecordDigest == in.Digest() {
				return nil
			}
			if out.RecordDigest != "" || in.Version != out.Version || in.NextDue != nil && !in.NextDue.After(time.Now()) {
				return conflict("ASSET_CHANGED", "Review the existing report and job version.")
			}
			if _, e = tx.Exec(ctx, "INSERT INTO provider_asset_service_records(job_id,asset_id,provider_ref,source_version,source_evidence,report) VALUES($1,$2,$3,$4,$5,$6)", job, out.AssetID, provider, in.Version, evidence, in); e != nil {
				return e
			}
		}
		return readAssetReports(ctx, tx, &out)
	})
	return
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
