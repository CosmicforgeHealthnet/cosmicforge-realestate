# Provider operations, events and workers

Generated from the registered methods, caller restrictions, migration inventory and OpenAPI. Account access requires an active domain session. Each handler applies further checks for workspace ownership, staff scope, verification or the underlying transaction. Signed service calls also require the correct audience and delegated actor where applicable.

## Gateway operations

552 methods under /api/v1/vendor-artisan. See [OpenAPI](../../../contracts/public/openapi/artisan.yaml) for parameters, requests and responses.
The legacy /api/v1/artisan prefix uses the same handlers.

| Method and relative path | Access | Handler | Success | Idempotency header |
|---|---|---|---|---|
| DELETE /auth/sessions/{id} | Account | [revokeProviderSession](../../../services/vendor-artisan-service/internal/usecases/provider_sessions.go) | 204 | Declared |
| GET /account-links | Account | Shared domain runtime | 200 | Absent |
| GET /account-links/history | Account | Shared domain runtime | 200 | Absent |
| GET /account-links/notices | Account | Shared domain runtime | 200 | Absent |
| GET /artisan/analytics | Account | [dashboard](../../../services/vendor-artisan-service/internal/usecases/reporting.go) | 200 | Absent |
| GET /artisan/assets/{id}/service-history | Account | [assetHistory](../../../services/vendor-artisan-service/internal/usecases/asset_service.go) | 200 | Absent |
| GET /artisan/bookings | Account | [listBookings](../../../services/vendor-artisan-service/internal/usecases/service_bookings.go) | 200 | Absent |
| GET /artisan/bookings/{id}/payment | Account | [bookingPayment](../../../services/vendor-artisan-service/internal/usecases/booking_payment.go) | 200 | Absent |
| GET /artisan/calendar | Account | [serviceCalendar](../../../services/vendor-artisan-service/internal/usecases/service_calendar.go) | 200 | Absent |
| GET /artisan/contracts | Account | [contracts](../../../services/vendor-artisan-service/internal/usecases/contracts.go) | 200 | Absent |
| GET /artisan/contracts/{id}/occurrences | Account | [contracts](../../../services/vendor-artisan-service/internal/usecases/contracts.go) | 200 | Absent |
| GET /artisan/customers | Account | [contactList](../../../services/vendor-artisan-service/internal/usecases/crm_read.go) | 200 | Absent |
| GET /artisan/customers/exports/{id} | Account | [readContact](../../../services/vendor-artisan-service/internal/usecases/crm_read.go) | 200 | Absent |
| GET /artisan/customers/{id} | Account | [readContact](../../../services/vendor-artisan-service/internal/usecases/crm_read.go) | 200 | Absent |
| GET /artisan/emergency/availability | Account | [readDispatch](../../../services/vendor-artisan-service/internal/usecases/emergency_availability.go) | 200 | Absent |
| GET /artisan/job-requests | Account | [listJobRequests](../../../services/vendor-artisan-service/internal/usecases/job_requests.go) | 200 | Absent |
| GET /artisan/job-requests/{id}/clarifications | Account | [readJobClarifications](../../../services/vendor-artisan-service/internal/usecases/job_clarifications.go) | 200 | Absent |
| GET /artisan/jobs/{id}/access-instructions | Account | [jobAccess](../../../services/vendor-artisan-service/internal/usecases/job_access.go) | 200 | Absent |
| GET /artisan/jobs/{id}/field-status | Account | [fieldStatus](../../../services/vendor-artisan-service/internal/usecases/field_safety.go) | 200 | Absent |
| GET /artisan/jobs/{id}/source | Account | [jobOrigin](../../../services/vendor-artisan-service/internal/usecases/job_source.go) | 200 | Absent |
| GET /artisan/manpower/offers | Account | [readOfferings](../../../services/vendor-artisan-service/internal/usecases/service_offerings.go) | 200 | Absent |
| GET /artisan/service-warranties | Account | [serviceWarranties](../../../services/vendor-artisan-service/internal/usecases/service_warranty_claims.go) | 200 | Absent |
| GET /artisan/services | Account | [readOfferings](../../../services/vendor-artisan-service/internal/usecases/service_offerings.go) | 200 | Absent |
| GET /artisan/services/{id} | Account | [readOfferings](../../../services/vendor-artisan-service/internal/usecases/service_offerings.go) | 200 | Absent |
| GET /artisan/services/{id}/schema | Account | [readOfferings](../../../services/vendor-artisan-service/internal/usecases/service_offerings.go) | 200 | Absent |
| GET /artisan/slots | Account | [workerCalendar](../../../services/vendor-artisan-service/internal/usecases/service_slots.go) | 200 | Absent |
| GET /artisan/timesheets | Account | [timesheets](../../../services/vendor-artisan-service/internal/usecases/timesheets.go) | 200 | Absent |
| GET /artisan/timesheets/{id}/payment | Account | [crewPayment](../../../services/vendor-artisan-service/internal/usecases/crew_finance.go) | 200 | Absent |
| GET /artisan/trade-mappings | Account | [tradeMappings](../../../services/vendor-artisan-service/internal/usecases/trade_mappings.go) | 200 | Absent |
| GET /artisan/warranties | Account | [artisanWarranties](../../../services/vendor-artisan-service/internal/usecases/asset_service.go) | 200 | Absent |
| GET /artisan/workforce/alerts | Account | [workforceAlerts](../../../services/vendor-artisan-service/internal/usecases/workforce_alerts.go) | 200 | Absent |
| GET /artisan/workforce/availability | Account | [workforceAvailability](../../../services/vendor-artisan-service/internal/usecases/manpower.go) | 200 | Absent |
| GET /artisan/workforce/leave | Account | [workerLeave](../../../services/vendor-artisan-service/internal/usecases/worker_leave.go) | 200 | Absent |
| GET /auth/sessions | Account | [listProviderSessions](../../../services/vendor-artisan-service/internal/usecases/provider_sessions.go) | 200 | Absent |
| GET /brands | Account | [catalogueLabels](../../../services/vendor-artisan-service/internal/usecases/category_requests.go) | 200 | Absent |
| GET /capabilities | Account | [capabilities](../../../services/vendor-artisan-service/internal/usecases/grants.go) | 200 | Absent |
| GET /categories | Account | [categories](../../../services/vendor-artisan-service/internal/usecases/taxonomy.go) | 200 | Absent |
| GET /categories/{id}/children | Account | [categories](../../../services/vendor-artisan-service/internal/usecases/taxonomy.go) | 200 | Absent |
| GET /categories/{id}/schema | Account | [categorySchema](../../../services/vendor-artisan-service/internal/usecases/taxonomy.go) | 200 | Absent |
| GET /category-requests | Account | [categoryQueue](../../../services/vendor-artisan-service/internal/usecases/category_requests.go) | 200 | Absent |
| GET /collections | Account | [catalogueLabels](../../../services/vendor-artisan-service/internal/usecases/category_requests.go) | 200 | Absent |
| GET /combined/alerts | Account | [dashboard](../../../services/vendor-artisan-service/internal/usecases/reporting.go) | 200 | Absent |
| GET /combined/analytics | Account | [dashboard](../../../services/vendor-artisan-service/internal/usecases/reporting.go) | 200 | Absent |
| GET /combined/installation-earnings | Account | [installationQueue](../../../services/vendor-artisan-service/internal/usecases/combined_partnership.go) | 200 | Absent |
| GET /combined/packages | Account | [mixedPackages](../../../services/vendor-artisan-service/internal/usecases/combined_packages.go) | 200 | Absent |
| GET /combined/transactions/{id} | Account | [mixedTransaction](../../../services/vendor-artisan-service/internal/usecases/combined_checkout.go) | 200 | Absent |
| GET /communications/contexts | Account | [communicationHistory](../../../services/vendor-artisan-service/internal/usecases/communication_consent.go) | 200 | Absent |
| GET /communications/contexts/{id} | Account | [getCommunication](../../../services/vendor-artisan-service/internal/usecases/communications.go) | 200 | Absent |
| GET /complaints | Account | [ownReports](../../../services/vendor-artisan-service/internal/usecases/insurance_incidents.go) | 200 | Absent |
| GET /conflicts/declarations | Account | [myConflictDeclarations](../../../services/vendor-artisan-service/internal/usecases/conflict_declarations.go) | 200 | Absent |
| GET /dashboard | Account | [dashboard](../../../services/vendor-artisan-service/internal/usecases/reporting.go) | 200 | Absent |
| GET /employees/custody | Account | [staffAssets](../../../services/vendor-artisan-service/internal/usecases/staff_handover.go) | 200 | Absent |
| GET /employees/handovers | Account | [staffExits](../../../services/vendor-artisan-service/internal/usecases/staff_handover.go) | 200 | Absent |
| GET /finance/commercial-features | Account | [commercialFeatures](../../../services/vendor-artisan-service/internal/usecases/commercial_policy.go) | 200 | Absent |
| GET /finance/contracts/{id}/invoices | Account | [contractInvoices](../../../services/vendor-artisan-service/internal/usecases/invoice_periods.go) | 200 | Absent |
| GET /finance/delivery-payments | Account | [freightInbox](../../../services/vendor-artisan-service/internal/usecases/delivery_finance.go) | 200 | Absent |
| GET /finance/delivery-payments/{id} | Account | [deliveryPayment](../../../services/vendor-artisan-service/internal/usecases/delivery_finance.go) | 200 | Absent |
| GET /finance/earnings | Account | [commercialReport](../../../services/vendor-artisan-service/internal/usecases/invoice_reports.go) | 200 | Absent |
| GET /finance/expenses | Account | [commercialReport](../../../services/vendor-artisan-service/internal/usecases/invoice_reports.go) | 200 | Absent |
| GET /finance/fee-preview | Account | [feePreview](../../../services/vendor-artisan-service/internal/usecases/fee_preview.go) | 200 | Absent |
| GET /finance/invoices | Account | [commercialReport](../../../services/vendor-artisan-service/internal/usecases/invoice_reports.go) | 200 | Absent |
| GET /finance/invoices/{id} | Account | [invoiceByID](../../../services/vendor-artisan-service/internal/usecases/invoice_reports.go) | 200 | Absent |
| GET /finance/payment-outcomes | Account | [paymentOutcome](../../../services/vendor-artisan-service/internal/usecases/payment_outcomes.go) | 200 | Absent |
| GET /finance/reconciliation | Account | [commercialReport](../../../services/vendor-artisan-service/internal/usecases/invoice_reports.go) | 200 | Absent |
| GET /finance/statement-exports/{id} | Account | [readStatement](../../../services/vendor-artisan-service/internal/usecases/invoice_exports.go) | 200 | Absent |
| GET /finance/statements | Account | [commercialReport](../../../services/vendor-artisan-service/internal/usecases/invoice_reports.go) | 200 | Absent |
| GET /finance/wallet-readback | Account | [walletReadback](../../../services/vendor-artisan-service/internal/usecases/invoice_payment.go) | 200 | Absent |
| GET /insurance/claims/{id} | Account | [readClaim](../../../services/vendor-artisan-service/internal/usecases/insurance_claims.go) | 200 | Absent |
| GET /insurance/policies | Account | [ownCover](../../../services/vendor-artisan-service/internal/usecases/insurance.go) | 200 | Absent |
| GET /link-requests | Account | Shared domain runtime | 200 | Absent |
| GET /me | Account | Shared domain runtime | 200 | Absent |
| GET /me/ownesto-id | Account | Shared domain runtime | 200 | Absent |
| GET /memberships | Account | [staffList](../../../services/vendor-artisan-service/internal/usecases/staff.go) | 200 | Absent |
| GET /memberships/{id} | Account | [staffOverview](../../../services/vendor-artisan-service/internal/usecases/staff.go) | 200 | Absent |
| GET /memberships/{id}/performance | Account | [fieldPerformance](../../../services/vendor-artisan-service/internal/usecases/workforce_performance.go) | 200 | Absent |
| GET /memberships/{id}/shifts | Account | [teamCalendar](../../../services/vendor-artisan-service/internal/usecases/field_teams.go) | 200 | Absent |
| GET /notification-status | Account | [noticeStatus](../../../services/vendor-artisan-service/internal/usecases/activity_notices.go) | 200 | Absent |
| GET /notifications/preferences | Account | [noticePreferences](../../../services/vendor-artisan-service/internal/usecases/activity_preferences.go) | 200 | Absent |
| GET /notifications/status | Account | [alertStatus](../../../services/vendor-artisan-service/internal/usecases/request_alerts.go) | 200 | Absent |
| GET /onboarding | Account | [listOnboarding](../../../services/vendor-artisan-service/internal/usecases/onboarding.go) | 200 | Absent |
| GET /onboarding/options | Account | [getOnboardingOptions](../../../services/vendor-artisan-service/internal/usecases/onboarding.go) | 200 | Absent |
| GET /onboarding/{id} | Account | [getOnboarding](../../../services/vendor-artisan-service/internal/usecases/onboarding.go) | 200 | Absent |
| GET /onboarding/{id}/requirements | Account | [onboardingRequirements](../../../services/vendor-artisan-service/internal/usecases/onboarding_progress.go) | 200 | Absent |
| GET /owner-work-requests | Approved artisan | [listOwnerWork](../../../services/vendor-artisan-service/internal/usecases/owner.go) | 200 | Absent |
| GET /owner-work-requests/{id} | Approved artisan | [getOwnerWork](../../../services/vendor-artisan-service/internal/usecases/owner.go) | 200 | Absent |
| GET /owner-work-requests/{id}/payment | Approved artisan | [getOwnerWorkPayment](../../../services/vendor-artisan-service/internal/usecases/owner.go) | 200 | Absent |
| GET /privacy/handovers | Account | [handoverList](../../../services/vendor-artisan-service/internal/usecases/privacy_handover.go) | 200 | Absent |
| GET /privacy/preferences | Account | [readPreferences](../../../services/vendor-artisan-service/internal/usecases/privacy.go) | 200 | Absent |
| GET /privacy/requests/{id} | Account | [readPrivacy](../../../services/vendor-artisan-service/internal/usecases/privacy.go) | 200 | Absent |
| GET /privacy/requests/{id}/document | Account | [privacyDocument](../../../services/vendor-artisan-service/internal/usecases/privacy_exports.go) | 200 | Absent |
| GET /privacy/requests/{id}/export | Account | [privacyExport](../../../services/vendor-artisan-service/internal/usecases/privacy_exports.go) | 200 | Absent |
| GET /privacy/requests/{id}/records | Account | [privacyRecords](../../../services/vendor-artisan-service/internal/usecases/privacy_records.go) | 200 | Absent |
| GET /privacy/requests/{id}/rental-custody | Account | [rentalCustody](../../../services/vendor-artisan-service/internal/usecases/rental_closure.go) | 200 | Absent |
| GET /profile | Approved artisan | [getProfile](../../../services/vendor-artisan-service/internal/usecases/profile.go) | 200 | Absent |
| GET /project-supply/{id}/payments | Account | [projectPayments](../../../services/vendor-artisan-service/internal/usecases/project_earnings.go) | 200 | Absent |
| GET /quality/metrics | Account | [qualityMetrics](../../../services/vendor-artisan-service/internal/usecases/reviews_reads.go) | 200 | Absent |
| GET /quote-requests | Approved artisan | [listQuotes](../../../services/vendor-artisan-service/internal/usecases/artisan.go) | 200 | Absent |
| GET /reports/exports/{id} | Account | [readReport](../../../services/vendor-artisan-service/internal/usecases/reporting_worker.go) | 200 | Absent |
| GET /reviews | Account | [ownFeedback](../../../services/vendor-artisan-service/internal/usecases/reviews_reads.go) | 200 | Absent |
| GET /reviews/{id}/remediations | Account | [remediation](../../../services/vendor-artisan-service/internal/usecases/review_remediation.go) | 200 | Absent |
| GET /storefronts/{id} | Account | [previewProfile](../../../services/vendor-artisan-service/internal/usecases/storefront.go) | 200 | Absent |
| GET /units | Account | [units](../../../services/vendor-artisan-service/internal/usecases/taxonomy.go) | 200 | Absent |
| GET /vendor/analytics | Account | [dashboard](../../../services/vendor-artisan-service/internal/usecases/reporting.go) | 200 | Absent |
| GET /vendor/coupons | Account | [listCoupons](../../../services/vendor-artisan-service/internal/usecases/coupons.go) | 200 | Absent |
| GET /vendor/custom-orders | Account | [factoryOrders](../../../services/vendor-artisan-service/internal/usecases/manufacturing_read.go) | 200 | Absent |
| GET /vendor/custom-orders/{id} | Account | [factoryDetail](../../../services/vendor-artisan-service/internal/usecases/manufacturing_read.go) | 200 | Absent |
| GET /vendor/customers | Account | [contactList](../../../services/vendor-artisan-service/internal/usecases/crm_read.go) | 200 | Absent |
| GET /vendor/customers/exports/{id} | Account | [readContact](../../../services/vendor-artisan-service/internal/usecases/crm_read.go) | 200 | Absent |
| GET /vendor/customers/{id} | Account | [readContact](../../../services/vendor-artisan-service/internal/usecases/crm_read.go) | 200 | Absent |
| GET /vendor/delivery-routes/{id} | Account | [deliveryRoute](../../../services/vendor-artisan-service/internal/usecases/delivery_routes.go) | 200 | Absent |
| GET /vendor/equipment | Account | [listEquipment](../../../services/vendor-artisan-service/internal/usecases/rental_equipment.go) | 200 | Absent |
| GET /vendor/goods-schedules | Account | [sellerGoodsSchedules](../../../services/vendor-artisan-service/internal/usecases/goods_schedule.go) | 200 | Absent |
| GET /vendor/goods-schedules/{id} | Account | [readGoodsSchedule](../../../services/vendor-artisan-service/internal/usecases/goods_schedule.go) | 200 | Absent |
| GET /vendor/inventory | Account | [vendorStockList](../../../services/vendor-artisan-service/internal/usecases/inventory.go) | 200 | Absent |
| GET /vendor/inventory/alerts | Account | [stockAlerts](../../../services/vendor-artisan-service/internal/usecases/stock_alerts.go) | 200 | Absent |
| GET /vendor/inventory/conditions | Account | [conditionHistory](../../../services/vendor-artisan-service/internal/usecases/stock_conditions.go) | 200 | Absent |
| GET /vendor/inventory/counterchecks | Account | [assignedCounts](../../../services/vendor-artisan-service/internal/usecases/stock_approvals.go) | 200 | Absent |
| GET /vendor/inventory/counting-lots | Account | [countingLots](../../../services/vendor-artisan-service/internal/usecases/stock_counts.go) | 200 | Absent |
| GET /vendor/inventory/counts | Account | [stockCounts](../../../services/vendor-artisan-service/internal/usecases/stock_counts.go) | 200 | Absent |
| GET /vendor/inventory/replenishment | Account | [replenishment](../../../services/vendor-artisan-service/internal/usecases/replenishment.go) | 200 | Absent |
| GET /vendor/inventory/valuations/{id}/lines | Account | [stockValuationLines](../../../services/vendor-artisan-service/internal/usecases/stock_valuations.go) | 200 | Absent |
| GET /vendor/inventory/{id}/reconciliation | Account | [reconcileLot](../../../services/vendor-artisan-service/internal/usecases/reconciliation.go) | 200 | Absent |
| GET /vendor/managed-supply | Account | [managedRequests](../../../services/vendor-artisan-service/internal/usecases/managed_supply_reads.go) | 200 | Absent |
| GET /vendor/orders | Account | [sellerOrders](../../../services/vendor-artisan-service/internal/usecases/seller_orders.go) | 200 | Absent |
| GET /vendor/orders/{id} | Account | [sellerOrders](../../../services/vendor-artisan-service/internal/usecases/seller_orders.go) | 200 | Absent |
| GET /vendor/orders/{id}/notes | Account | [orderNotes](../../../services/vendor-artisan-service/internal/usecases/order_disputes.go) | 200 | Absent |
| GET /vendor/pickup-windows | Account | [pickupWindows](../../../services/vendor-artisan-service/internal/usecases/pickup_slots.go) | 200 | Absent |
| GET /vendor/pos/electronic/{id} | Account | [readCharge](../../../services/vendor-artisan-service/internal/usecases/pos_electronic.go) | 200 | Absent |
| GET /vendor/pos/receipts/{id} | Account | [readPOS](../../../services/vendor-artisan-service/internal/usecases/pos_receipts.go) | 200 | Absent |
| GET /vendor/pos/registers | Account | [registers](../../../services/vendor-artisan-service/internal/usecases/pos_registers.go) | 200 | Absent |
| GET /vendor/pos/registers/{id}/stock | Account | [posSKU](../../../services/vendor-artisan-service/internal/usecases/pos_receipts.go) | 200 | Absent |
| GET /vendor/pos/shifts/{id}/receipts | Account | [tillReceipts](../../../services/vendor-artisan-service/internal/usecases/pos_receipts.go) | 200 | Absent |
| GET /vendor/price-books | Account | [listPriceBooks](../../../services/vendor-artisan-service/internal/usecases/prices.go) | 200 | Absent |
| GET /vendor/price-books/{id} | Account | [priceBookRevision](../../../services/vendor-artisan-service/internal/usecases/prices.go) | 200 | Absent |
| GET /vendor/procurement/purchase-orders | Account | [purchaseList](../../../services/vendor-artisan-service/internal/usecases/procurement_lists.go) | 200 | Absent |
| GET /vendor/procurement/purchase-orders/{id}/return-claims | Account | [supplierReturnClaims](../../../services/vendor-artisan-service/internal/usecases/return_suppliers.go) | 200 | Absent |
| GET /vendor/procurement/purchase-orders/{id}/warranty-extensions | Account | [supplierExtensions](../../../services/vendor-artisan-service/internal/usecases/warranty_extensions.go) | 200 | Absent |
| GET /vendor/procurement/rfqs | Account | [rfqList](../../../services/vendor-artisan-service/internal/usecases/procurement_lists.go) | 200 | Absent |
| GET /vendor/procurement/rfqs/{id}/bids | Account | [bidList](../../../services/vendor-artisan-service/internal/usecases/procurement_lists.go) | 200 | Absent |
| GET /vendor/procurement/supplier-performance | Account | [supplierPerformance](../../../services/vendor-artisan-service/internal/usecases/procurement_agreements.go) | 200 | Absent |
| GET /vendor/procurement/suppliers | Account | [supplierList](../../../services/vendor-artisan-service/internal/usecases/procurement_lists.go) | 200 | Absent |
| GET /vendor/procurement/supply-agreements | Account | [supplyList](../../../services/vendor-artisan-service/internal/usecases/procurement_agreements.go) | 200 | Absent |
| GET /vendor/product-revisions | Account | [productRevisions](../../../services/vendor-artisan-service/internal/usecases/product_options.go) | 200 | Absent |
| GET /vendor/production-orders/{id} | Account | [factoryDetail](../../../services/vendor-artisan-service/internal/usecases/manufacturing_read.go) | 200 | Absent |
| GET /vendor/products | Account | [listProducts](../../../services/vendor-artisan-service/internal/usecases/products.go) | 200 | Absent |
| GET /vendor/products/{id} | Account | [getProduct](../../../services/vendor-artisan-service/internal/usecases/products.go) | 200 | Absent |
| GET /vendor/products/{id}/links | Account | [productLinks](../../../services/vendor-artisan-service/internal/usecases/product_connections.go) | 200 | Absent |
| GET /vendor/products/{id}/schema | Account | [productSchema](../../../services/vendor-artisan-service/internal/usecases/product_variants.go) | 200 | Absent |
| GET /vendor/project-supply | Account | [siteInvites](../../../services/vendor-artisan-service/internal/usecases/project_site.go) | 200 | Absent |
| GET /vendor/promotions | Account | [listPromotions](../../../services/vendor-artisan-service/internal/usecases/promotions.go) | 200 | Absent |
| GET /vendor/quotes/{id} | Account | [getPricePreview](../../../services/vendor-artisan-service/internal/usecases/prices.go) | 200 | Absent |
| GET /vendor/receipts/{id} | Account | [warehouseRecord](../../../services/vendor-artisan-service/internal/usecases/warehouse_summary.go) | 200 | Absent |
| GET /vendor/rentals | Account | [listRentals](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Absent |
| GET /vendor/returns | Account | [fulfilmentQueue](../../../services/vendor-artisan-service/internal/usecases/fulfilment_queues.go) | 200 | Absent |
| GET /vendor/returns/{id} | Account | [readReturn](../../../services/vendor-artisan-service/internal/usecases/returns.go) | 200 | Absent |
| GET /vendor/returns/{id}/collection | Account | [returnCollection](../../../services/vendor-artisan-service/internal/usecases/return_collections.go) | 200 | Absent |
| GET /vendor/shipments | Account | [fulfilmentQueue](../../../services/vendor-artisan-service/internal/usecases/fulfilment_queues.go) | 200 | Absent |
| GET /vendor/shipments/{id} | Account | [packingSlip](../../../services/vendor-artisan-service/internal/usecases/manifest.go) | 200 | Absent |
| GET /vendor/shipments/{id}/delivery-instructions | Account | [deliveryInstructions](../../../services/vendor-artisan-service/internal/usecases/delivery_instructions.go) | 200 | Absent |
| GET /vendor/suppliers | Account | [supplierList](../../../services/vendor-artisan-service/internal/usecases/procurement_lists.go) | 200 | Absent |
| GET /vendor/suppliers/exports/{id} | Account | [supplierExport](../../../services/vendor-artisan-service/internal/usecases/crm_supplier_privacy.go) | 200 | Absent |
| GET /vendor/suppliers/{id}/disputes | Account | [supplierDisputes](../../../services/vendor-artisan-service/internal/usecases/crm_suppliers.go) | 200 | Absent |
| GET /vendor/suppliers/{id}/performance | Account | [supplierPerformance](../../../services/vendor-artisan-service/internal/usecases/procurement_agreements.go) | 200 | Absent |
| GET /vendor/suppliers/{id}/prices | Account | [supplierPrices](../../../services/vendor-artisan-service/internal/usecases/crm_suppliers.go) | 200 | Absent |
| GET /vendor/transfers | Account | [listTransfers](../../../services/vendor-artisan-service/internal/usecases/transfers.go) | 200 | Absent |
| GET /vendor/warehouses | Account | [vendorStockList](../../../services/vendor-artisan-service/internal/usecases/inventory.go) | 200 | Absent |
| GET /vendor/warehouses/{id}/bins | Account | [listBins](../../../services/vendor-artisan-service/internal/usecases/warehouse_bins.go) | 200 | Absent |
| GET /vendor/warehouses/{id}/operations | Account | [warehouseRecord](../../../services/vendor-artisan-service/internal/usecases/warehouse_summary.go) | 200 | Absent |
| GET /vendor/warranties | Account | [productWarranties](../../../services/vendor-artisan-service/internal/usecases/product_warranties.go) | 200 | Absent |
| GET /verification-cases/{id} | Account | [getWorkspaceVerification](../../../services/vendor-artisan-service/internal/usecases/workspace_verification.go) | 200 | Absent |
| GET /verification-cases/{id}/appeal | Account | [proofAppeal](../../../services/vendor-artisan-service/internal/usecases/proof_appeals.go) | 200 | Absent |
| GET /warranties | Approved artisan | [listWarranties](../../../services/vendor-artisan-service/internal/usecases/artisan.go) | 200 | Absent |
| GET /work-requests | Approved artisan | [listWork](../../../services/vendor-artisan-service/internal/usecases/artisan.go) | 200 | Absent |
| GET /work-requests/{id} | Approved artisan | [getWork](../../../services/vendor-artisan-service/internal/usecases/artisan.go) | 200 | Absent |
| GET /work-requests/{id}/payment | Approved artisan | [businessPayment](../../../services/vendor-artisan-service/internal/usecases/business_payment.go) | 200 | Absent |
| GET /workspaces/{id} | Account | [getProviderWorkspace](../../../services/vendor-artisan-service/internal/usecases/workspaces.go) | 200 | Absent |
| GET /workspaces/{id}/approval-rules | Account | [stockRules](../../../services/vendor-artisan-service/internal/usecases/stock_approvals.go) | 200 | Absent |
| GET /workspaces/{id}/branches | Account | [workforceUnits](../../../services/vendor-artisan-service/internal/usecases/workforce_units.go) | 200 | Absent |
| GET /workspaces/{id}/departments | Account | [workforceUnits](../../../services/vendor-artisan-service/internal/usecases/workforce_units.go) | 200 | Absent |
| GET /workspaces/{id}/employees | Account | [employees](../../../services/vendor-artisan-service/internal/usecases/workforce_placements.go) | 200 | Absent |
| GET /workspaces/{id}/inventory-valuations | Account | [stockValuations](../../../services/vendor-artisan-service/internal/usecases/stock_valuations.go) | 200 | Absent |
| GET /workspaces/{id}/memberships | Account | [staffList](../../../services/vendor-artisan-service/internal/usecases/staff.go) | 200 | Absent |
| GET /workspaces/{id}/onboarding | Account | [getWorkspaceOnboarding](../../../services/vendor-artisan-service/internal/usecases/onboarding.go) | 200 | Absent |
| GET /workspaces/{id}/product-uploads/{media_id} | Account | [productUpload](../../../services/vendor-artisan-service/internal/usecases/product_uploads.go) | 200 | Absent |
| GET /workspaces/{id}/roles | Account | [workspaceRoles](../../../services/vendor-artisan-service/internal/usecases/eligibility.go) | 200 | Absent |
| GET /workspaces/{id}/service-uploads/{media_id} | Account | [productUpload](../../../services/vendor-artisan-service/internal/usecases/product_uploads.go) | 200 | Absent |
| GET /workspaces/{id}/shifts | Account | [teamCalendar](../../../services/vendor-artisan-service/internal/usecases/field_teams.go) | 200 | Absent |
| GET /workspaces/{id}/staff-roles | Account | [staffTemplates](../../../services/vendor-artisan-service/internal/usecases/staff_templates.go) | 200 | Absent |
| GET /workspaces/{id}/teams | Account | [workforceUnits](../../../services/vendor-artisan-service/internal/usecases/workforce_units.go) | 200 | Absent |
| GET /workspaces/{id}/verification-cases | Account | [listWorkspaceVerifications](../../../services/vendor-artisan-service/internal/usecases/workspace_verification.go) | 200 | Absent |
| GET /workspaces/{id}/verification-uploads/{media_id} | Account | [getWorkspaceVerificationUpload](../../../services/vendor-artisan-service/internal/usecases/workspace_verification_uploads.go) | 200 | Absent |
| PATCH /artisan/customers/{id} | Account | [contactAction](../../../services/vendor-artisan-service/internal/usecases/crm.go) | 200 | Required |
| PATCH /artisan/services/{id} | Account | [saveOffering](../../../services/vendor-artisan-service/internal/usecases/service_offerings.go) | 200 | Required |
| PATCH /staff-units/{id} | Account | [changeStaffUnit](../../../services/vendor-artisan-service/internal/usecases/workforce_units.go) | 200 | Required |
| PATCH /vendor/customers/{id} | Account | [contactAction](../../../services/vendor-artisan-service/internal/usecases/crm.go) | 200 | Required |
| PATCH /vendor/products/{id} | Account | [saveProduct](../../../services/vendor-artisan-service/internal/usecases/products.go) | 200 | Required |
| PATCH /vendor/suppliers/{id} | Account | [supplierPrivacy](../../../services/vendor-artisan-service/internal/usecases/crm_supplier_privacy.go) | 200 | Required |
| PATCH /vendor/warehouses/{id} | Account | [changeWarehouse](../../../services/vendor-artisan-service/internal/usecases/warehouse_lifecycle.go) | 200 | Required |
| PATCH /workspaces/{id} | Account | [saveProviderWorkspace](../../../services/vendor-artisan-service/internal/usecases/workspaces.go) | 200 | Required |
| POST /account-links/{id}/report | Account | Shared domain runtime | 200 | Required |
| POST /account-links/{id}/restore | Account | Shared domain runtime | 200 | Required |
| POST /account-links/{id}/revoke | Account | Shared domain runtime | 200 | Required |
| POST /analytics/recommendations | Account | [recommendations](../../../services/vendor-artisan-service/internal/usecases/reporting_suggestions.go) | 200 | Required |
| POST /artisan/assignments/{id}/arrive | Account | [teamAttendance](../../../services/vendor-artisan-service/internal/usecases/crew_attendance.go) | 200 | Required |
| POST /artisan/assignments/{id}/depart | Account | [teamAttendance](../../../services/vendor-artisan-service/internal/usecases/crew_attendance.go) | 200 | Required |
| POST /artisan/assignments/{id}/timesheets | Account | [submitTimesheet](../../../services/vendor-artisan-service/internal/usecases/timesheets.go) | 201 | Required |
| POST /artisan/bookings/{id}/assign-crew | Account | [setCrew](../../../services/vendor-artisan-service/internal/usecases/field_teams.go) | 200 | Required |
| POST /artisan/bookings/{id}/earnings | Account | [bookingEarnings](../../../services/vendor-artisan-service/internal/usecases/booking_payment.go) | 200 | Required |
| POST /artisan/bookings/{id}/visit/access-denied | Account | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /artisan/bookings/{id}/visit/check-in | Account | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /artisan/bookings/{id}/visit/pause | Account | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /artisan/bookings/{id}/visit/propose-change | Account | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /artisan/bookings/{id}/visit/propose-return | Account | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /artisan/bookings/{id}/visit/report-arrival | Account | [reportArrival](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /artisan/bookings/{id}/visit/resume | Account | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /artisan/bookings/{id}/visit/start | Account | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /artisan/bookings/{id}/visit/submit | Account | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /artisan/bookings/{id}/visit/withdraw-change | Account | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /artisan/calendar/route-suggestions | Account | [suggestServiceRoute](../../../services/vendor-artisan-service/internal/usecases/service_routes.go) | 200 | Required |
| POST /artisan/claims/{id}/diagnose | Account | [decideClaim](../../../services/vendor-artisan-service/internal/usecases/product_warranties.go) | 200 | Required |
| POST /artisan/claims/{id}/reject | Account | [decideClaim](../../../services/vendor-artisan-service/internal/usecases/product_warranties.go) | 200 | Required |
| POST /artisan/claims/{id}/resolve | Account | [decideClaim](../../../services/vendor-artisan-service/internal/usecases/product_warranties.go) | 200 | Required |
| POST /artisan/claims/{id}/revisit | Account | [workmanshipRevisit](../../../services/vendor-artisan-service/internal/usecases/workmanship_revisit.go) | 200 | Required |
| POST /artisan/contracts/quote | Account | [quoteContract](../../../services/vendor-artisan-service/internal/usecases/contract_quotes.go) | 201 | Required |
| POST /artisan/customers | Account | [newContact](../../../services/vendor-artisan-service/internal/usecases/crm.go) | 201 | Required |
| POST /artisan/customers/{id}/consent | Account | [contactAction](../../../services/vendor-artisan-service/internal/usecases/crm.go) | 200 | Required |
| POST /artisan/customers/{id}/erase | Account | [contactAction](../../../services/vendor-artisan-service/internal/usecases/crm.go) | 200 | Required |
| POST /artisan/customers/{id}/export-request | Account | [contactAction](../../../services/vendor-artisan-service/internal/usecases/crm.go) | 201 | Required |
| POST /artisan/customers/{id}/notes | Account | [contactAction](../../../services/vendor-artisan-service/internal/usecases/crm.go) | 200 | Required |
| POST /artisan/job-requests/{id}/accept-invitation | Account | [clarifyJob](../../../services/vendor-artisan-service/internal/usecases/job_clarifications.go) | 200 | Required |
| POST /artisan/job-requests/{id}/assess | Account | [respondJob](../../../services/vendor-artisan-service/internal/usecases/job_requests.go) | 200 | Required |
| POST /artisan/job-requests/{id}/clarify | Account | [clarifyJob](../../../services/vendor-artisan-service/internal/usecases/job_clarifications.go) | 200 | Required |
| POST /artisan/job-requests/{id}/decline | Account | [respondJob](../../../services/vendor-artisan-service/internal/usecases/job_requests.go) | 200 | Required |
| POST /artisan/job-requests/{id}/interest | Account | [clarifyJob](../../../services/vendor-artisan-service/internal/usecases/job_clarifications.go) | 200 | Required |
| POST /artisan/job-requests/{id}/quotes | Account | [respondJob](../../../services/vendor-artisan-service/internal/usecases/job_requests.go) | 200 | Required |
| POST /artisan/job-requests/{id}/withdraw | Account | [respondJob](../../../services/vendor-artisan-service/internal/usecases/job_requests.go) | 200 | Required |
| POST /artisan/jobs/{id}/asset-record | Account | [recordAsset](../../../services/vendor-artisan-service/internal/usecases/asset_service.go) | 200 | Required |
| POST /artisan/jobs/{id}/assign-crew | Account | [setCrew](../../../services/vendor-artisan-service/internal/usecases/field_teams.go) | 200 | Required |
| POST /artisan/jobs/{id}/check-out | Account | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /artisan/jobs/{id}/clear-stop | Account | [safetyAction](../../../services/vendor-artisan-service/internal/usecases/field_safety.go) | 200 | Required |
| POST /artisan/jobs/{id}/delay | Account | [reportDelay](../../../services/vendor-artisan-service/internal/usecases/visit_delays.go) | 200 | Required |
| POST /artisan/jobs/{id}/incidents | Account | [reportCase](../../../services/vendor-artisan-service/internal/usecases/insurance_incidents.go) | 202 | Required |
| POST /artisan/jobs/{id}/offline-context | Account | [fieldContext](../../../services/vendor-artisan-service/internal/usecases/field_devices.go) | 200 | Required |
| POST /artisan/jobs/{id}/offline-grants | Account | [issueFieldGrant](../../../services/vendor-artisan-service/internal/usecases/field_sync.go) | 201 | Required |
| POST /artisan/jobs/{id}/offline-review | Account | [fieldReview](../../../services/vendor-artisan-service/internal/usecases/field_sync.go) | 200 | Required |
| POST /artisan/jobs/{id}/offline-revoke | Account | [revokeFieldDevice](../../../services/vendor-artisan-service/internal/usecases/field_devices.go) | 200 | Required |
| POST /artisan/jobs/{id}/offline-sync | Account | [syncField](../../../services/vendor-artisan-service/internal/usecases/field_sync.go) | 201 | Required |
| POST /artisan/jobs/{id}/progress | Account | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /artisan/jobs/{id}/replace-worker | Account | [setCrew](../../../services/vendor-artisan-service/internal/usecases/field_teams.go) | 200 | Required |
| POST /artisan/jobs/{id}/safety-check | Account | [safetyAction](../../../services/vendor-artisan-service/internal/usecases/field_safety.go) | 200 | Required |
| POST /artisan/jobs/{id}/service-warranties | Account | [offerWarranty](../../../services/vendor-artisan-service/internal/usecases/service_warranties.go) | 200 | Required |
| POST /artisan/jobs/{id}/stop-work | Account | [safetyAction](../../../services/vendor-artisan-service/internal/usecases/field_safety.go) | 200 | Required |
| POST /artisan/jobs/{id}/timesheets | Account | [submitTimesheet](../../../services/vendor-artisan-service/internal/usecases/timesheets.go) | 201 | Required |
| POST /artisan/jobs/{id}/triage-evidence | Account | [triageEvidence](../../../services/vendor-artisan-service/internal/usecases/job_triage.go) | 200 | Required |
| POST /artisan/manpower/offers | Account | [saveOffering](../../../services/vendor-artisan-service/internal/usecases/service_offerings.go) | 201 | Required |
| POST /artisan/manpower/requests/{id}/accept | Account | [clarifyJob](../../../services/vendor-artisan-service/internal/usecases/job_clarifications.go) | 200 | Required |
| POST /artisan/manpower/requests/{id}/quote | Account | [respondJob](../../../services/vendor-artisan-service/internal/usecases/job_requests.go) | 200 | Required |
| POST /artisan/occurrences/{id}/reschedule | Account | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /artisan/reviews/{id}/respond | Account | [feedbackReply](../../../services/vendor-artisan-service/internal/usecases/reviews.go) | 202 | Required |
| POST /artisan/service-warranties/{id}/extend | Account | [extendWarranty](../../../services/vendor-artisan-service/internal/usecases/service_warranties.go) | 200 | Required |
| POST /artisan/services | Account | [saveOffering](../../../services/vendor-artisan-service/internal/usecases/service_offerings.go) | 201 | Required |
| POST /artisan/services/{id}/pause | Account | [transitionOffering](../../../services/vendor-artisan-service/internal/usecases/service_publication.go) | 200 | Required |
| POST /artisan/services/{id}/publish | Account | [transitionOffering](../../../services/vendor-artisan-service/internal/usecases/service_publication.go) | 200 | Required |
| POST /artisan/services/{id}/slots | Account | [addServiceSlot](../../../services/vendor-artisan-service/internal/usecases/service_slots.go) | 201 | Required |
| POST /artisan/services/{id}/submit | Account | [transitionOffering](../../../services/vendor-artisan-service/internal/usecases/service_publication.go) | 200 | Required |
| POST /artisan/shifts/{id}/withdraw | Account | [withdrawShift](../../../services/vendor-artisan-service/internal/usecases/field_teams.go) | 200 | Required |
| POST /artisan/slots/{id}/close | Account | [closeServiceSlot](../../../services/vendor-artisan-service/internal/usecases/service_slots.go) | 200 | Required |
| POST /artisan/timesheets/{id}/payment | Account | [crewPayment](../../../services/vendor-artisan-service/internal/usecases/crew_finance.go) | 200 | Required |
| POST /artisan/timesheets/{id}/review | Account | [reviewTimesheet](../../../services/vendor-artisan-service/internal/usecases/timesheets.go) | 200 | Required |
| POST /artisan/workforce/leave | Account | [workerLeave](../../../services/vendor-artisan-service/internal/usecases/worker_leave.go) | 201 | Required |
| POST /artisan/workforce/leave/{id}/cancel | Account | [cancelWorkerLeave](../../../services/vendor-artisan-service/internal/usecases/worker_leave.go) | 200 | Required |
| POST /auth/contact | Account | Shared domain runtime | 202 | Declared |
| POST /auth/contact/verify | Account | Shared domain runtime | 204 | Declared |
| POST /auth/email-change | Account | [mailboxRequest](../../../services/vendor-artisan-service/internal/usecases/mailbox.go) | 202 | Declared |
| POST /auth/email-change/verify | Account | [mailboxVerify](../../../services/vendor-artisan-service/internal/usecases/mailbox.go) | 204 | Declared |
| POST /auth/identity-recovery | Public | Shared domain runtime | 202 | Declared |
| POST /auth/identity-recovery/cancel | Public | Shared domain runtime | 204 | Declared |
| POST /auth/identity-recovery/evidence | Public | Shared domain runtime | 201 | Declared |
| POST /auth/identity-recovery/evidence/complete | Public | Shared domain runtime | 204 | Declared |
| POST /auth/identity-recovery/status | Public | Shared domain runtime | 200 | Declared |
| POST /auth/identity-recovery/submit | Public | Shared domain runtime | 202 | Declared |
| POST /auth/identity-recovery/verify | Public | Shared domain runtime | 200 | Declared |
| POST /auth/login | Public | Shared domain runtime | 202 | Declared |
| POST /auth/logout | Account | Shared domain runtime | 200 | Required |
| POST /auth/logout-all | Account | [revokeAllProviderSessions](../../../services/vendor-artisan-service/internal/usecases/provider_sessions.go) | 204 | Declared |
| POST /auth/otp/request | Public | [requestEmailCode](../../../services/vendor-artisan-service/internal/usecases/email_access.go) | 202 | Declared |
| POST /auth/otp/verify | Public | [verifyEmailCode](../../../services/vendor-artisan-service/internal/usecases/email_access.go) | 200 | Declared |
| POST /auth/recovery | Public | [mailboxRequest](../../../services/vendor-artisan-service/internal/usecases/mailbox.go) | 202 | Declared |
| POST /auth/recovery/verify | Public | [mailboxVerify](../../../services/vendor-artisan-service/internal/usecases/mailbox.go) | 200 | Declared |
| POST /auth/refresh | Public | Shared domain runtime | 200 | Declared |
| POST /auth/register | Public | Shared domain runtime | 202 | Declared |
| POST /auth/step-up/request | Account | [requestProviderStepUp](../../../services/vendor-artisan-service/internal/usecases/provider_sessions.go) | 202 | Declared |
| POST /auth/step-up/verify | Account | [verifyProviderStepUp](../../../services/vendor-artisan-service/internal/usecases/provider_sessions.go) | 200 | Declared |
| POST /categories/{id}/validate | Account | [categorySchema](../../../services/vendor-artisan-service/internal/usecases/taxonomy.go) | 200 | Required |
| POST /category-requests | Account | [suggestCategory](../../../services/vendor-artisan-service/internal/usecases/category_requests.go) | 201 | Required |
| POST /combined/packages | Account | [createMixedPackage](../../../services/vendor-artisan-service/internal/usecases/combined_packages.go) | 201 | Required |
| POST /combined/packages/{id}/budget | Account | [approvePackageBudget](../../../services/vendor-artisan-service/internal/usecases/reporting_budget.go) | 200 | Required |
| POST /combined/packages/{id}/partnership | Account | [packageDecision](../../../services/vendor-artisan-service/internal/usecases/combined_partnership.go) | 200 | Required |
| POST /combined/packages/{id}/publish | Account | [publishMixedPackage](../../../services/vendor-artisan-service/internal/usecases/combined_packages.go) | 200 | Required |
| POST /combined/transactions/{id}/installation-earnings | Account | [installationEarnings](../../../services/vendor-artisan-service/internal/usecases/combined_earnings.go) | 200 | Required |
| POST /communications/contexts | Account | [openCommunication](../../../services/vendor-artisan-service/internal/usecases/communications.go) | 202 | Required |
| POST /communications/contexts/{id}/consent | Account | [communicationConsent](../../../services/vendor-artisan-service/internal/usecases/communication_consent.go) | 202 | Required |
| POST /communications/contexts/{id}/participants/revoke | Account | [leaveCommunication](../../../services/vendor-artisan-service/internal/usecases/communications.go) | 202 | Required |
| POST /complaints | Account | [reportCase](../../../services/vendor-artisan-service/internal/usecases/insurance_incidents.go) | 202 | Required |
| POST /conflicts/declarations | Account | [declareConflict](../../../services/vendor-artisan-service/internal/usecases/conflict_declarations.go) | 201 | Required |
| POST /custody/{id}/receive | Account | [resolveCustody](../../../services/vendor-artisan-service/internal/usecases/staff_handover.go) | 200 | Required |
| POST /custody/{id}/recover | Account | [resolveCustody](../../../services/vendor-artisan-service/internal/usecases/staff_handover.go) | 200 | Required |
| POST /employees/{id}/custody | Account | [issueCustody](../../../services/vendor-artisan-service/internal/usecases/staff_handover.go) | 201 | Required |
| POST /employees/{id}/handover | Account | [finishHandover](../../../services/vendor-artisan-service/internal/usecases/staff_handover.go) | 200 | Required |
| POST /finance/delivery-payments/{id} | Account | [deliveryPayment](../../../services/vendor-artisan-service/internal/usecases/delivery_finance.go) | 200 | Required |
| POST /finance/expenses | Account | [expense](../../../services/vendor-artisan-service/internal/usecases/invoices.go) | 201 | Required |
| POST /finance/invoices | Account | [draftInvoice](../../../services/vendor-artisan-service/internal/usecases/invoices.go) | 201 | Required |
| POST /finance/invoices/{id}/credit-note | Account | [invoiceAction](../../../services/vendor-artisan-service/internal/usecases/invoices.go) | 200 | Required |
| POST /finance/invoices/{id}/issue | Account | [invoiceAction](../../../services/vendor-artisan-service/internal/usecases/invoices.go) | 200 | Required |
| POST /finance/invoices/{id}/refresh | Account | [refreshInvoice](../../../services/vendor-artisan-service/internal/usecases/invoice_periods.go) | 200 | Required |
| POST /finance/payout-requests | Account | [payoutRequest](../../../services/vendor-artisan-service/internal/usecases/invoice_payment.go) | 200 | Required |
| POST /finance/statement-exports | Account | [requestStatement](../../../services/vendor-artisan-service/internal/usecases/invoice_exports.go) | 201 | Required |
| POST /incidents | Account | [reportCase](../../../services/vendor-artisan-service/internal/usecases/insurance_incidents.go) | 202 | Required |
| POST /insurance/claims | Account | [openClaim](../../../services/vendor-artisan-service/internal/usecases/insurance_claims.go) | 202 | Required |
| POST /insurance/claims/{id}/evidence | Account | [claimAction](../../../services/vendor-artisan-service/internal/usecases/insurance_claims.go) | 202 | Required |
| POST /insurance/claims/{id}/record-outcome | Account | [claimAction](../../../services/vendor-artisan-service/internal/usecases/insurance_claims.go) | 202 | Required |
| POST /insurance/claims/{id}/refer | Account | [claimAction](../../../services/vendor-artisan-service/internal/usecases/insurance_claims.go) | 202 | Required |
| POST /insurance/claims/{id}/work-response | Account | [claimWorkResponse](../../../services/vendor-artisan-service/internal/usecases/insurance_work.go) | 202 | Required |
| POST /insurance/policies | Account | [registerCover](../../../services/vendor-artisan-service/internal/usecases/insurance.go) | 202 | Required |
| POST /invitations/{id}/accept | Account | [staffDecision](../../../services/vendor-artisan-service/internal/usecases/staff.go) | 200 | Required |
| POST /invitations/{id}/decline | Account | [staffDecision](../../../services/vendor-artisan-service/internal/usecases/staff.go) | 200 | Required |
| POST /link-requests | Account | Shared domain runtime | 202 | Required |
| POST /link-requests/contact-codes | Account | Shared domain runtime | 202 | Declared |
| POST /link-requests/contact-codes/verify | Account | Shared domain runtime | 200 | Declared |
| POST /link-requests/{id}/approve | Account | Shared domain runtime | 200 | Required |
| POST /link-requests/{id}/cancel | Account | Shared domain runtime | 200 | Required |
| POST /link-requests/{id}/reject | Account | Shared domain runtime | 200 | Required |
| POST /link-requests/{id}/report | Account | Shared domain runtime | 200 | Required |
| POST /memberships/{id}/qualifications | Account | [qualifyWorker](../../../services/vendor-artisan-service/internal/usecases/worker_checks.go) | 202 | Required |
| POST /memberships/{id}/revoke | Account | [staffDecision](../../../services/vendor-artisan-service/internal/usecases/staff.go) | 200 | Required |
| POST /memberships/{id}/shifts | Account | [offerShift](../../../services/vendor-artisan-service/internal/usecases/worker_checks.go) | 201 | Required |
| POST /notifications/{id}/retry | Account | [retryNotice](../../../services/vendor-artisan-service/internal/usecases/activity_notices.go) | 200 | Required |
| POST /onboarding | Account | [startOnboarding](../../../services/vendor-artisan-service/internal/usecases/onboarding.go) | 201, 200 | Required |
| POST /onboarding/{id}/submit | Account | [submitOnboarding](../../../services/vendor-artisan-service/internal/usecases/onboarding.go) | 202 | Required |
| POST /owner-work-requests/{id}/job-events | Approved artisan | [recordOwnerJobEvent](../../../services/vendor-artisan-service/internal/usecases/owner.go) | 201 | Required |
| POST /owner-work-requests/{id}/quotes | Approved artisan | [submitOwnerQuote](../../../services/vendor-artisan-service/internal/usecases/owner.go) | 201 | Required |
| POST /privacy/handovers/{id}/decide | Account | [decideHandover](../../../services/vendor-artisan-service/internal/usecases/privacy_handover.go) | 200 | Required |
| POST /privacy/preferences | Account | [privacyPreferences](../../../services/vendor-artisan-service/internal/usecases/privacy.go) | 200 | Required |
| POST /privacy/requests | Account | [requestPrivacy](../../../services/vendor-artisan-service/internal/usecases/privacy.go) | 202 | Required |
| POST /privacy/requests/{id}/complete | Account | [completeClosure](../../../services/vendor-artisan-service/internal/usecases/privacy_closure.go) | 200 | Required |
| POST /privacy/requests/{id}/handovers | Account | [proposeHandover](../../../services/vendor-artisan-service/internal/usecases/privacy_handover.go) | 201 | Required |
| POST /profile/verification | Approved artisan | [startVerification](../../../services/vendor-artisan-service/internal/usecases/profile.go) | 202 | Required |
| POST /profile/verification/refresh | Approved artisan | [refreshVerification](../../../services/vendor-artisan-service/internal/usecases/profile.go) | 200 | Required |
| POST /project-supply/{id}/earnings | Account | [projectEarnings](../../../services/vendor-artisan-service/internal/usecases/project_earnings.go) | 200 | Required |
| POST /quote-requests/{id}/submit | Approved artisan | [submitQuote](../../../services/vendor-artisan-service/internal/usecases/artisan.go) | 200 | Required |
| POST /reports/exports | Account | [requestReport](../../../services/vendor-artisan-service/internal/usecases/reporting_worker.go) | 201 | Required |
| POST /reviews/{id}/challenge | Account | [feedbackReply](../../../services/vendor-artisan-service/internal/usecases/reviews.go) | 202 | Required |
| POST /reviews/{id}/remediations | Account | [remediation](../../../services/vendor-artisan-service/internal/usecases/review_remediation.go) | 202 | Required |
| POST /roles/applications | Account | [startAdditionalRole](../../../services/vendor-artisan-service/internal/usecases/onboarding.go) | 201, 200 | Required |
| POST /roles/{id}/categories | Account | [expandRole](../../../services/vendor-artisan-service/internal/usecases/onboarding.go) | 200 | Required |
| POST /roles/{id}/pause | Account | [changeRole](../../../services/vendor-artisan-service/internal/usecases/grants.go) | 200 | Required |
| POST /roles/{id}/renew | Account | [changeRole](../../../services/vendor-artisan-service/internal/usecases/grants.go) | 200 | Required |
| POST /roles/{id}/withdraw | Account | [requestPrivacy](../../../services/vendor-artisan-service/internal/usecases/privacy.go) | 202 | Required |
| POST /staff-roles/{id}/retire | Account | [retireStaffTemplate](../../../services/vendor-artisan-service/internal/usecases/staff_templates.go) | 200 | Required |
| POST /staff-units/{id}/retire | Account | [changeStaffUnit](../../../services/vendor-artisan-service/internal/usecases/workforce_units.go) | 200 | Required |
| POST /storefronts | Account | [saveProfile](../../../services/vendor-artisan-service/internal/usecases/storefront.go) | 200 | Required |
| POST /storefronts/{id}/archive | Account | [changeProfile](../../../services/vendor-artisan-service/internal/usecases/storefront.go) | 200 | Required |
| POST /storefronts/{id}/pause | Account | [changeProfile](../../../services/vendor-artisan-service/internal/usecases/storefront.go) | 200 | Required |
| POST /storefronts/{id}/publish | Account | [changeProfile](../../../services/vendor-artisan-service/internal/usecases/storefront.go) | 200 | Required |
| POST /storefronts/{id}/submit | Account | [changeProfile](../../../services/vendor-artisan-service/internal/usecases/storefront.go) | 200 | Required |
| POST /vendor/claims/{id}/inspect | Account | [decideProductClaim](../../../services/vendor-artisan-service/internal/usecases/product_warranties.go) | 200 | Required |
| POST /vendor/claims/{id}/reject | Account | [decideProductClaim](../../../services/vendor-artisan-service/internal/usecases/product_warranties.go) | 200 | Required |
| POST /vendor/claims/{id}/resolve | Account | [decideProductClaim](../../../services/vendor-artisan-service/internal/usecases/product_warranties.go) | 200 | Required |
| POST /vendor/claims/{id}/visits | Account | [warrantyVisit](../../../services/vendor-artisan-service/internal/usecases/warranty_visits.go) | 200 | Required |
| POST /vendor/coupons | Account | [issueCoupon](../../../services/vendor-artisan-service/internal/usecases/coupons.go) | 201 | Required |
| POST /vendor/coupons/{id}/retire | Account | [retireCoupon](../../../services/vendor-artisan-service/internal/usecases/coupons.go) | 200 | Required |
| POST /vendor/custom-orders | Account | [createFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 201 | Required |
| POST /vendor/custom-orders/{id}/cancel | Account | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor/custom-orders/{id}/changes | Account | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor/custom-orders/{id}/dispatch | Account | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor/custom-orders/{id}/earnings | Account | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor/custom-orders/{id}/quote | Account | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor/custom-orders/{id}/remedy | Account | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor/custom-orders/{id}/return-refund | Account | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor/custom-orders/{id}/specifications | Account | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor/custom-orders/{id}/variations | Account | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor/customers | Account | [newContact](../../../services/vendor-artisan-service/internal/usecases/crm.go) | 201 | Required |
| POST /vendor/customers/{id}/consent | Account | [contactAction](../../../services/vendor-artisan-service/internal/usecases/crm.go) | 200 | Required |
| POST /vendor/customers/{id}/erase | Account | [contactAction](../../../services/vendor-artisan-service/internal/usecases/crm.go) | 200 | Required |
| POST /vendor/customers/{id}/export-request | Account | [contactAction](../../../services/vendor-artisan-service/internal/usecases/crm.go) | 201 | Required |
| POST /vendor/customers/{id}/notes | Account | [contactAction](../../../services/vendor-artisan-service/internal/usecases/crm.go) | 200 | Required |
| POST /vendor/customers/{id}/receipts | Account | [contactAction](../../../services/vendor-artisan-service/internal/usecases/crm.go) | 200 | Required |
| POST /vendor/delivery-routes | Account | [createDeliveryRoute](../../../services/vendor-artisan-service/internal/usecases/delivery_routes.go) | 201 | Required |
| POST /vendor/equipment | Account | [registerEquipment](../../../services/vendor-artisan-service/internal/usecases/rental_equipment.go) | 201 | Required |
| POST /vendor/equipment/{id}/inspections | Account | [inspectEquipment](../../../services/vendor-artisan-service/internal/usecases/rental_equipment.go) | 200 | Required |
| POST /vendor/equipment/{id}/maintenance | Account | [inspectEquipment](../../../services/vendor-artisan-service/internal/usecases/rental_equipment.go) | 200 | Required |
| POST /vendor/goods-schedules/{id}/offer | Account | [proposeGoodsSchedule](../../../services/vendor-artisan-service/internal/usecases/goods_schedule.go) | 201 | Required |
| POST /vendor/inventory/adjust | Account | [decideCount](../../../services/vendor-artisan-service/internal/usecases/stock_counts.go) | 200 | Required |
| POST /vendor/inventory/conditions | Account | [isolateStock](../../../services/vendor-artisan-service/internal/usecases/stock_conditions.go) | 201 | Required |
| POST /vendor/inventory/conditions/{id}/clear | Account | [clearCondition](../../../services/vendor-artisan-service/internal/usecases/stock_conditions.go) | 200 | Required |
| POST /vendor/inventory/counterchecks | Account | [verifyStockCount](../../../services/vendor-artisan-service/internal/usecases/stock_approvals.go) | 201 | Required |
| POST /vendor/inventory/counts | Account | [submitCount](../../../services/vendor-artisan-service/internal/usecases/stock_counts.go) | 201 | Required |
| POST /vendor/inventory/receive | Account | [receiveStock](../../../services/vendor-artisan-service/internal/usecases/inventory.go) | 201 | Required |
| POST /vendor/inventory/replenishment | Account | [setReplenishment](../../../services/vendor-artisan-service/internal/usecases/replenishment.go) | 200 | Required |
| POST /vendor/inventory/reserve | Account | [reserveStock](../../../services/vendor-artisan-service/internal/usecases/inventory.go) | 201 | Required |
| POST /vendor/managed-supply/{id}/claim | Account | [sellerSupplyClaim](../../../services/vendor-artisan-service/internal/usecases/managed_claim.go) | 200 | Required |
| POST /vendor/managed-supply/{id}/dispatch | Account | [dispatchSupply](../../../services/vendor-artisan-service/internal/usecases/managed_fulfillment.go) | 200 | Required |
| POST /vendor/managed-supply/{id}/invoice | Account | [issueSupplyInvoice](../../../services/vendor-artisan-service/internal/usecases/managed_invoice.go) | 201 | Required |
| POST /vendor/orders/{id}/cancel | Account | [decideOrder](../../../services/vendor-artisan-service/internal/usecases/order_actions.go) | 200 | Required |
| POST /vendor/orders/{id}/confirm | Account | [decideOrder](../../../services/vendor-artisan-service/internal/usecases/order_actions.go) | 200 | Required |
| POST /vendor/orders/{id}/earnings | Account | [authorizeEarnings](../../../services/vendor-artisan-service/internal/usecases/order_earnings.go) | 200 | Required |
| POST /vendor/orders/{id}/line-cancellations | Account | [decideLineCancellation](../../../services/vendor-artisan-service/internal/usecases/order_line_cancellation.go) | 200 | Required |
| POST /vendor/orders/{id}/notes | Account | [orderNotes](../../../services/vendor-artisan-service/internal/usecases/order_disputes.go) | 201 | Required |
| POST /vendor/orders/{id}/shipments | Account | [manageShipment](../../../services/vendor-artisan-service/internal/usecases/shipments.go) | 200 | Required |
| POST /vendor/packings | Account | [shipmentCommand](../../../services/vendor-artisan-service/internal/usecases/shipments.go) | 200 | Required |
| POST /vendor/pick-lists | Account | [shipmentCommand](../../../services/vendor-artisan-service/internal/usecases/shipments.go) | 200 | Required |
| POST /vendor/pickup-windows | Account | [createPickupWindow](../../../services/vendor-artisan-service/internal/usecases/pickup_slots.go) | 201 | Required |
| POST /vendor/pickup-windows/{id}/close | Account | [closePickupWindow](../../../services/vendor-artisan-service/internal/usecases/pickup_slots.go) | 200 | Required |
| POST /vendor/pickups/{id}/handover | Account | [manageShipment](../../../services/vendor-artisan-service/internal/usecases/shipments.go) | 200 | Required |
| POST /vendor/pos/approve-cart | Account | [approveCart](../../../services/vendor-artisan-service/internal/usecases/pos_approvals.go) | 201 | Required |
| POST /vendor/pos/electronic | Account | [createCharge](../../../services/vendor-artisan-service/internal/usecases/pos_electronic.go) | 201, 200 | Required |
| POST /vendor/pos/electronic/{id}/earnings | Account | [chargeEarnings](../../../services/vendor-artisan-service/internal/usecases/pos_electronic.go) | 200 | Required |
| POST /vendor/pos/registers | Account | [newRegister](../../../services/vendor-artisan-service/internal/usecases/pos_registers.go) | 201 | Required |
| POST /vendor/pos/registers/{id}/supervisors | Account | [posSupervisor](../../../services/vendor-artisan-service/internal/usecases/pos_approvals.go) | 200 | Required |
| POST /vendor/pos/sales | Account | [posSale](../../../services/vendor-artisan-service/internal/usecases/pos_sales.go) | 201, 200 | Required |
| POST /vendor/pos/sales/{id}/dismiss | Account | [adjustReceipt](../../../services/vendor-artisan-service/internal/usecases/pos_receipts.go) | 200 | Required |
| POST /vendor/pos/sales/{id}/return | Account | [adjustReceipt](../../../services/vendor-artisan-service/internal/usecases/pos_receipts.go) | 200, 202 | Required |
| POST /vendor/pos/sales/{id}/void | Account | [adjustReceipt](../../../services/vendor-artisan-service/internal/usecases/pos_receipts.go) | 200, 202 | Required |
| POST /vendor/pos/shifts | Account | [openTill](../../../services/vendor-artisan-service/internal/usecases/pos_registers.go) | 201 | Required |
| POST /vendor/pos/shifts/{id}/approve-variance | Account | [settleTill](../../../services/vendor-artisan-service/internal/usecases/pos_registers.go) | 200 | Required |
| POST /vendor/pos/shifts/{id}/close | Account | [settleTill](../../../services/vendor-artisan-service/internal/usecases/pos_registers.go) | 200 | Required |
| POST /vendor/pos/sync | Account | [posSale](../../../services/vendor-artisan-service/internal/usecases/pos_sales.go) | 201, 200, 202 | Required |
| POST /vendor/procurement/purchase-orders | Account | [supplyBid](../../../services/vendor-artisan-service/internal/usecases/procurement_bids.go) | 201 | Required |
| POST /vendor/procurement/purchase-orders/{id}/cancel | Account | [purchaseAction](../../../services/vendor-artisan-service/internal/usecases/procurement_orders.go) | 200 | Required |
| POST /vendor/procurement/purchase-orders/{id}/changes | Account | [changePurchase](../../../services/vendor-artisan-service/internal/usecases/procurement_changes.go) | 201 | Required |
| POST /vendor/procurement/purchase-orders/{id}/changes/decide | Account | [changePurchase](../../../services/vendor-artisan-service/internal/usecases/procurement_changes.go) | 200 | Required |
| POST /vendor/procurement/purchase-orders/{id}/dispatch | Account | [dispatchPurchase](../../../services/vendor-artisan-service/internal/usecases/procurement_stock.go) | 200 | Required |
| POST /vendor/procurement/purchase-orders/{id}/invoice-requests | Account | [purchaseInvoice](../../../services/vendor-artisan-service/internal/usecases/procurement_reconciliation.go) | 201 | Required |
| POST /vendor/procurement/purchase-orders/{id}/invoice-requests/cancel | Account | [purchaseInvoice](../../../services/vendor-artisan-service/internal/usecases/procurement_reconciliation.go) | 200 | Required |
| POST /vendor/procurement/purchase-orders/{id}/match-invoice | Account | [purchaseAction](../../../services/vendor-artisan-service/internal/usecases/procurement_orders.go) | 200 | Required |
| POST /vendor/procurement/purchase-orders/{id}/receive | Account | [purchaseAction](../../../services/vendor-artisan-service/internal/usecases/procurement_orders.go) | 200 | Required |
| POST /vendor/procurement/purchase-orders/{id}/reorder | Account | [reorderPurchase](../../../services/vendor-artisan-service/internal/usecases/procurement_changes.go) | 201 | Required |
| POST /vendor/procurement/purchase-orders/{id}/return | Account | [purchaseAction](../../../services/vendor-artisan-service/internal/usecases/procurement_orders.go) | 200 | Required |
| POST /vendor/procurement/rfqs | Account | [newRFQ](../../../services/vendor-artisan-service/internal/usecases/procurement.go) | 201 | Required |
| POST /vendor/procurement/rfqs/{id}/awards | Account | [awardSupply](../../../services/vendor-artisan-service/internal/usecases/procurement_awards.go) | 201 | Required |
| POST /vendor/procurement/rfqs/{id}/bids | Account | [supplyBid](../../../services/vendor-artisan-service/internal/usecases/procurement_bids.go) | 201 | Required |
| POST /vendor/procurement/rfqs/{id}/cancel | Account | [cancelRFQ](../../../services/vendor-artisan-service/internal/usecases/procurement.go) | 200 | Required |
| POST /vendor/procurement/rfqs/{id}/clarifications | Account | [bidNote](../../../services/vendor-artisan-service/internal/usecases/procurement_bids.go) | 200 | Required |
| POST /vendor/procurement/rfqs/{id}/withdraw | Account | [bidNote](../../../services/vendor-artisan-service/internal/usecases/procurement_bids.go) | 200 | Required |
| POST /vendor/procurement/suppliers | Account | [newSupplier](../../../services/vendor-artisan-service/internal/usecases/procurement.go) | 201 | Required |
| POST /vendor/procurement/supply-agreements | Account | [proposeSupply](../../../services/vendor-artisan-service/internal/usecases/procurement_agreements.go) | 201 | Required |
| POST /vendor/procurement/supply-agreements/{id}/decide | Account | [decideSupply](../../../services/vendor-artisan-service/internal/usecases/procurement_agreements.go) | 200 | Required |
| POST /vendor/product-imports | Account | [previewImport](../../../services/vendor-artisan-service/internal/usecases/imports.go) | 201 | Required |
| POST /vendor/product-imports/{id}/commit | Account | [commitImport](../../../services/vendor-artisan-service/internal/usecases/imports.go) | 200 | Required |
| POST /vendor/production-orders | Account | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor/production-orders/{id}/complete | Account | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor/production-orders/{id}/consume | Account | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor/production-orders/{id}/quality-check | Account | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor/production-orders/{id}/steps | Account | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor/products | Account | [saveProduct](../../../services/vendor-artisan-service/internal/usecases/products.go) | 201 | Required |
| POST /vendor/products/{id}/archive | Account | [productTransition](../../../services/vendor-artisan-service/internal/usecases/product_publication.go) | 200 | Required |
| POST /vendor/products/{id}/pause | Account | [productTransition](../../../services/vendor-artisan-service/internal/usecases/product_publication.go) | 200 | Required |
| POST /vendor/products/{id}/prices | Account | [setPrices](../../../services/vendor-artisan-service/internal/usecases/prices.go) | 201 | Required |
| POST /vendor/products/{id}/publish | Account | [productTransition](../../../services/vendor-artisan-service/internal/usecases/product_publication.go) | 200 | Required |
| POST /vendor/products/{id}/recall | Account | [reportRecall](../../../services/vendor-artisan-service/internal/usecases/product_recalls.go) | 200 | Required |
| POST /vendor/products/{id}/submit | Account | [productTransition](../../../services/vendor-artisan-service/internal/usecases/product_publication.go) | 200 | Required |
| POST /vendor/products/{id}/variants | Account | [appendVariants](../../../services/vendor-artisan-service/internal/usecases/product_variants.go) | 200 | Required |
| POST /vendor/project-supply/{id}/bids | Account | [submitSiteBid](../../../services/vendor-artisan-service/internal/usecases/project_materials.go) | 201 | Required |
| POST /vendor/project-supply/{id}/dispatch | Account | [dispatchSiteOrder](../../../services/vendor-artisan-service/internal/usecases/project_materials.go) | 200 | Required |
| POST /vendor/project-supply/{id}/invoices | Account | [issueSiteInvoice](../../../services/vendor-artisan-service/internal/usecases/project_invoice.go) | 201 | Required |
| POST /vendor/promotions | Account | [newPromotion](../../../services/vendor-artisan-service/internal/usecases/promotions.go) | 201 | Required |
| POST /vendor/promotions/{id}/withdraw | Account | [withdrawPromotion](../../../services/vendor-artisan-service/internal/usecases/promotions.go) | 200 | Required |
| POST /vendor/quotes/preview | Account | [previewPrice](../../../services/vendor-artisan-service/internal/usecases/prices.go) | 201 | Required |
| POST /vendor/receipts | Account | [receiveStock](../../../services/vendor-artisan-service/internal/usecases/inventory.go) | 201 | Required |
| POST /vendor/rentals/{id}/close | Account | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor/rentals/{id}/continuations | Account | [rentalContinuation](../../../services/vendor-artisan-service/internal/usecases/rental_continuations.go) | 201 | Required |
| POST /vendor/rentals/{id}/decide-early-return | Account | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor/rentals/{id}/dispatch | Account | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor/rentals/{id}/earnings | Account | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor/rentals/{id}/extend | Account | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor/rentals/{id}/handover | Account | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor/rentals/{id}/inspect | Account | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor/rentals/{id}/offer-replacement | Account | [rentalReplacement](../../../services/vendor-artisan-service/internal/usecases/rental_replacement.go) | 200 | Required |
| POST /vendor/rentals/{id}/report-damage | Account | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor/rentals/{id}/return | Account | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor/reservations/{id}/release | Account | [releaseStock](../../../services/vendor-artisan-service/internal/usecases/inventory.go) | 200 | Required |
| POST /vendor/returns/{id}/authorize | Account | [handleReturn](../../../services/vendor-artisan-service/internal/usecases/returns.go) | 200 | Required |
| POST /vendor/returns/{id}/inspect | Account | [handleReturn](../../../services/vendor-artisan-service/internal/usecases/returns.go) | 200 | Required |
| POST /vendor/returns/{id}/receive | Account | [handleReturn](../../../services/vendor-artisan-service/internal/usecases/returns.go) | 200 | Required |
| POST /vendor/returns/{id}/replace | Account | [offerReplacement](../../../services/vendor-artisan-service/internal/usecases/replacements.go) | 200 | Required |
| POST /vendor/returns/{id}/request-refund | Account | [requestGoodsRefund](../../../services/vendor-artisan-service/internal/usecases/refund_requests.go) | 200 | Required |
| POST /vendor/returns/{id}/supplier-claim | Account | [supplierReturnClaim](../../../services/vendor-artisan-service/internal/usecases/return_suppliers.go) | 201 | Required |
| POST /vendor/reviews/{id}/respond | Account | [feedbackReply](../../../services/vendor-artisan-service/internal/usecases/reviews.go) | 202 | Required |
| POST /vendor/shipments/{id}/book | Account | [transportAction](../../../services/vendor-artisan-service/internal/usecases/transport.go) | 200 | Required |
| POST /vendor/shipments/{id}/cancel | Account | [manageShipment](../../../services/vendor-artisan-service/internal/usecases/shipments.go) | 200 | Required |
| POST /vendor/shipments/{id}/cancel-delivery | Account | [transportAction](../../../services/vendor-artisan-service/internal/usecases/transport.go) | 200 | Required |
| POST /vendor/shipments/{id}/delivered | Account | [transportAction](../../../services/vendor-artisan-service/internal/usecases/transport.go) | 200 | Required |
| POST /vendor/shipments/{id}/dispatch | Account | [transportAction](../../../services/vendor-artisan-service/internal/usecases/transport.go) | 200 | Required |
| POST /vendor/shipments/{id}/fail | Account | [transportAction](../../../services/vendor-artisan-service/internal/usecases/transport.go) | 200 | Required |
| POST /vendor/shipments/{id}/pack | Account | [manageShipment](../../../services/vendor-artisan-service/internal/usecases/shipments.go) | 200 | Required |
| POST /vendor/shipments/{id}/quote | Account | [transportAction](../../../services/vendor-artisan-service/internal/usecases/transport.go) | 200 | Required |
| POST /vendor/shipments/{id}/record-proof | Account | [manageShipment](../../../services/vendor-artisan-service/internal/usecases/shipments.go) | 200 | Required |
| POST /vendor/supplier-claims/{id}/respond | Account | [respondSupplierClaim](../../../services/vendor-artisan-service/internal/usecases/return_suppliers.go) | 200 | Required |
| POST /vendor/suppliers | Account | [newSupplier](../../../services/vendor-artisan-service/internal/usecases/procurement.go) | 201 | Required |
| POST /vendor/suppliers/{id}/disputes | Account | [supplierDispute](../../../services/vendor-artisan-service/internal/usecases/crm_suppliers.go) | 200 | Required |
| POST /vendor/suppliers/{id}/erase | Account | [supplierPrivacy](../../../services/vendor-artisan-service/internal/usecases/crm_supplier_privacy.go) | 200 | Required |
| POST /vendor/suppliers/{id}/export-request | Account | [supplierPrivacy](../../../services/vendor-artisan-service/internal/usecases/crm_supplier_privacy.go) | 201 | Required |
| POST /vendor/suppliers/{id}/prices | Account | [supplierPrice](../../../services/vendor-artisan-service/internal/usecases/crm_suppliers.go) | 201 | Required |
| POST /vendor/transfers | Account | [warehouseTransfer](../../../services/vendor-artisan-service/internal/usecases/transfers.go) | 201 | Required |
| POST /vendor/transfers/{id}/cancel | Account | [warehouseTransfer](../../../services/vendor-artisan-service/internal/usecases/transfers.go) | 200 | Required |
| POST /vendor/transfers/{id}/dispatch | Account | [warehouseTransfer](../../../services/vendor-artisan-service/internal/usecases/transfers.go) | 200 | Required |
| POST /vendor/transfers/{id}/receive | Account | [warehouseTransfer](../../../services/vendor-artisan-service/internal/usecases/transfers.go) | 200 | Required |
| POST /vendor/transfers/{id}/resolve | Account | [warehouseTransfer](../../../services/vendor-artisan-service/internal/usecases/transfers.go) | 200 | Required |
| POST /vendor/warehouses | Account | [createWarehouse](../../../services/vendor-artisan-service/internal/usecases/inventory.go) | 201 | Required |
| POST /vendor/warehouses/{id}/bins | Account | [binCommand](../../../services/vendor-artisan-service/internal/usecases/warehouse_bins.go) | 201 | Required |
| POST /vendor/warehouses/{id}/bins/retire | Account | [binCommand](../../../services/vendor-artisan-service/internal/usecases/warehouse_bins.go) | 200 | Required |
| POST /vendor/warehouses/{id}/close | Account | [changeWarehouse](../../../services/vendor-artisan-service/internal/usecases/warehouse_lifecycle.go) | 200 | Required |
| POST /vendor/warehouses/{id}/putaway | Account | [binCommand](../../../services/vendor-artisan-service/internal/usecases/warehouse_bins.go) | 200 | Required |
| POST /vendor/warranties/{id}/extensions | Account | [offerExtension](../../../services/vendor-artisan-service/internal/usecases/warranty_extensions.go) | 201 | Required |
| POST /vendor/warranty-extensions/{id}/respond | Account | [signExtension](../../../services/vendor-artisan-service/internal/usecases/warranty_extension_decisions.go) | 200 | Required |
| POST /verification-cases/{id}/appeal | Account | [proofAppeal](../../../services/vendor-artisan-service/internal/usecases/proof_appeals.go) | 202 | Required |
| POST /verification-cases/{id}/eligibility-review | Account | [reviewEligibility](../../../services/vendor-artisan-service/internal/usecases/eligibility.go) | 200 | Required |
| POST /verification-cases/{id}/reapply | Account | [replaceEvidence](../../../services/vendor-artisan-service/internal/usecases/reapplication.go) | 201 | Required |
| POST /verification-cases/{id}/refresh | Account | [refreshWorkspaceVerification](../../../services/vendor-artisan-service/internal/usecases/workspace_verification.go) | 200 | Required |
| POST /verification-cases/{id}/registration-correction | Account | [correctRegistration](../../../services/vendor-artisan-service/internal/usecases/registration_correction.go) | 200 | Required |
| POST /verification-cases/{id}/renew | Account | [renewEvidence](../../../services/vendor-artisan-service/internal/usecases/reapplication.go) | 201 | Required |
| POST /verification-cases/{id}/representatives | Account | [changeRepresentatives](../../../services/vendor-artisan-service/internal/usecases/reapplication.go) | 201 | Required |
| POST /verification-cases/{id}/submit | Account | [submitWorkspaceVerification](../../../services/vendor-artisan-service/internal/usecases/workspace_verification.go) | 202 | Required |
| POST /work-requests/{id}/accept | Approved artisan | [action](../../../services/vendor-artisan-service/internal/usecases/artisan.go) | 200 | Required |
| POST /work-requests/{id}/arrive | Approved artisan | [action](../../../services/vendor-artisan-service/internal/usecases/artisan.go) | 200 | Required |
| POST /work-requests/{id}/complete | Approved artisan | [action](../../../services/vendor-artisan-service/internal/usecases/artisan.go) | 200 | Required |
| POST /work-requests/{id}/decline | Approved artisan | [action](../../../services/vendor-artisan-service/internal/usecases/artisan.go) | 200 | Required |
| POST /work-requests/{id}/evidence | Approved artisan | [addEvidence](../../../services/vendor-artisan-service/internal/usecases/artisan.go) | 201 | Required |
| POST /workspaces | Account | [createBusinessWorkspace](../../../services/vendor-artisan-service/internal/usecases/onboarding.go) | 201 | Required |
| POST /workspaces/{id}/approval-rules | Account | [changeStockRule](../../../services/vendor-artisan-service/internal/usecases/stock_approvals.go) | 201 | Required |
| POST /workspaces/{id}/branches | Account | [workforceUnits](../../../services/vendor-artisan-service/internal/usecases/workforce_units.go) | 201 | Required |
| POST /workspaces/{id}/closure-requests | Account | [requestPrivacy](../../../services/vendor-artisan-service/internal/usecases/privacy.go) | 202 | Required |
| POST /workspaces/{id}/departments | Account | [workforceUnits](../../../services/vendor-artisan-service/internal/usecases/workforce_units.go) | 201 | Required |
| POST /workspaces/{id}/inventory-valuations | Account | [stockValuations](../../../services/vendor-artisan-service/internal/usecases/stock_valuations.go) | 201 | Required |
| POST /workspaces/{id}/invitations | Account | [inviteStaff](../../../services/vendor-artisan-service/internal/usecases/staff.go) | 201 | Required |
| POST /workspaces/{id}/product-uploads | Account | [startProductUpload](../../../services/vendor-artisan-service/internal/usecases/product_uploads.go) | 201 | Required |
| POST /workspaces/{id}/product-uploads/{media_id}/complete | Account | [productUpload](../../../services/vendor-artisan-service/internal/usecases/product_uploads.go) | 200 | Required |
| POST /workspaces/{id}/select | Account | [selectProviderWorkspace](../../../services/vendor-artisan-service/internal/usecases/workspaces.go) | 200 | Required |
| POST /workspaces/{id}/service-uploads | Account | [startProductUpload](../../../services/vendor-artisan-service/internal/usecases/product_uploads.go) | 201 | Required |
| POST /workspaces/{id}/service-uploads/{media_id}/complete | Account | [productUpload](../../../services/vendor-artisan-service/internal/usecases/product_uploads.go) | 200 | Required |
| POST /workspaces/{id}/staff-roles | Account | [createStaffTemplate](../../../services/vendor-artisan-service/internal/usecases/staff_templates.go) | 201 | Required |
| POST /workspaces/{id}/teams | Account | [workforceUnits](../../../services/vendor-artisan-service/internal/usecases/workforce_units.go) | 201 | Required |
| POST /workspaces/{id}/verification-cases | Account | [openWorkspaceVerification](../../../services/vendor-artisan-service/internal/usecases/workspace_verification.go) | 201 | Required |
| POST /workspaces/{id}/verification-uploads | Account | [initiateWorkspaceVerificationUpload](../../../services/vendor-artisan-service/internal/usecases/workspace_verification_uploads.go) | 201 | Required |
| POST /workspaces/{id}/verification-uploads/{media_id}/complete | Account | [completeWorkspaceVerificationUpload](../../../services/vendor-artisan-service/internal/usecases/workspace_verification_uploads.go) | 200 | Declared |
| PUT /artisan/emergency/availability | Account | [setDispatch](../../../services/vendor-artisan-service/internal/usecases/emergency_availability.go) | 200 | Required |
| PUT /dashboard/preferences | Account | [dashboardPreference](../../../services/vendor-artisan-service/internal/usecases/reporting.go) | 200 | Required |
| PUT /memberships/{id}/team | Account | [placeEmployee](../../../services/vendor-artisan-service/internal/usecases/workforce_placements.go) | 200 | Required |
| PUT /notifications/preferences | Account | [noticePreferences](../../../services/vendor-artisan-service/internal/usecases/activity_preferences.go) | 200 | Required |
| PUT /onboarding/{id}/role-details/{role} | Account | [saveOnboardingRole](../../../services/vendor-artisan-service/internal/usecases/onboarding.go) | 200 | Required |
| PUT /profile | Approved artisan | [putProfile](../../../services/vendor-artisan-service/internal/usecases/profile.go) | 200 | Required |
| PUT /vendor/products/{id}/links | Account | [setProductLinks](../../../services/vendor-artisan-service/internal/usecases/product_connections.go) | 200 | Required |

## Internal operations

207 methods under /internal/v1. See [OpenAPI](../../../contracts/internal/openapi/artisan-service-domain.yaml) for parameters, requests and responses.

| Method and relative path | Access | Handler | Success | Idempotency header |
|---|---|---|---|---|
| GET /artisans/search | BusinessOperationsService, IndividualOwnerService, PropertyManagerService | [internalSearch](../../../services/vendor-artisan-service/internal/usecases/profile.go) | 200 | Absent |
| GET /vendor-artisan/admin/roles/{id}/oversight | AdminService | [providerOversight](../../../services/vendor-artisan-service/internal/usecases/provider_oversight.go) | 200 | Absent |
| GET /vendor-artisan/artisans | MarketplaceService | [marketplaceArtisanSearch](../../../services/vendor-artisan-service/internal/usecases/profile.go) | 200 | Absent |
| GET /vendor-artisan/booking-activity/{id} | MarketplaceService | [appointmentAlert](../../../services/vendor-artisan-service/internal/usecases/appointment_alert.go) | 200 | Absent |
| GET /vendor-artisan/bookings | MarketplaceService | [listBookings](../../../services/vendor-artisan-service/internal/usecases/service_bookings.go) | 200 | Absent |
| GET /vendor-artisan/bookings/{id}/payment | MarketplaceService | [bookingPayment](../../../services/vendor-artisan-service/internal/usecases/booking_payment.go) | 200 | Absent |
| GET /vendor-artisan/categories | MarketplaceService | [directoryCategories](../../../services/vendor-artisan-service/internal/usecases/taxonomy.go) | 200 | Absent |
| GET /vendor-artisan/combined/packages | MarketplaceService | [mixedPackages](../../../services/vendor-artisan-service/internal/usecases/combined_packages.go) | 200 | Absent |
| GET /vendor-artisan/combined/transactions/{id} | MarketplaceService | [mixedTransaction](../../../services/vendor-artisan-service/internal/usecases/combined_checkout.go) | 200 | Absent |
| GET /vendor-artisan/commands/{id} | AdminService | [recoveryRead](../../../services/vendor-artisan-service/internal/usecases/recovery.go) | 200 | Absent |
| GET /vendor-artisan/commerce/commitments/{id} | MarketplaceService | [readCommitment](../../../services/vendor-artisan-service/internal/usecases/commitments.go) | 200 | Absent |
| GET /vendor-artisan/commerce/commitments/{id}/orders | MarketplaceService | [readOrderGroup](../../../services/vendor-artisan-service/internal/usecases/seller_orders.go) | 200 | Absent |
| GET /vendor-artisan/commerce/commitments/{id}/pickup | MarketplaceService | [readPickup](../../../services/vendor-artisan-service/internal/usecases/checkout_pickup.go) | 200 | Absent |
| GET /vendor-artisan/commerce/goods-schedules/{id} | MarketplaceService | [readGoodsSchedule](../../../services/vendor-artisan-service/internal/usecases/goods_schedule.go) | 200 | Absent |
| GET /vendor-artisan/commerce/order-preferences/{id} | MarketplaceService | [customerPreference](../../../services/vendor-artisan-service/internal/usecases/customer_preference.go) | 200 | Absent |
| GET /vendor-artisan/commerce/product-warranties/{id} | MarketplaceService | [holderWarranty](../../../services/vendor-artisan-service/internal/usecases/warranty_transfer.go) | 200 | Absent |
| GET /vendor-artisan/communications/contexts | MarketplaceService, ProfessionalServicesService | [communicationHistory](../../../services/vendor-artisan-service/internal/usecases/communication_consent.go) | 200 | Absent |
| GET /vendor-artisan/communications/contexts/{id} | MarketplaceService, ProfessionalServicesService | [getCommunication](../../../services/vendor-artisan-service/internal/usecases/communications.go) | 200 | Absent |
| GET /vendor-artisan/complaints | MarketplaceService | [ownReports](../../../services/vendor-artisan-service/internal/usecases/insurance_incidents.go) | 200 | Absent |
| GET /vendor-artisan/contracts | MarketplaceService | [contracts](../../../services/vendor-artisan-service/internal/usecases/contracts.go) | 200 | Absent |
| GET /vendor-artisan/contracts/{id}/occurrences | MarketplaceService | [contracts](../../../services/vendor-artisan-service/internal/usecases/contracts.go) | 200 | Absent |
| GET /vendor-artisan/contracts/{id}/quote | MarketplaceService | [readContractQuote](../../../services/vendor-artisan-service/internal/usecases/contract_quotes.go) | 200 | Absent |
| GET /vendor-artisan/custom-orders | MarketplaceService | [factoryOrders](../../../services/vendor-artisan-service/internal/usecases/manufacturing_read.go) | 200 | Absent |
| GET /vendor-artisan/custom-orders/{id} | MarketplaceService | [factoryDetail](../../../services/vendor-artisan-service/internal/usecases/manufacturing_read.go) | 200 | Absent |
| GET /vendor-artisan/customer-rfqs | MarketplaceService | [customerRFQHistory](../../../services/vendor-artisan-service/internal/usecases/customer_rfq.go) | 200 | Absent |
| GET /vendor-artisan/customer-rfqs/{id} | MarketplaceService | [readCustomerRFQ](../../../services/vendor-artisan-service/internal/usecases/customer_rfq.go) | 200 | Absent |
| GET /vendor-artisan/equipment | MarketplaceService | [rentalCatalogue](../../../services/vendor-artisan-service/internal/usecases/rental_availability.go) | 200 | Absent |
| GET /vendor-artisan/insurance/claims/{id} | MarketplaceService | [readClaim](../../../services/vendor-artisan-service/internal/usecases/insurance_claims.go) | 200 | Absent |
| GET /vendor-artisan/insurance/claims/{id}/notice | MarketplaceService | [claimNotice](../../../services/vendor-artisan-service/internal/usecases/insurance_work.go) | 200 | Absent |
| GET /vendor-artisan/job-requests | MarketplaceService | [listJobRequests](../../../services/vendor-artisan-service/internal/usecases/job_requests.go) | 200 | Absent |
| GET /vendor-artisan/job-requests/{id}/clarifications | MarketplaceService | [readJobClarifications](../../../services/vendor-artisan-service/internal/usecases/job_clarifications.go) | 200 | Absent |
| GET /vendor-artisan/managed-supply/equipment | BusinessOperationsService, IndividualOwnerService, PropertyManagerService | [managedEquipment](../../../services/vendor-artisan-service/internal/usecases/managed_supply_reads.go) | 200 | Absent |
| GET /vendor-artisan/managed-supply/products | BusinessOperationsService, IndividualOwnerService, PropertyManagerService | [publicProducts](../../../services/vendor-artisan-service/internal/usecases/public_products.go) | 200 | Absent |
| GET /vendor-artisan/managed-supply/services | BusinessOperationsService, IndividualOwnerService, PropertyManagerService | [publicServices](../../../services/vendor-artisan-service/internal/usecases/service_publication.go) | 200 | Absent |
| GET /vendor-artisan/managed-supply/vendors | BusinessOperationsService, IndividualOwnerService, PropertyManagerService | [managedVendors](../../../services/vendor-artisan-service/internal/usecases/managed_supply_reads.go) | 200 | Absent |
| GET /vendor-artisan/managed-supply/wholesale | BusinessOperationsService | [managedWholesale](../../../services/vendor-artisan-service/internal/usecases/managed_supply_reads.go) | 200 | Absent |
| GET /vendor-artisan/managed-supply/{id} | PropertyManagerService | [managedState](../../../services/vendor-artisan-service/internal/usecases/managed_supply_reads.go) | 200 | Absent |
| GET /vendor-artisan/managed-supply/{id}/manager-feedback | PropertyManagerService | [managerFeedback](../../../services/vendor-artisan-service/internal/usecases/manager_feedback.go) | 200 | Absent |
| GET /vendor-artisan/managed-supply/{id}/status | BusinessOperationsService, IndividualOwnerService | [sourceSupplyStatus](../../../services/vendor-artisan-service/internal/usecases/managed_fulfillment.go) | 200 | Absent |
| GET /vendor-artisan/managed-supply/{id}/visit | BusinessOperationsService, IndividualOwnerService | [managedVisitStatus](../../../services/vendor-artisan-service/internal/usecases/managed_visit.go) | 200 | Absent |
| GET /vendor-artisan/managed-supply/{id}/visit/feedback | BusinessOperationsService, IndividualOwnerService | [managedFeedback](../../../services/vendor-artisan-service/internal/usecases/managed_feedback.go) | 200 | Absent |
| GET /vendor-artisan/pos-charges/{id} | MarketplaceService | [readCharge](../../../services/vendor-artisan-service/internal/usecases/pos_electronic.go) | 200 | Absent |
| GET /vendor-artisan/procurement/requests/{id} | BusinessOperationsService, IndividualOwnerService | [readBusinessRFQ](../../../services/vendor-artisan-service/internal/usecases/business_procurement.go) | 200 | Absent |
| GET /vendor-artisan/product-recalls/{id}/notice | MarketplaceService | [recallNotice](../../../services/vendor-artisan-service/internal/usecases/product_recalls.go) | 200 | Absent |
| GET /vendor-artisan/products | MarketplaceService | [publicProducts](../../../services/vendor-artisan-service/internal/usecases/public_products.go) | 200 | Absent |
| GET /vendor-artisan/products/{id} | MarketplaceService | [publicProducts](../../../services/vendor-artisan-service/internal/usecases/public_products.go) | 200 | Absent |
| GET /vendor-artisan/products/{id}/image | MarketplaceService | [productImage](../../../services/vendor-artisan-service/internal/usecases/storefront_images.go) | 200 | Absent |
| GET /vendor-artisan/products/{id}/related | MarketplaceService | [productLinks](../../../services/vendor-artisan-service/internal/usecases/product_connections.go) | 200 | Absent |
| GET /vendor-artisan/products/{id}/reviews | MarketplaceService | [listingReviews](../../../services/vendor-artisan-service/internal/usecases/reviews_reads.go) | 200 | Absent |
| GET /vendor-artisan/project-supply/contracts/{id}/completion | ProfessionalServicesService | [projectCompletion](../../../services/vendor-artisan-service/internal/usecases/project_completion.go) | 200 | Absent |
| GET /vendor-artisan/project-supply/contracts/{id}/progress | ProfessionalServicesService | [projectProgress](../../../services/vendor-artisan-service/internal/usecases/project_progress.go) | 200 | Absent |
| GET /vendor-artisan/project-supply/{id} | ProfessionalServicesService | [readSupply](../../../services/vendor-artisan-service/internal/usecases/project_site.go) | 200 | Absent |
| GET /vendor-artisan/reconciliation/{id} | AdminService | [recoveryRead](../../../services/vendor-artisan-service/internal/usecases/recovery.go) | 200 | Absent |
| GET /vendor-artisan/rental-catalogue | MarketplaceService | [publicRentals](../../../services/vendor-artisan-service/internal/usecases/rental_catalogue.go) | 200 | Absent |
| GET /vendor-artisan/rentals | MarketplaceService | [listRentals](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Absent |
| GET /vendor-artisan/rentals/{id} | MarketplaceService | [rentalRead](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Absent |
| GET /vendor-artisan/resident-visits/{id} | MarketplaceService | [residentVisits](../../../services/vendor-artisan-service/internal/usecases/resident_visits.go) | 200 | Absent |
| GET /vendor-artisan/reviews | MarketplaceService | [ownFeedback](../../../services/vendor-artisan-service/internal/usecases/reviews_reads.go) | 200 | Absent |
| GET /vendor-artisan/risk/alerts | MarketplaceService | [riskAlerts](../../../services/vendor-artisan-service/internal/usecases/reviews_reads.go) | 200 | Absent |
| GET /vendor-artisan/service-warranties | MarketplaceService | [serviceWarranties](../../../services/vendor-artisan-service/internal/usecases/service_warranty_claims.go) | 200 | Absent |
| GET /vendor-artisan/services | MarketplaceService | [publicServices](../../../services/vendor-artisan-service/internal/usecases/service_publication.go) | 200 | Absent |
| GET /vendor-artisan/services/{id} | MarketplaceService | [publicServices](../../../services/vendor-artisan-service/internal/usecases/service_publication.go) | 200 | Absent |
| GET /vendor-artisan/services/{id}/price-preview | MarketplaceService | [servicePreview](../../../services/vendor-artisan-service/internal/usecases/service_preview.go) | 200 | Absent |
| GET /vendor-artisan/services/{id}/reviews | MarketplaceService | [listingReviews](../../../services/vendor-artisan-service/internal/usecases/reviews_reads.go) | 200 | Absent |
| GET /vendor-artisan/services/{id}/slots | MarketplaceService | [serviceAvailability](../../../services/vendor-artisan-service/internal/usecases/service_slots.go) | 200 | Absent |
| GET /vendor-artisan/storefronts | MarketplaceService | [profileDirectory](../../../services/vendor-artisan-service/internal/usecases/storefront.go) | 200 | Absent |
| GET /vendor-artisan/storefronts/{id} | MarketplaceService | [profileDirectory](../../../services/vendor-artisan-service/internal/usecases/storefront.go) | 200 | Absent |
| GET /vendor-artisan/storefronts/{id}/image | MarketplaceService | [profileImage](../../../services/vendor-artisan-service/internal/usecases/storefront_images.go) | 200 | Absent |
| GET /vendor-artisan/taxonomy/requests | AdminService | [categoryQueue](../../../services/vendor-artisan-service/internal/usecases/category_requests.go) | 200 | Absent |
| GET /vendor-artisan/taxonomy/{id}/effective-policy | AdminService, MarketplaceService | [effectivePolicy](../../../services/vendor-artisan-service/internal/usecases/publication.go) | 200 | Absent |
| GET /vendor-artisan/worker-observations | AdminService | [workerObservations](../../../services/vendor-artisan-service/internal/usecases/sweep_observations.go) | 200 | Absent |
| GET /work-requests/by-assignment/{id} | AdminService, BusinessOperationsService | [internalWork](../../../services/vendor-artisan-service/internal/usecases/artisan.go) | 200 | Absent |
| POST /accounts/{id}/status | AdminService, BusinessOperationsService | [internalAccountStatus](../../../services/vendor-artisan-service/internal/usecases/artisan.go) | 200 | Required |
| POST /vendor-artisan/admin/decisions | AdminService | [adminDecision](../../../services/vendor-artisan-service/internal/usecases/provider_admin_decisions.go) | 200 | Required |
| POST /vendor-artisan/admin/listings/{id}/document | AdminService | [moderationEvidence](../../../services/vendor-artisan-service/internal/usecases/moderation_evidence.go) | 200 | Declared |
| POST /vendor-artisan/artisan/work-packages/requests | ProfessionalServicesService | [requestProject](../../../services/vendor-artisan-service/internal/usecases/project_requests.go) | 200 | Required |
| POST /vendor-artisan/bookings/hold | MarketplaceService | [buyerBooking](../../../services/vendor-artisan-service/internal/usecases/service_bookings.go) | 200 | Required |
| POST /vendor-artisan/bookings/{id}/accept | MarketplaceService | [buyerBooking](../../../services/vendor-artisan-service/internal/usecases/service_bookings.go) | 200 | Required |
| POST /vendor-artisan/bookings/{id}/cancel | MarketplaceService | [buyerBooking](../../../services/vendor-artisan-service/internal/usecases/service_bookings.go) | 200 | Required |
| POST /vendor-artisan/bookings/{id}/claims | MarketplaceService | [workmanshipClaim](../../../services/vendor-artisan-service/internal/usecases/workmanship.go) | 200 | Required |
| POST /vendor-artisan/bookings/{id}/evidence | MarketplaceService | [visitEvidence](../../../services/vendor-artisan-service/internal/usecases/visit_evidence.go) | 200 | Required |
| POST /vendor-artisan/bookings/{id}/payment | MarketplaceService | [authorizeBookingPayment](../../../services/vendor-artisan-service/internal/usecases/booking_payment_sync.go) | 200 | Required |
| POST /vendor-artisan/bookings/{id}/visit/accept | MarketplaceService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/bookings/{id}/visit/accept-return | MarketplaceService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/bookings/{id}/visit/approve-change | MarketplaceService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/bookings/{id}/visit/authorize | MarketplaceService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/bookings/{id}/visit/decline-change | MarketplaceService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/bookings/{id}/visit/decline-return | MarketplaceService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/bookings/{id}/visit/no-show | MarketplaceService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/bookings/{id}/visit/raise-cap | MarketplaceService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/bookings/{id}/visit/revoke | MarketplaceService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/bookings/{id}/visit/rework | MarketplaceService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/combined/checkout | MarketplaceService | [mixedQuote](../../../services/vendor-artisan-service/internal/usecases/combined_packages.go) | 200 | Required |
| POST /vendor-artisan/combined/transactions/{id}/installation-review | MarketplaceService | [installationReview](../../../services/vendor-artisan-service/internal/usecases/combined_remedies.go) | 200 | Required |
| POST /vendor-artisan/commerce/claims | MarketplaceService | [buyerProductClaim](../../../services/vendor-artisan-service/internal/usecases/product_warranties.go) | 200 | Required |
| POST /vendor-artisan/commerce/commitments/authorize | MarketplaceService | [authorizeGoods](../../../services/vendor-artisan-service/internal/usecases/goods_payment.go) | 200 | Required |
| POST /vendor-artisan/commerce/commitments/cancel | MarketplaceService | [changeCommitment](../../../services/vendor-artisan-service/internal/usecases/commitments.go) | 200 | Required |
| POST /vendor-artisan/commerce/commitments/delegate | MarketplaceService | [authorizePickup](../../../services/vendor-artisan-service/internal/usecases/pickup_authority.go) | 200 | Required |
| POST /vendor-artisan/commerce/commitments/delegate-inspection | MarketplaceService | [inspectAsDelegate](../../../services/vendor-artisan-service/internal/usecases/pickup_authority.go) | 200 | Required |
| POST /vendor-artisan/commerce/commitments/delivery | MarketplaceService | [requestDelivery](../../../services/vendor-artisan-service/internal/usecases/transport.go) | 200 | Required |
| POST /vendor-artisan/commerce/commitments/hold | MarketplaceService | [changeCommitment](../../../services/vendor-artisan-service/internal/usecases/commitments.go) | 200 | Required |
| POST /vendor-artisan/commerce/commitments/inspection | MarketplaceService | [inspectPickup](../../../services/vendor-artisan-service/internal/usecases/shipments.go) | 200 | Required |
| POST /vendor-artisan/commerce/commitments/orders | MarketplaceService | [submitOrders](../../../services/vendor-artisan-service/internal/usecases/order_actions.go) | 200 | Required |
| POST /vendor-artisan/commerce/commitments/pickup | MarketplaceService | [reservePickup](../../../services/vendor-artisan-service/internal/usecases/checkout_pickup.go) | 200 | Required |
| POST /vendor-artisan/commerce/goods-schedules | MarketplaceService | [requestGoodsSchedule](../../../services/vendor-artisan-service/internal/usecases/goods_schedule.go) | 200 | Required |
| POST /vendor-artisan/commerce/goods-schedules/actions | MarketplaceService | [actGoodsSchedule](../../../services/vendor-artisan-service/internal/usecases/goods_schedule_action.go) | 200 | Required |
| POST /vendor-artisan/commerce/line-cancellations | MarketplaceService | [requestLineCancellation](../../../services/vendor-artisan-service/internal/usecases/order_line_cancellation.go) | 200 | Required |
| POST /vendor-artisan/commerce/order-disputes | MarketplaceService | [orderDispute](../../../services/vendor-artisan-service/internal/usecases/order_disputes.go) | 200 | Required |
| POST /vendor-artisan/commerce/order-preferences/{id} | MarketplaceService | [customerPreference](../../../services/vendor-artisan-service/internal/usecases/customer_preference.go) | 200 | Required |
| POST /vendor-artisan/commerce/quotes | MarketplaceService | [commerceQuote](../../../services/vendor-artisan-service/internal/usecases/commerce.go) | 200 | Required |
| POST /vendor-artisan/commerce/replacements | MarketplaceService | [collectReplacement](../../../services/vendor-artisan-service/internal/usecases/replacements.go) | 200 | Required |
| POST /vendor-artisan/commerce/returns | MarketplaceService | [requestReturn](../../../services/vendor-artisan-service/internal/usecases/returns.go) | 200 | Required |
| POST /vendor-artisan/commerce/warranty-extensions | MarketplaceService | [signExtension](../../../services/vendor-artisan-service/internal/usecases/warranty_extension_decisions.go) | 200 | Required |
| POST /vendor-artisan/commerce/warranty-handover | MarketplaceService | [acceptWarrantyHandover](../../../services/vendor-artisan-service/internal/usecases/warranty_servicing.go) | 200 | Required |
| POST /vendor-artisan/commerce/warranty-invitations | MarketplaceService | [inviteWarrantyHolder](../../../services/vendor-artisan-service/internal/usecases/warranty_transfer.go) | 200 | Required |
| POST /vendor-artisan/commerce/warranty-transfers | MarketplaceService | [transferWarranty](../../../services/vendor-artisan-service/internal/usecases/warranty_transfer.go) | 200 | Required |
| POST /vendor-artisan/commerce/warranty-visits | MarketplaceService | [chooseWarrantyVisit](../../../services/vendor-artisan-service/internal/usecases/warranty_visits.go) | 200 | Required |
| POST /vendor-artisan/communications/contexts | MarketplaceService, ProfessionalServicesService | [openCommunication](../../../services/vendor-artisan-service/internal/usecases/communications.go) | 200 | Required |
| POST /vendor-artisan/communications/contexts/{id}/consent | MarketplaceService, ProfessionalServicesService | [communicationConsent](../../../services/vendor-artisan-service/internal/usecases/communication_consent.go) | 200 | Required |
| POST /vendor-artisan/communications/contexts/{id}/participants/revoke | MarketplaceService, ProfessionalServicesService | [leaveCommunication](../../../services/vendor-artisan-service/internal/usecases/communications.go) | 200 | Required |
| POST /vendor-artisan/complaints | MarketplaceService | [reportCase](../../../services/vendor-artisan-service/internal/usecases/insurance_incidents.go) | 200 | Required |
| POST /vendor-artisan/contracts/{id}/accept | MarketplaceService | [buyerBooking](../../../services/vendor-artisan-service/internal/usecases/service_bookings.go) | 200 | Required |
| POST /vendor-artisan/contracts/{id}/pause | MarketplaceService | [manageContract](../../../services/vendor-artisan-service/internal/usecases/contracts.go) | 200 | Required |
| POST /vendor-artisan/contracts/{id}/renew | MarketplaceService | [manageContract](../../../services/vendor-artisan-service/internal/usecases/contracts.go) | 200 | Required |
| POST /vendor-artisan/contracts/{id}/resume | MarketplaceService | [manageContract](../../../services/vendor-artisan-service/internal/usecases/contracts.go) | 200 | Required |
| POST /vendor-artisan/contracts/{id}/terminate | MarketplaceService | [manageContract](../../../services/vendor-artisan-service/internal/usecases/contracts.go) | 200 | Required |
| POST /vendor-artisan/custom-orders | MarketplaceService | [createFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor-artisan/custom-orders/{id}/accept | MarketplaceService | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor-artisan/custom-orders/{id}/approve-design | MarketplaceService | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor-artisan/custom-orders/{id}/authorize-balance | MarketplaceService | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor-artisan/custom-orders/{id}/authorize-deposit | MarketplaceService | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor-artisan/custom-orders/{id}/cancel | MarketplaceService | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor-artisan/custom-orders/{id}/claim | MarketplaceService | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor-artisan/custom-orders/{id}/decide-variation | MarketplaceService | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor-artisan/custom-orders/{id}/defects | MarketplaceService | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor-artisan/custom-orders/{id}/dispute | MarketplaceService | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor-artisan/custom-orders/{id}/inspect | MarketplaceService | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor-artisan/custom-orders/{id}/installation | MarketplaceService | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor-artisan/custom-orders/{id}/receive | MarketplaceService | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor-artisan/custom-orders/{id}/resolve | MarketplaceService | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor-artisan/custom-orders/{id}/return | MarketplaceService | [changeFactoryOrder](../../../services/vendor-artisan-service/internal/usecases/manufacturing.go) | 200 | Required |
| POST /vendor-artisan/customer-rfqs | MarketplaceService | [customerRFQ](../../../services/vendor-artisan-service/internal/usecases/customer_rfq.go) | 200 | Required |
| POST /vendor-artisan/customer-rfqs/{id}/cancel | MarketplaceService | [cancelCustomerRFQ](../../../services/vendor-artisan-service/internal/usecases/customer_rfq.go) | 200 | Required |
| POST /vendor-artisan/incidents | MarketplaceService | [reportCase](../../../services/vendor-artisan-service/internal/usecases/insurance_incidents.go) | 200 | Required |
| POST /vendor-artisan/insurance/claims | MarketplaceService | [openClaim](../../../services/vendor-artisan-service/internal/usecases/insurance_claims.go) | 200 | Required |
| POST /vendor-artisan/insurance/claims/{id}/evidence | MarketplaceService | [claimAction](../../../services/vendor-artisan-service/internal/usecases/insurance_claims.go) | 200 | Required |
| POST /vendor-artisan/insurance/claims/{id}/record-outcome | MarketplaceService | [claimAction](../../../services/vendor-artisan-service/internal/usecases/insurance_claims.go) | 200 | Required |
| POST /vendor-artisan/insurance/claims/{id}/refer | MarketplaceService | [claimAction](../../../services/vendor-artisan-service/internal/usecases/insurance_claims.go) | 200 | Required |
| POST /vendor-artisan/insurance/claims/{id}/work-response | MarketplaceService | [claimWorkResponse](../../../services/vendor-artisan-service/internal/usecases/insurance_work.go) | 200 | Required |
| POST /vendor-artisan/job-requests | MarketplaceService | [requestJob](../../../services/vendor-artisan-service/internal/usecases/job_requests.go) | 200 | Required |
| POST /vendor-artisan/job-requests/{id}/accept | MarketplaceService | [decideJob](../../../services/vendor-artisan-service/internal/usecases/job_decisions.go) | 200 | Required |
| POST /vendor-artisan/job-requests/{id}/cancel | MarketplaceService | [decideJob](../../../services/vendor-artisan-service/internal/usecases/job_decisions.go) | 200 | Required |
| POST /vendor-artisan/job-requests/{id}/clarify | MarketplaceService | [clarifyJob](../../../services/vendor-artisan-service/internal/usecases/job_clarifications.go) | 200 | Required |
| POST /vendor-artisan/managed-supply | BusinessOperationsService, IndividualOwnerService, PropertyManagerService | [managedDispatch](../../../services/vendor-artisan-service/internal/usecases/managed_supply.go) | 200 | Required |
| POST /vendor-artisan/managed-supply/{id}/accept | BusinessOperationsService, IndividualOwnerService | [decideJob](../../../services/vendor-artisan-service/internal/usecases/job_decisions.go) | 200 | Required |
| POST /vendor-artisan/managed-supply/{id}/decision | BusinessOperationsService, IndividualOwnerService | [sourceSupplyDecision](../../../services/vendor-artisan-service/internal/usecases/managed_fulfillment.go) | 200 | Required |
| POST /vendor-artisan/managed-supply/{id}/manager-feedback | PropertyManagerService | [managerFeedback](../../../services/vendor-artisan-service/internal/usecases/manager_feedback.go) | 200 | Required |
| POST /vendor-artisan/managed-supply/{id}/visit/accept | BusinessOperationsService, IndividualOwnerService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/managed-supply/{id}/visit/authorize | BusinessOperationsService, IndividualOwnerService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/managed-supply/{id}/visit/evidence | BusinessOperationsService, IndividualOwnerService | [managedVisitPhoto](../../../services/vendor-artisan-service/internal/usecases/managed_visit.go) | 200 | Required |
| POST /vendor-artisan/managed-supply/{id}/visit/feedback | BusinessOperationsService, IndividualOwnerService | [managedFeedback](../../../services/vendor-artisan-service/internal/usecases/managed_feedback.go) | 200 | Required |
| POST /vendor-artisan/managed-supply/{id}/visit/no-show | BusinessOperationsService, IndividualOwnerService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/managed-supply/{id}/visit/revoke | BusinessOperationsService, IndividualOwnerService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/managed-supply/{id}/visit/rework | BusinessOperationsService, IndividualOwnerService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/occurrences/{id}/decline-reschedule | MarketplaceService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/occurrences/{id}/report-missed | MarketplaceService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/occurrences/{id}/reschedule | MarketplaceService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/pos-charges/{id} | MarketplaceService | [acceptCharge](../../../services/vendor-artisan-service/internal/usecases/pos_payment.go) | 200 | Required |
| POST /vendor-artisan/procurement/awards | BusinessOperationsService, IndividualOwnerService | [businessAward](../../../services/vendor-artisan-service/internal/usecases/business_awards.go) | 200 | Required |
| POST /vendor-artisan/procurement/requests | BusinessOperationsService, IndividualOwnerService | [publishBusinessRFQ](../../../services/vendor-artisan-service/internal/usecases/business_procurement.go) | 200 | Required |
| POST /vendor-artisan/project-supply/contracts/{id}/payables | BusinessOperationsService, IndividualOwnerService, PropertyOperationsService | [projectPayables](../../../services/vendor-artisan-service/internal/usecases/project_payables.go) | 200 | Declared |
| POST /vendor-artisan/project-supply/evidence | BusinessOperationsService, IndividualOwnerService, ProfessionalServicesService, PropertyOperationsService | [projectPhoto](../../../services/vendor-artisan-service/internal/usecases/project_photo.go) | 200 | Declared |
| POST /vendor-artisan/project-supply/requests | ProfessionalServicesService | [requestProject](../../../services/vendor-artisan-service/internal/usecases/project_requests.go) | 200 | Required |
| POST /vendor-artisan/project-supply/seal | ProfessionalServicesService | [sealProjectSchedule](../../../services/vendor-artisan-service/internal/usecases/project_requests.go) | 200 | Required |
| POST /vendor-artisan/project-supply/{id}/accept | ProfessionalServicesService | [decideJob](../../../services/vendor-artisan-service/internal/usecases/job_decisions.go) | 200 | Required |
| POST /vendor-artisan/project-supply/{id}/awards | ProfessionalServicesService | [awardSiteOrder](../../../services/vendor-artisan-service/internal/usecases/project_materials.go) | 200 | Required |
| POST /vendor-artisan/project-supply/{id}/cancel | ProfessionalServicesService | [decideJob](../../../services/vendor-artisan-service/internal/usecases/job_decisions.go) | 200 | Required |
| POST /vendor-artisan/project-supply/{id}/declarations | ProfessionalServicesService | [declareConflict](../../../services/vendor-artisan-service/internal/usecases/conflict_declarations.go) | 200 | Required |
| POST /vendor-artisan/project-supply/{id}/match-invoice | ProfessionalServicesService | [matchSiteInvoice](../../../services/vendor-artisan-service/internal/usecases/project_invoice.go) | 200 | Required |
| POST /vendor-artisan/project-supply/{id}/receipts | ProfessionalServicesService | [siteEntry](../../../services/vendor-artisan-service/internal/usecases/project_site.go) | 200 | Required |
| POST /vendor-artisan/project-supply/{id}/usage | ProfessionalServicesService | [siteEntry](../../../services/vendor-artisan-service/internal/usecases/project_site.go) | 200 | Required |
| POST /vendor-artisan/project-supply/{id}/visit/accept | ProfessionalServicesService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/project-supply/{id}/visit/authorize | ProfessionalServicesService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/project-supply/{id}/visit/revoke | ProfessionalServicesService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/project-supply/{id}/visit/rework | ProfessionalServicesService | [visitAction](../../../services/vendor-artisan-service/internal/usecases/service_visits.go) | 200 | Required |
| POST /vendor-artisan/reconciliation/{id}/replay | AdminService | [recoverEvent](../../../services/vendor-artisan-service/internal/usecases/recovery.go) | 200 | Required |
| POST /vendor-artisan/rentals/quote | MarketplaceService | [quoteRental](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor-artisan/rentals/{id}/accept-damage | MarketplaceService | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor-artisan/rentals/{id}/accept-replacement | MarketplaceService | [rentalReplacement](../../../services/vendor-artisan-service/internal/usecases/rental_replacement.go) | 200 | Required |
| POST /vendor-artisan/rentals/{id}/approve-extension | MarketplaceService | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor-artisan/rentals/{id}/authorize | MarketplaceService | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor-artisan/rentals/{id}/breakdown | MarketplaceService | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor-artisan/rentals/{id}/cancel | MarketplaceService | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor-artisan/rentals/{id}/confirm | MarketplaceService | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor-artisan/rentals/{id}/dispute | MarketplaceService | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor-artisan/rentals/{id}/receive | MarketplaceService | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor-artisan/rentals/{id}/remedy | MarketplaceService | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor-artisan/rentals/{id}/request-early-return | MarketplaceService | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor-artisan/rentals/{id}/reserve | MarketplaceService | [rentalAction](../../../services/vendor-artisan-service/internal/usecases/rentals.go) | 200 | Required |
| POST /vendor-artisan/resident-visits/{id} | MarketplaceService | [residentVisits](../../../services/vendor-artisan-service/internal/usecases/resident_visits.go) | 200 | Required |
| POST /vendor-artisan/restriction-notices/{id} | MarketplaceService | [restrictionRecipients](../../../services/vendor-artisan-service/internal/usecases/restriction_notice.go) | 200 | Required |
| POST /vendor-artisan/reviews | MarketplaceService | [submitFeedback](../../../services/vendor-artisan-service/internal/usecases/reviews.go) | 200 | Required |
| POST /vendor-artisan/reviews/{id}/challenge | MarketplaceService | [feedbackReply](../../../services/vendor-artisan-service/internal/usecases/reviews.go) | 200 | Required |
| POST /vendor-artisan/risk/report | MarketplaceService | [submitFeedback](../../../services/vendor-artisan-service/internal/usecases/reviews.go) | 200 | Required |
| POST /vendor-artisan/service-warranties/{id}/actions | MarketplaceService | [buyerWarranty](../../../services/vendor-artisan-service/internal/usecases/service_warranties.go) | 200 | Required |
| POST /vendor-artisan/taxonomy/commands | AdminService | [applyPublication](../../../services/vendor-artisan-service/internal/usecases/publication.go) | 200 | Required |
| POST /vendor-artisan/taxonomy/validate | AdminService | [checkPublication](../../../services/vendor-artisan-service/internal/usecases/publication.go) | 200 | Required |

## Event schemas

Use the schema links to inspect each version. The outbox persists a stable event ID. The consumer must acknowledge a duplicate without repeating its side effects.

- [artisan.account.registered.v1](../../../contracts/events/artisans/artisan.account.registered.v1.schema.json)
- [artisan.account.security_changed.v1](../../../contracts/events/artisans/artisan.account.security_changed.v1.schema.json)
- [artisan.asset.serviced.v1](../../../contracts/events/artisans/artisan.asset.serviced.v1.schema.json)
- [artisan.attendance.recorded.v1](../../../contracts/events/artisans/artisan.attendance.recorded.v1.schema.json)
- [artisan.bid.changed.v1](../../../contracts/events/artisans/artisan.bid.changed.v1.schema.json)
- [artisan.booking.changed.v1](../../../contracts/events/artisans/artisan.booking.changed.v1.schema.json)
- [artisan.category.eligibility_changed.v1](../../../contracts/events/artisans/artisan.category.eligibility_changed.v1.schema.json)
- [artisan.claim.changed.v1](../../../contracts/events/artisans/artisan.claim.changed.v1.schema.json)
- [artisan.combined_checkout.changed.v1](../../../contracts/events/artisans/artisan.combined_checkout.changed.v1.schema.json)
- [artisan.command.committed.v1](../../../contracts/events/artisans/artisan.command.committed.v1.schema.json)
- [artisan.commerce_hold.updated.v1](../../../contracts/events/artisans/artisan.commerce_hold.updated.v1.schema.json)
- [artisan.commerce_quote.updated.v1](../../../contracts/events/artisans/artisan.commerce_quote.updated.v1.schema.json)
- [artisan.communication.changed.v1](../../../contracts/events/artisans/artisan.communication.changed.v1.schema.json)
- [artisan.complaint.filed.v1](../../../contracts/events/artisans/artisan.complaint.filed.v1.schema.json)
- [artisan.component.changed.v1](../../../contracts/events/artisans/artisan.component.changed.v1.schema.json)
- [artisan.consent.revoked.v1](../../../contracts/events/artisans/artisan.consent.revoked.v1.schema.json)
- [artisan.contract.changed.v1](../../../contracts/events/artisans/artisan.contract.changed.v1.schema.json)
- [artisan.credential.updated.v1](../../../contracts/events/artisans/artisan.credential.updated.v1.schema.json)
- [artisan.crew.changed.v1](../../../contracts/events/artisans/artisan.crew.changed.v1.schema.json)
- [artisan.custom_order.changed.v1](../../../contracts/events/artisans/artisan.custom_order.changed.v1.schema.json)
- [artisan.customer_preference.changed.v1](../../../contracts/events/artisans/artisan.customer_preference.changed.v1.schema.json)
- [artisan.emergency.availability.v1](../../../contracts/events/artisans/artisan.emergency.availability.v1.schema.json)
- [artisan.emergency.changed.v1](../../../contracts/events/artisans/artisan.emergency.changed.v1.schema.json)
- [artisan.emergency_cap.raised.v1](../../../contracts/events/artisans/artisan.emergency_cap.raised.v1.schema.json)
- [artisan.equipment.condition_changed.v1](../../../contracts/events/artisans/artisan.equipment.condition_changed.v1.schema.json)
- [artisan.field.changed.v1](../../../contracts/events/artisans/artisan.field.changed.v1.schema.json)
- [artisan.fraud.flagged.v1](../../../contracts/events/artisans/artisan.fraud.flagged.v1.schema.json)
- [artisan.incident.reported.v1](../../../contracts/events/artisans/artisan.incident.reported.v1.schema.json)
- [artisan.insurance.changed.v1](../../../contracts/events/artisans/artisan.insurance.changed.v1.schema.json)
- [artisan.inventory.changed.v1](../../../contracts/events/artisans/artisan.inventory.changed.v1.schema.json)
- [artisan.inventory.valued.v1](../../../contracts/events/artisans/artisan.inventory.valued.v1.schema.json)
- [artisan.invitation.changed.v1](../../../contracts/events/artisans/artisan.invitation.changed.v1.schema.json)
- [artisan.invoice.issued.v1](../../../contracts/events/artisans/artisan.invoice.issued.v1.schema.json)
- [artisan.job.event_recorded.v1](../../../contracts/events/artisans/artisan.job.event_recorded.v1.schema.json)
- [artisan.job_request.changed.v1](../../../contracts/events/artisans/artisan.job_request.changed.v1.schema.json)
- [artisan.managed_supply.changed.v1](../../../contracts/events/artisans/artisan.managed_supply.changed.v1.schema.json)
- [artisan.membership.changed.v1](../../../contracts/events/artisans/artisan.membership.changed.v1.schema.json)
- [artisan.metric_projection.updated.v1](../../../contracts/events/artisans/artisan.metric_projection.updated.v1.schema.json)
- [artisan.obligation.changed.v1](../../../contracts/events/artisans/artisan.obligation.changed.v1.schema.json)
- [artisan.occurrence.alert.v1](../../../contracts/events/artisans/artisan.occurrence.alert.v1.schema.json)
- [artisan.onboarding.started.v1](../../../contracts/events/artisans/artisan.onboarding.started.v1.schema.json)
- [artisan.onboarding.submitted.v1](../../../contracts/events/artisans/artisan.onboarding.submitted.v1.schema.json)
- [artisan.order_line.changed.v1](../../../contracts/events/artisans/artisan.order_line.changed.v1.schema.json)
- [artisan.package.published.v1](../../../contracts/events/artisans/artisan.package.published.v1.schema.json)
- [artisan.placement.changed.v1](../../../contracts/events/artisans/artisan.placement.changed.v1.schema.json)
- [artisan.pos.receipt_changed.v1](../../../contracts/events/artisans/artisan.pos.receipt_changed.v1.schema.json)
- [artisan.pos.shift_reconciled.v1](../../../contracts/events/artisans/artisan.pos.shift_reconciled.v1.schema.json)
- [artisan.price_book.changed.v1](../../../contracts/events/artisans/artisan.price_book.changed.v1.schema.json)
- [artisan.privacy.changed.v1](../../../contracts/events/artisans/artisan.privacy.changed.v1.schema.json)
- [artisan.product.changed.v1](../../../contracts/events/artisans/artisan.product.changed.v1.schema.json)
- [artisan.product_claim.changed.v1](../../../contracts/events/artisans/artisan.product_claim.changed.v1.schema.json)
- [artisan.product_recall.changed.v1](../../../contracts/events/artisans/artisan.product_recall.changed.v1.schema.json)
- [artisan.product_warranty.changed.v1](../../../contracts/events/artisans/artisan.product_warranty.changed.v1.schema.json)
- [artisan.production.completed.v1](../../../contracts/events/artisans/artisan.production.completed.v1.schema.json)
- [artisan.production.started.v1](../../../contracts/events/artisans/artisan.production.started.v1.schema.json)
- [artisan.project_supply.changed.v1](../../../contracts/events/artisans/artisan.project_supply.changed.v1.schema.json)
- [artisan.promotion.changed.v1](../../../contracts/events/artisans/artisan.promotion.changed.v1.schema.json)
- [artisan.purchase_order.changed.v1](../../../contracts/events/artisans/artisan.purchase_order.changed.v1.schema.json)
- [artisan.quality.rejected.v1](../../../contracts/events/artisans/artisan.quality.rejected.v1.schema.json)
- [artisan.quote.submitted.v1](../../../contracts/events/artisans/artisan.quote.submitted.v1.schema.json)
- [artisan.quote.updated.v1](../../../contracts/events/artisans/artisan.quote.updated.v1.schema.json)
- [artisan.relationship.changed.v1](../../../contracts/events/artisans/artisan.relationship.changed.v1.schema.json)
- [artisan.remediation.changed.v1](../../../contracts/events/artisans/artisan.remediation.changed.v1.schema.json)
- [artisan.rental.state_changed.v1](../../../contracts/events/artisans/artisan.rental.state_changed.v1.schema.json)
- [artisan.report.ready.v1](../../../contracts/events/artisans/artisan.report.ready.v1.schema.json)
- [artisan.reservation.expired.v1](../../../contracts/events/artisans/artisan.reservation.expired.v1.schema.json)
- [artisan.restriction.changed.v1](../../../contracts/events/artisans/artisan.restriction.changed.v1.schema.json)
- [artisan.return.changed.v1](../../../contracts/events/artisans/artisan.return.changed.v1.schema.json)
- [artisan.return.overdue.v1](../../../contracts/events/artisans/artisan.return.overdue.v1.schema.json)
- [artisan.review.moderated.v1](../../../contracts/events/artisans/artisan.review.moderated.v1.schema.json)
- [artisan.review.submitted.v1](../../../contracts/events/artisans/artisan.review.submitted.v1.schema.json)
- [artisan.rfq.changed.v1](../../../contracts/events/artisans/artisan.rfq.changed.v1.schema.json)
- [artisan.role.application_submitted.v1](../../../contracts/events/artisans/artisan.role.application_submitted.v1.schema.json)
- [artisan.role.state_changed.v1](../../../contracts/events/artisans/artisan.role.state_changed.v1.schema.json)
- [artisan.seller_order.updated.v1](../../../contracts/events/artisans/artisan.seller_order.updated.v1.schema.json)
- [artisan.service.published.v1](../../../contracts/events/artisans/artisan.service.published.v1.schema.json)
- [artisan.service.withdrawn.v1](../../../contracts/events/artisans/artisan.service.withdrawn.v1.schema.json)
- [artisan.service_quote.locked.v1](../../../contracts/events/artisans/artisan.service_quote.locked.v1.schema.json)
- [artisan.service_warranty.changed.v1](../../../contracts/events/artisans/artisan.service_warranty.changed.v1.schema.json)
- [artisan.session.revoked.v1](../../../contracts/events/artisans/artisan.session.revoked.v1.schema.json)
- [artisan.shipment.changed.v1](../../../contracts/events/artisans/artisan.shipment.changed.v1.schema.json)
- [artisan.slot.changed.v1](../../../contracts/events/artisans/artisan.slot.changed.v1.schema.json)
- [artisan.storefront.changed.v1](../../../contracts/events/artisans/artisan.storefront.changed.v1.schema.json)
- [artisan.supplier.changed.v1](../../../contracts/events/artisans/artisan.supplier.changed.v1.schema.json)
- [artisan.supply_agreement.changed.v1](../../../contracts/events/artisans/artisan.supply_agreement.changed.v1.schema.json)
- [artisan.supply_phase.overdue.v1](../../../contracts/events/artisans/artisan.supply_phase.overdue.v1.schema.json)
- [artisan.taxonomy.applied.v1](../../../contracts/events/artisans/artisan.taxonomy.applied.v1.schema.json)
- [artisan.taxonomy.effective.v1](../../../contracts/events/artisans/artisan.taxonomy.effective.v1.schema.json)
- [artisan.timesheet.changed.v1](../../../contracts/events/artisans/artisan.timesheet.changed.v1.schema.json)
- [artisan.transport.changed.v1](../../../contracts/events/artisans/artisan.transport.changed.v1.schema.json)
- [artisan.variation.changed.v1](../../../contracts/events/artisans/artisan.variation.changed.v1.schema.json)
- [artisan.visit.changed.v1](../../../contracts/events/artisans/artisan.visit.changed.v1.schema.json)
- [artisan.warehouse.transfer_changed.v1](../../../contracts/events/artisans/artisan.warehouse.transfer_changed.v1.schema.json)
- [artisan.work_request.updated.v1](../../../contracts/events/artisans/artisan.work_request.updated.v1.schema.json)
- [artisan.workforce.changed.v1](../../../contracts/events/artisans/artisan.workforce.changed.v1.schema.json)
- [artisan.workforce_alert.changed.v1](../../../contracts/events/artisans/artisan.workforce_alert.changed.v1.schema.json)
- [artisan.workmanship.changed.v1](../../../contracts/events/artisans/artisan.workmanship.changed.v1.schema.json)
- [artisan.workmanship_claim.changed.v1](../../../contracts/events/artisans/artisan.workmanship_claim.changed.v1.schema.json)

## Worker

The shared worker takes the sweep lease every 15 seconds. The linked functions own the selection limits, deadline tests, retry and reconciliation rules. The outbox and JetStream consumers run separately. Follow the [recovery instructions](../vendor-artisan-staging.md) before any replay.

### Durable subscriptions

- artisan-service-allocation-created
- artisan-service-allocation-released
- artisan-service-business-work
- artisan-service-case-decided
- artisan-service-case-opened
- artisan-service-financial-policy
- artisan-service-financial-reversed
- artisan-service-media
- artisan-service-owner-work
- artisan-service-payment-collected
- artisan-service-payout-confirmed
- artisan-service-payout-failed
- artisan-service-payout-initiated
- artisan-service-payout-resolution-required
- artisan-service-refund-reserved
- artisan-service-refund-state-changed
- artisan-service-verification
- artisan-service-wallet-spent

### Sweep operations

The Admin worker-observations endpoint reports each operation's attempts, failures, consecutive failures, last success, last failure and most recent duration in milliseconds. A successful attempt can leave a case waiting for its own retry. Check the source workflow before issuing any replay. A missing observation means the operation has no completed cycle on record.

- [activatePolicies](../../../services/vendor-artisan-service/internal/usecases/category_requests.go)
- [buildReports](../../../services/vendor-artisan-service/internal/usecases/reporting_worker.go)
- [buildStatements](../../../services/vendor-artisan-service/internal/usecases/invoice_exports.go)
- [checkRequestAlerts](../../../services/vendor-artisan-service/internal/usecases/request_alerts.go)
- [contractAlerts](../../../services/vendor-artisan-service/internal/usecases/contracts.go)
- [expireBookings](../../../services/vendor-artisan-service/internal/usecases/service_bookings.go)
- [expireCommitments](../../../services/vendor-artisan-service/internal/usecases/commitments.go)
- [expireContacts](../../../services/vendor-artisan-service/internal/usecases/crm_retention.go)
- [expireEntryDirections](../../../services/vendor-artisan-service/internal/usecases/job_access.go)
- [expireField](../../../services/vendor-artisan-service/internal/usecases/field_sync.go)
- [expireGrants](../../../services/vendor-artisan-service/internal/usecases/expiry.go)
- [expirePickupProofs](../../../services/vendor-artisan-service/internal/usecases/manifest.go)
- [expireProcurement](../../../services/vendor-artisan-service/internal/usecases/procurement_orders.go)
- [expireProductWarranties](../../../services/vendor-artisan-service/internal/usecases/product_warranties.go)
- [expireRequests](../../../services/vendor-artisan-service/internal/usecases/job_requests.go)
- [expireServiceSlots](../../../services/vendor-artisan-service/internal/usecases/slot_expiry.go)
- [expireStaff](../../../services/vendor-artisan-service/internal/usecases/staff.go)
- [expireStock](../../../services/vendor-artisan-service/internal/usecases/inventory.go)
- [expireUnheldQuotes](../../../services/vendor-artisan-service/internal/usecases/quote_expiry.go)
- [expireWorkmanship](../../../services/vendor-artisan-service/internal/usecases/workmanship.go)
- [overdueInvoices](../../../services/vendor-artisan-service/internal/usecases/invoice_reports.go)
- [overdueReturns](../../../services/vendor-artisan-service/internal/usecases/return_followups.go)
- [overdueTransfers](../../../services/vendor-artisan-service/internal/usecases/transfer_alerts.go)
- [reconcileSales](../../../services/vendor-artisan-service/internal/usecases/goods_payment.go)
- [refreshReports](../../../services/vendor-artisan-service/internal/usecases/reporting_worker.go)
- [sendProviderEmailCodes](../../../services/vendor-artisan-service/internal/usecases/email_access.go)
- [sendRequestAlerts](../../../services/vendor-artisan-service/internal/usecases/request_alerts.go)
- [sendStaffInvitations](../../../services/vendor-artisan-service/internal/usecases/staff_alerts.go)
- [sweep](../../../services/vendor-artisan-service/internal/usecases/artisan.go)
- [sweepAssetServices](../../../services/vendor-artisan-service/internal/usecases/asset_service.go)
- [sweepClaims](../../../services/vendor-artisan-service/internal/usecases/insurance_claims.go)
- [sweepCommunications](../../../services/vendor-artisan-service/internal/usecases/communications_worker.go)
- [sweepCover](../../../services/vendor-artisan-service/internal/usecases/insurance_checks.go)
- [sweepFeedback](../../../services/vendor-artisan-service/internal/usecases/reviews_moderation.go)
- [sweepMailboxReviews](../../../services/vendor-artisan-service/internal/usecases/mailbox_reviews.go)
- [sweepManufacturing](../../../services/vendor-artisan-service/internal/usecases/manufacturing_stock.go)
- [sweepNotices](../../../services/vendor-artisan-service/internal/usecases/activity_notices.go)
- [sweepOrderDisputes](../../../services/vendor-artisan-service/internal/usecases/order_dispute_review.go)
- [sweepPrivacy](../../../services/vendor-artisan-service/internal/usecases/privacy_sweep.go)
- [sweepProofAppeals](../../../services/vendor-artisan-service/internal/usecases/proof_appeals.go)
- [sweepRemediations](../../../services/vendor-artisan-service/internal/usecases/review_remediation_worker.go)
- [sweepRentals](../../../services/vendor-artisan-service/internal/usecases/rental_sweep.go)
- [sweepServiceWarranties](../../../services/vendor-artisan-service/internal/usecases/service_warranty_claims.go)
- [sweepTransport](../../../services/vendor-artisan-service/internal/usecases/carrier.go)
- [sweepWorkforce](../../../services/vendor-artisan-service/internal/usecases/workforce_alerts.go)
- [syncBookingPayments](../../../services/vendor-artisan-service/internal/usecases/booking_payment_sync.go)
- [syncCrewPayments](../../../services/vendor-artisan-service/internal/usecases/crew_reconciliation.go)
- [syncFreight](../../../services/vendor-artisan-service/internal/usecases/delivery_reconciliation.go)
- [syncGoodsRefunds](../../../services/vendor-artisan-service/internal/usecases/refund_requests.go)
- [syncManufacturing](../../../services/vendor-artisan-service/internal/usecases/manufacturing_payment.go)
- [syncPOS](../../../services/vendor-artisan-service/internal/usecases/pos_settlement.go)
- [syncPaymentOutcomes](../../../services/vendor-artisan-service/internal/usecases/payment_outcomes.go)
- [syncRecallEvidence](../../../services/vendor-artisan-service/internal/usecases/recall_evidence.go)
- [syncRecalls](../../../services/vendor-artisan-service/internal/usecases/product_recalls.go)
- [syncStockAlerts](../../../services/vendor-artisan-service/internal/usecases/stock_alerts.go)
