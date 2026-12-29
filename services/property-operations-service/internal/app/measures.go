package app

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/vitals"

// ownerMeasures are read from the database of owners.
var ownerMeasures = []vitals.Measure{
	`SELECT 'events','consumer_failures_24h',failure_class,count(*)::float8 FROM owner_event_review WHERE id>':day'::uuid GROUP BY failure_class`,
	`SELECT 'money','booking_payment_mismatch','MISMATCH',count(*)::float8 FROM shortlet_bookings b JOIN financial_core_business_bindings c ON c.business_type='shortlet_booking' AND c.business_id=b.id WHERE c.observed_state IN ('INITIALIZED','FAILED','CANCELLED') AND (b.paid_minor>0 OR b.status IN ('CONFIRMED','CHECKED_IN'))`,
}

// businessMeasures are read from the database of companies.
var businessMeasures = []vitals.Measure{
	`SELECT 'events','consumer_failures_24h',failure_class,count(*)::float8 FROM event_failures WHERE id>':day'::uuid GROUP BY failure_class`,
	`SELECT 'events','partner_webhooks_dead','QUARANTINED',count(*)::float8 FROM partner_webhook_deliveries WHERE status='QUARANTINED'`,
	`SELECT 'events','channel_failures_24h',classification,count(*)::float8 FROM channel_sync_failures WHERE id>':day'::uuid GROUP BY classification`,
}
