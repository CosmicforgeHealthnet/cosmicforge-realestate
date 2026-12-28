package customer

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/oversight"

// The lists this service offers to platform administration. Each names its
// exact columns: evidence, tokens, secrets and free text stay here.
var views = []oversight.View{
	{Name: "accounts", Title: "Accounts", From: "domain_accounts", Key: "id",
		Columns: []string{"id", "email", "phone", "display_name", "roles", "status", "email_verified_at", "phone_verified_at", "version", "created_at"},
		Filters: map[string]string{"status": "status", "email": "email", "phone": "phone"},
		State:   "status", Time: "created_at", Personal: true},
	{Name: "marketplace-listings", Title: "Listings shown in the marketplace", From: "owner_listings", Key: "listing_id",
		Columns: []string{"listing_id AS id", "property_id", "title", "status", "version_no", "created_at", "updated_at"},
		Filters: map[string]string{"status": "status", "property_id": "property_id"},
		State:   "status", Time: "created_at"},
	{Name: "marketplace-connections", Title: "Company supply connections", From: "supply_connections", Key: "id",
		Columns: []string{"id", "organisation_id", "property_id", "state", "validated_at", "version", "created_at", "updated_at"},
		Filters: map[string]string{"state": "state", "organisation_id": "organisation_id", "property_id": "property_id"},
		State:   "state", Time: "created_at"},
	{Name: "marketplace-checkouts", Title: "Stay checkouts", From: "checkouts", Key: "id",
		Columns: []string{"id", "account_id", "organisation_id", "property_id", "product_id", "date_from", "date_to", "quantity", "amount_minor", "currency", "state", "financial_state", "business_reservation_id", "created_at", "updated_at"},
		Filters: map[string]string{"state": "state", "account_id": "account_id", "organisation_id": "organisation_id", "property_id": "property_id"},
		State:   "state", Time: "created_at", Amount: "amount_minor", Currency: "currency"},
	{Name: "marketplace-orders", Title: "Goods and service checkouts", From: "commerce_checkouts c LEFT JOIN commerce_collections p ON p.checkout_id=c.id", Key: "c.id",
		Columns: []string{"c.id", "c.account_id", "c.state", "c.pending_action", "p.payment_state", "p.intent_ref", "c.version", "c.created_at"},
		Filters: map[string]string{"state": "c.state", "account_id": "c.account_id", "payment_state": "p.payment_state"},
		State:   "c.state", Time: "c.created_at"},
	{Name: "listing-reports", Title: "Listings that customers reported", From: "owner_listing_reports", Key: "id",
		Columns: []string{"id", "listing_id", "customer_account_id", "report_type", "created_at"},
		Filters: map[string]string{"listing_id": "listing_id", "report_type": "report_type", "customer_account_id": "customer_account_id"},
		State:   "report_type", Time: "created_at"},
	{Name: "stay-reviews", Title: "Reviews of stays", From: "stay_reviews", Key: "id",
		Columns: []string{"id", "checkout_id", "account_id", "rating", "body", "created_at"},
		Filters: map[string]string{"account_id": "account_id", "checkout_id": "checkout_id", "rating": "rating"},
		State:   "rating", Time: "created_at"},
	{Name: "manager-offers", Title: "Manager prices shown to customers", From: "manager_offers", Key: "price_book_id",
		Columns: []string{"price_book_id AS id", "profile_id", "service_code", "property_category", "region_code", "currency", "model", "from_price_minor", "live", "updated_at"},
		Filters: map[string]string{"live": "live", "profile_id": "profile_id", "region_code": "region_code"},
		State:   "live", Time: "updated_at"},
}
