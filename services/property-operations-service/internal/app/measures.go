package app

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/vitals"

// canonicalMeasures show what waits for a reviewer and what did not finish.
var canonicalMeasures = []vitals.Measure{
	`SELECT 'property','reviews_oldest_seconds','LEGAL_REVIEW',coalesce(extract(epoch FROM now()-min(created_at)),0)::float8 FROM property_operations.legal_reviews WHERE state='REQUESTED'
 UNION ALL SELECT 'property','reviews_oldest_seconds','PURCHASE',coalesce(extract(epoch FROM now()-min(updated_at)),0)::float8 FROM property_operations.acquisitions WHERE state='OPEN' AND title_state='UNDER_REVIEW'
 UNION ALL SELECT 'property','reviews_oldest_seconds','CLAIM',coalesce(extract(epoch FROM now()-min(updated_at)),0)::float8 FROM property_operations.property_claims WHERE state IN ('UNDER_REVIEW','CONTESTED')
 UNION ALL SELECT 'property','reviews_oldest_seconds','CASE',coalesce(extract(epoch FROM now()-min(created_at)),0)::float8 FROM property_operations.risk_cases WHERE state IN ('OPEN','APPEALED')
 UNION ALL SELECT 'property','reviews_oldest_seconds','PLACE_REVIEW',coalesce(extract(epoch FROM now()-min(updated_at)),0)::float8 FROM property_operations.place_reviews WHERE state IN ('CHALLENGED','APPEALED')`,
	// A lock that still accepts an ended code, and a device that lets nobody in.
	`SELECT 'property','access_oldest_seconds','RESET_DUE',coalesce(extract(epoch FROM now()-min(updated_at)),0)::float8 FROM property_operations.access_passes WHERE reset_due
 UNION ALL SELECT 'property','access_oldest_seconds','DEVICE_FAILED',coalesce(extract(epoch FROM now()-min(device_failed_at)),0)::float8 FROM property_operations.access_passes WHERE device_failed_at IS NOT NULL AND state='ISSUED'
 UNION ALL SELECT 'property','access_oldest_seconds','NOT_ENDED',greatest(coalesce(extract(epoch FROM now()-min(ends_at)),0),0)::float8 FROM property_operations.access_passes WHERE state='ISSUED'`,
	// A holder who does not answer, or agreed and did not do it.
	`SELECT 'property','remedies_late',state,count(*)::float8 FROM property_operations.remedies WHERE state='ASKED' AND answer_by<now() OR state='ACCEPTED' AND coalesce(due_on::timestamptz+interval '1 day',updated_at+interval '30 days')<now() GROUP BY state`,
	`SELECT 'property','claim_conflicts',state,count(*)::float8 FROM property_operations.property_claims WHERE state='CONFLICT' OR state='APPROVED' AND updated_at<now()-interval '15 minutes' GROUP BY state`,
	`SELECT 'property','notices_oldest_seconds','DUE',coalesce(extract(epoch FROM now()-min(created_at)),0)::float8 FROM property_operations.claim_notices WHERE state='DUE'`,
	// The place is held, the project ended, and its buildings are not in the
	// property record.
	`SELECT 'property','units_not_recorded','BUILT',count(*)::float8 FROM property_operations.customer_project_units u JOIN property_operations.customer_projects p ON p.id=u.project_id JOIN property_operations.acquisitions a ON a.id=p.acquisition_id
 WHERE u.state='BUILT' AND u.record_id IS NULL AND p.state='COMPLETED' AND a.state IN ('ATTACHED','TRANSFERRED') AND greatest(u.updated_at,a.updated_at)<now()-interval '15 minutes'`,
}

// ownerMeasures are read from the database of owners.
var ownerMeasures = []vitals.Measure{
	`SELECT 'events','consumer_failures_24h',failure_class,count(*)::float8 FROM owner_event_review WHERE id>':day'::uuid GROUP BY failure_class`,
	`SELECT 'money','booking_payment_mismatch','MISMATCH',count(*)::float8 FROM shortlet_bookings b JOIN financial_core_business_bindings c ON c.business_type='shortlet_booking' AND c.business_id=b.id WHERE c.observed_state IN ('INITIALIZED','FAILED','CANCELLED') AND (b.paid_minor>0 OR b.status IN ('CONFIRMED','CHECKED_IN'))`,
	// What customers paid counts for them only once it is divided.
	`SELECT 'money','customer_payments_stuck','OWNER_LATE',count(*)::float8 FROM customer_collections WHERE state IN ('OPEN','LEFT_TO_OWNER') AND next_attempt_at<now()-interval '30 minutes'
 UNION ALL SELECT 'money','customer_payments_stuck','OWNER_NOT_DIVIDED',count(*)::float8 FROM customer_collections WHERE state='OPEN' AND attempts>=8
 UNION ALL SELECT 'money','customer_payments_stuck','OWNER_MUST_DIVIDE',count(*)::float8 FROM customer_collections WHERE state='LEFT_TO_OWNER' AND created_at<now()-interval '2 days'`,
}

// businessMeasures are read from the database of companies.
var businessMeasures = []vitals.Measure{
	`SELECT 'events','consumer_failures_24h',failure_class,count(*)::float8 FROM event_failures WHERE id>':day'::uuid GROUP BY failure_class`,
	`SELECT 'money','customer_payments_stuck','COMPANY_LATE',count(*)::float8 FROM customer_collections WHERE state IN ('OPEN','DIVIDED') AND next_attempt_at<now()-interval '30 minutes'
 UNION ALL SELECT 'money','customer_payments_stuck','COMPANY_NOT_SETTLED',count(*)::float8 FROM customer_collections WHERE state='DIVIDED' AND created_at<now()-interval '5 days'`,
	`SELECT 'events','partner_webhooks_dead','QUARANTINED',count(*)::float8 FROM partner_webhook_deliveries WHERE status='QUARANTINED'`,
	`SELECT 'events','channel_failures_24h',classification,count(*)::float8 FROM channel_sync_failures WHERE id>':day'::uuid GROUP BY classification`,
}
