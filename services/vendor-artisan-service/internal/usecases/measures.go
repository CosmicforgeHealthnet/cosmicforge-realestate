package usecases

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/vitals"

// measures are the counts that show work of vendors and artisans which does not move on.
var measures = []vitals.Measure{
	`SELECT 'events','consumer_failures_24h',failure_class,count(*)::float8 FROM provider_event_failures WHERE id>':day'::uuid GROUP BY failure_class`,
	`SELECT 'tasks','failing','CONSECUTIVE_3',count(*)::float8 FROM provider_sweep_observations WHERE consecutive_failures>=3`,
	`SELECT 'tasks','oldest_run_seconds','ANY',coalesce(extract(epoch FROM now()-min(observed_at)),0)::float8 FROM provider_sweep_observations`,
	`SELECT 'money','payments_overdue','RECONCILE',count(*)::float8 FROM vendor_payment_operations WHERE reconcile_at<now()-interval '30 minutes'`,
}
