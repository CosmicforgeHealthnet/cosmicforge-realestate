package customer

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/vitals"

// measures shows checkouts that wait for a payment result, customer cases past
// their answer date, lists that cannot be brought up to date and accounts that
// should be closed already.
var measures = []vitals.Measure{
	`SELECT 'money','checkouts_oldest_seconds','PAYMENT_PENDING',coalesce(extract(epoch FROM now()-min(updated_at)),0)::float8 FROM checkouts WHERE state='PAYMENT_PENDING'`,
	`SELECT 'customers','cases_overdue',area,count(*)::float8 FROM market_cases WHERE state IN ('OPEN','IN_REVIEW','APPEALED') AND respond_by<now() GROUP BY area`,
	`SELECT 'customers','urgent_oldest_seconds','OPEN',coalesce(extract(epoch FROM now()-min(created_at)),0)::float8 FROM market_cases WHERE state='OPEN' AND priority='URGENT' AND assignee_id IS NULL`,
	`SELECT 'customers','records_failing','WAITING',count(*)::float8 FROM market_record_sync WHERE due_at IS NOT NULL AND attempts>=5`,
	`SELECT 'customers','closures_overdue','WAITING',count(*)::float8 FROM market_closures WHERE state='WAITING' AND closes_at<now()-interval '1 day'`,
}
