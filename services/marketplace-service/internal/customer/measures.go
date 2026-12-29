package customer

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/vitals"

// measures shows checkouts that wait for a payment result.
var measures = []vitals.Measure{
	`SELECT 'money','checkouts_oldest_seconds','PAYMENT_PENDING',coalesce(extract(epoch FROM now()-min(updated_at)),0)::float8 FROM checkouts WHERE state='PAYMENT_PENDING'`,
}
