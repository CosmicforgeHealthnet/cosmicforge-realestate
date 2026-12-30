package app

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/vitals"

// Measures are the counts that show checks which do not move on.
var Measures = []vitals.Measure{
	`SELECT 'verification','provider_calls_1h',outcome,count(*)::float8 FROM provider_requests WHERE provider_request_id>':hour'::uuid GROUP BY outcome`,
	`SELECT 'verification','attempts_unresolved',state,count(*)::float8 FROM verification_attempts WHERE state='UNKNOWN' OR state='FAILED' AND attempt_id>':day'::uuid GROUP BY state`,
	`SELECT 'verification','processing_oldest_seconds','PROCESSING',coalesce(extract(epoch FROM now()-min(updated_at)),0)::float8 FROM verification_cases WHERE status IN ('SUBMITTED','PROCESSING')`,
	`SELECT 'verification','reviews_open',status,count(*)::float8 FROM manual_reviews WHERE status<>'DECIDED' GROUP BY status`,
	`SELECT 'verification','reviews_oldest_seconds','OPEN',coalesce(extract(epoch FROM now()-min(created_at)),0)::float8 FROM manual_reviews WHERE status<>'DECIDED'`,
	`SELECT 'verification','past_expiry','VERIFIED',count(*)::float8 FROM verification_cases WHERE status='VERIFIED' AND expires_at<now()-interval '1 hour'`,
	`SELECT 'verification','withdrawals_oldest_seconds','PENDING',coalesce(extract(epoch FROM now()-min(updated_at)),0)::float8 FROM financial_attestations WHERE state='WITHDRAWAL_PENDING'`,
	`SELECT 'linking','reviews_oldest_seconds','OPEN',coalesce(extract(epoch FROM now()-min(updated_at)),0)::float8 FROM ownesto_links WHERE suspended_for='REPORT' AND cleared_at IS NULL OR sharing='HELD' AND state<>'REVOKED'`,
	`SELECT 'linking','messages_oldest_seconds','QUEUED',coalesce(extract(epoch FROM now()-min(created_at)),0)::float8 FROM ownesto_link_alerts WHERE state='QUEUED'`,
	`SELECT 'linking','messages_failed',state,count(*)::float8 FROM ownesto_link_alerts WHERE state='FAILED' AND next_attempt_at IS NULL AND id>':day'::uuid GROUP BY state`,
	`SELECT 'linking','reported_1d','REPORTED',count(*)::float8 FROM ownesto_link_events WHERE action='REPORTED' AND id>':day'::uuid`,
}
