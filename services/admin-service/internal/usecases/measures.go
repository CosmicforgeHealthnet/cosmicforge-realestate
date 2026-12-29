package usecases

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/vitals"

// measures shows orders about money that wait for a second person.
var measures = []vitals.Measure{
	`SELECT 'money','orders_oldest_seconds','WAITING',coalesce(extract(epoch FROM now()-min(updated_at)),0)::float8 FROM money_operations WHERE state IN ('PROPOSED','APPROVED')`,
}
