package app

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/vitals"

// Measures are the counts that show files which are not processed.
var Measures = []vitals.Measure{
	`SELECT 'files','waiting_scan','WAITING',count(*)::float8 FROM media_objects WHERE status IN ('UPLOADED','SCANNING')`,
	`SELECT 'files','waiting_scan_oldest_seconds','WAITING',coalesce(extract(epoch FROM now()-min(coalesce(uploaded_at,created_at))),0)::float8 FROM media_objects WHERE status IN ('UPLOADED','SCANNING')`,
	`SELECT 'files','refused_24h',scan_status,count(*)::float8 FROM media_objects WHERE media_id>':day'::uuid AND scan_status IN ('INFECTED','FAILED') GROUP BY scan_status`,
	`SELECT 'files','deletion_oldest_seconds','PENDING',coalesce(extract(epoch FROM now()-min(created_at)),0)::float8 FROM deletion_requests WHERE status='PENDING'`,
}
