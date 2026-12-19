package usecases

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/jackc/pgx/v5"
)

// After the first accepted maintenance visit, the same buyer may connect
// a separately quoted series for the exact published service and property
// type. This call cannot schedule anything by itself or authorize a debit.
func recordMaintenanceSeries(ctx context.Context, tx pgx.Tx, b domainkit.Booking, in domainkit.BuyerBooking) error {
	if in.Maintenance == nil {
		return nil
	}
	if b.Terms.Contract == nil || *b.Terms.Contract != b.ID || b.Terms.Slot.Schedule == nil || b.Terms.Quote != nil || b.Terms.Slot.Schedule.Count < 2 {
		return slotChanged()
	}
	tag, e := tx.Exec(ctx, `INSERT INTO provider_package_maintenance(quote_id,contract_id,accepted_by)
 SELECT x.quote_id,c.contract_id,c.accepted_by FROM provider_mixed_checkouts x
 JOIN vendor_commerce_quotes q ON q.id=x.quote_id AND q.checkout_ref=$1 AND q.buyer_ref=$2 AND q.snapshot->>'kind'='SUPPLY_AND_MAINTAIN'
 JOIN vendor_checkout_holds h ON h.id=x.hold_id AND h.state='PAID'
 JOIN vendor_payment_operations a ON a.hold_id=h.id AND a.payment_state='VERIFIED_SUCCESS' AND a.allocation_ref IS NOT NULL
 JOIN vendor_seller_orders o ON o.id=x.order_id AND o.state='COLLECTED'
 JOIN artisan_service_bookings v ON v.id=x.booking_id AND v.buyer_ref=q.buyer_ref AND v.state='CONFIRMED' AND v.visit_state='COMPLETED'
 JOIN artisan_visit_history review ON review.booking_id=v.id AND review.action='accept' AND review.version=v.version AND review.digest=v.report_digest
 AND review.actor_ref=q.buyer_ref AND review.actor_domain='marketplace'
 JOIN artisan_contract_approvals c ON c.contract_id=$3 AND c.digest=$4 AND c.accepted_by=q.buyer_ref
 WHERE v.snapshot->'service'=$5::jsonb AND v.snapshot->>'property_type'=$6 AND v.snapshot#>>'{slot,region}'=$7
 AND NOT EXISTS(SELECT FROM vendor_order_lines l JOIN vendor_returns r ON r.line_id=l.id WHERE l.order_id=o.id)
 FOR SHARE OF h,a,o,v ON CONFLICT DO NOTHING`, *in.Maintenance, in.Buyer, b.ID, in.ContractQuote, b.Terms.Service, b.Terms.Property, b.Terms.Slot.Region)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return slotChanged()
	}
	return nil
}
