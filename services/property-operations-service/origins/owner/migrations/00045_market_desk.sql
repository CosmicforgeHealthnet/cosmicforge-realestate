-- +goose Up
-- The customer desk reads every record of one Marketplace customer.
CREATE INDEX inquiries_customer ON inquiries(customer_ref_id);
CREATE INDEX rental_applications_customer ON rental_applications(customer_ref_id);
CREATE INDEX application_participants_customer ON application_participants(customer_ref_id) WHERE customer_ref_id IS NOT NULL;
CREATE INDEX rental_offers_customer ON rental_offers(customer_ref_id);
CREATE INDEX agreements_customer ON agreements(customer_ref_id);
CREATE INDEX tenancies_agreement ON tenancies(agreement_id);
CREATE INDEX renewal_cases_all ON renewal_cases(tenancy_id);
CREATE INDEX commercial_lois_customer ON commercial_lois(applicant_ref_id);
CREATE INDEX sale_offers_customer ON sale_offers(buyer_ref_id);
CREATE INDEX sale_transactions_customer ON sale_transactions(buyer_ref_id) WHERE buyer_ref_id IS NOT NULL;
CREATE INDEX damage_claims_all ON damage_claims(booking_id);
CREATE INDEX land_parcels_reference ON land_parcels(upper(regexp_replace(parcel_ref,'[^A-Za-z0-9]','','g'))) WHERE status='ACTIVE';

-- +goose Down
DROP INDEX land_parcels_reference, damage_claims_all, sale_transactions_customer, sale_offers_customer, commercial_lois_customer, renewal_cases_all, tenancies_agreement, agreements_customer, rental_offers_customer, application_participants_customer, rental_applications_customer, inquiries_customer;
