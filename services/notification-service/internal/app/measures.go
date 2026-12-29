package app

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/vitals"

// Measures are the counts that show messages which do not arrive.
var Measures = []vitals.Measure{
	`SELECT 'delivery','attempts_1h',outcome,count(*)::float8 FROM delivery_attempts WHERE attempt_id>':hour'::uuid GROUP BY outcome`,
	`SELECT 'delivery','provider_setting_refused_1h','ANY',count(*)::float8 FROM delivery_attempts WHERE attempt_id>':hour'::uuid AND error_code LIKE '%PROVIDER_CONFIGURATION'`,
	`SELECT 'delivery','given_up_24h',channel,count(*)::float8 FROM notification_deliveries WHERE delivery_id>':day'::uuid AND status='FAILED_FINAL' GROUP BY channel`,
	`SELECT 'delivery','bounced_24h',channel,count(*)::float8 FROM notification_deliveries WHERE delivery_id>':day'::uuid AND receipt_status='BOUNCED' GROUP BY channel`,
	`SELECT 'delivery','waiting_oldest_seconds','WAITING',coalesce(extract(epoch FROM now()-min(created_at)),0)::float8 FROM notification_deliveries WHERE status IN ('QUEUED','DISPATCHING','RETRY_SCHEDULED')`,
}
