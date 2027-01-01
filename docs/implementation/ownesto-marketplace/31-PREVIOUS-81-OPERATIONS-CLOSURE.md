<!-- Written by scripts/closure/marketplace_documents.py. Do not edit by hand. -->

# The 81 operations without a recorded success

At `2ae375c6` 81 of 543 operations had no recorded success: 14 had only been refused and 67 had never been called in a test through Marketplace. This is what the tests of the recorded run saw of each, through the real gateway and the real services. A refusal is never counted as success.

- 74 verified by the real internal services
- 7 verified with a labelled double of an outside provider

What was wrong behind some of them is in [32](32-BACKEND-CORRECTIONS.md).

| Operation under `/api/v1/marketplace` | Before | Statuses seen now | Succeeds in | Double | Now |
| --- | --- | --- | --- | --- | --- |
| `POST /account-links/{id}/report` | only refused | 200 | `TestAccountLinksAcrossServices` | — | verified by the real internal services |
| `POST /account-links/{id}/restore` | never called | 200 409 | `TestAccountLinksAcrossServices` | — | verified by the real internal services |
| `POST /auth/logout` | never called | 204 | `TestCustomerDailyLifeRealProcess` | — | verified by the real internal services |
| `POST /auth/refresh` | only refused | 200 401 | `TestCustomerDailyLifeRealProcess` | — | verified by the real internal services |
| `GET /catalogue/products/{id}/related` | only refused | 200 404 503 | `TestVendorAftercareRealProcess` | — | verified by the real internal services |
| `GET /combined/transactions/{id}` | only refused | 200 404 503 | `TestCombinedCheckoutRealProcess` | — | verified by the real internal services |
| `POST /commerce-checkouts/{id}/hold` | only refused | 200 404 409 | `TestCombinedCheckoutRealProcess`, `TestVendorAftercareRealProcess` | — | verified by the real internal services |
| `GET /commerce-checkouts/{id}/pickup` | only refused | 200 404 409 | `TestVendorArtisanPublicRouteCompatibility` | — | verified by the real internal services |
| `POST /commerce-checkouts/{id}/prepare-payment` | never called | 200 404 409 | `TestVendorArtisanPublicRouteCompatibility` | payment provider | verified with a labelled double of an outside provider |
| `POST /commerce-checkouts/{id}/quote` | never called | 200 | `TestCombinedCheckoutRealProcess`, `TestVendorAftercareRealProcess` | — | verified by the real internal services |
| `GET /commerce-checkouts/{id}/receipt` | only refused | 200 404 | `TestCombinedCheckoutRealProcess`, `TestVendorArtisanPublicRouteCompatibility` | payment provider | verified with a labelled double of an outside provider |
| `POST /commerce-checkouts/{id}/replacements` | never called | 200 404 409 | `TestCombinedCheckoutRealProcess`, `TestVendorArtisanPublicRouteCompatibility` | — | verified by the real internal services |
| `POST /communications/contexts/{id}/consent` | never called | 202 404 409 503 | `TestVendorAftercareRealProcess` | — | verified by the real internal services |
| `POST /custom-orders` | never called | 201 | `TestVendorArtisanPublicRouteCompatibility` | — | verified by the real internal services |
| `GET /custom-orders/{id}` | only refused | 200 404 503 | `TestVendorArtisanPublicRouteCompatibility` | — | verified by the real internal services |
| `POST /custom-orders/{id}/accept` | never called | 200 409 | `TestVendorArtisanPublicRouteCompatibility` | — | verified by the real internal services |
| `POST /custom-orders/{id}/approve-design` | never called | 200 | `TestVendorArtisanPublicRouteCompatibility` | — | verified by the real internal services |
| `GET /custom-orders/{id}/balance` | only refused | 200 404 503 | `TestVendorArtisanPublicRouteCompatibility` | payment provider | verified with a labelled double of an outside provider |
| `POST /custom-orders/{id}/balance` | never called | 200 409 | `TestVendorArtisanPublicRouteCompatibility` | payment provider | verified with a labelled double of an outside provider |
| `POST /custom-orders/{id}/balance/status` | never called | 200 | `TestVendorArtisanPublicRouteCompatibility` | payment provider | verified with a labelled double of an outside provider |
| `POST /custom-orders/{id}/cancel` | never called | 200 404 409 | `TestVendorArtisanPublicRouteCompatibility` | — | verified by the real internal services |
| `POST /custom-orders/{id}/claim` | never called | 200 404 409 | `TestVendorArtisanPublicRouteCompatibility` | — | verified by the real internal services |
| `POST /custom-orders/{id}/defects` | never called | 200 404 409 | `TestVendorArtisanPublicRouteCompatibility` | — | verified by the real internal services |
| `POST /custom-orders/{id}/dispute` | never called | 200 404 409 | `TestVendorArtisanPublicRouteCompatibility` | — | verified by the real internal services |
| `POST /custom-orders/{id}/inspect` | never called | 200 | `TestVendorArtisanPublicRouteCompatibility` | — | verified by the real internal services |
| `POST /custom-orders/{id}/installation` | never called | 200 409 | `TestVendorArtisanPublicRouteCompatibility` | — | verified by the real internal services |
| `POST /custom-orders/{id}/receive` | never called | 200 409 | `TestVendorArtisanPublicRouteCompatibility` | — | verified by the real internal services |
| `POST /custom-orders/{id}/resolve` | never called | 200 404 409 | `TestVendorArtisanPublicRouteCompatibility` | — | verified by the real internal services |
| `POST /custom-orders/{id}/return` | never called | 200 404 409 | `TestVendorArtisanPublicRouteCompatibility` | — | verified by the real internal services |
| `POST /insurance/claims/{id}/record-outcome` | only refused | 202 400 404 | `TestVendorHireRecoveryRealProcess`, `TestVendorRentalAndVerifiedReviewRealProcess` | insurance partner | verified with a labelled double of an outside provider |
| `POST /link-requests/{id}/cancel` | never called | 200 | `TestAccountLinksAcrossServices` | — | verified by the real internal services |
| `POST /link-requests/{id}/report` | never called | 200 | `TestAccountLinksAcrossServices` | — | verified by the real internal services |
| `POST /product-warranties/{id}/handover` | never called | 200 404 | `TestVendorAftercareRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/approvals/{id}/decide` | never called | 200 404 409 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/bids/{id}/score` | never called | 200 404 409 | `TestProfessionalClientTenderRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/bookings/{id}/answer` | never called | 200 404 409 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/charges/{id}/dispute` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/complaints/{id}/appeal` | never called | 200 404 409 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/complaints/{id}/settle` | never called | 200 404 409 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/conversations` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/conversations/{id}/consent` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/conversations/{id}/leave` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/escalations/{id}/acknowledge` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/evidence/{id}/download` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/external-payments/{id}/confirm` | never called | 200 404 409 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/mandates/{id}/ai-consent` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/mandates/{id}/changes/{change_id}/answer` | never called | 200 404 409 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/mandates/{id}/complaints` | never called | 200 404 409 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/mandates/{id}/handover` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/mandates/{id}/questions` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/mandates/{id}/questions/{question_id}/answer` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/mandates/{id}/review` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/mandates/{id}/review/object` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/mandates/{id}/review/withdraw` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/mandates/{id}/terminate` | never called | 200 404 409 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `GET /professional-services/client/my-data/{section}` | only refused | 200 400 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/passport-consents/{id}` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/portfolio-requests/{id}/answer` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/quotes/{id}/decline` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/reports/{id}/files/{evidence_id}/download` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/reports/{id}/query` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/requests/{id}/conflict/waive` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/requests/{id}/messages` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/requests/{id}/withdraw` | never called | 200 404 | `TestProfessionalClientMattersRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/tenders/{id}/award` | never called | 200 403 | `TestProfessionalClientTenderRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/tenders/{id}/cancel` | never called | 200 404 | `TestProfessionalClientTenderRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/tenders/{id}/open` | never called | 200 404 409 | `TestProfessionalClientTenderRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/tenders/{id}/prices` | never called | 200 404 409 | `TestProfessionalClientTenderRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/tenders/{id}/publish` | never called | 200 404 | `TestProfessionalClientTenderRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/tenders/{id}/repeat` | never called | 200 404 409 | `TestProfessionalClientTenderRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/tenders/{id}/reply` | never called | 200 404 | `TestProfessionalClientTenderRealProcess` | — | verified by the real internal services |
| `POST /professional-services/client/tenders/{id}/terms` | only refused | 200 404 422 | `TestProfessionalClientTenderRealProcess` | — | verified by the real internal services |
| `GET /projects/{id}/charges/{charge_id}/refunds/{refund_id}` | only refused | 200 400 404 | `TestCustomerConstructionRealProcess` | payment provider | verified with a labelled double of an outside provider |
| `POST /rentals/{id}/breakdown` | never called | 200 404 409 | `TestVendorHireRecoveryRealProcess` | — | verified by the real internal services |
| `POST /rentals/{id}/receive` | never called | 200 404 409 | `TestVendorHireRecoveryRealProcess` | — | verified by the real internal services |
| `POST /rentals/{id}/reserve` | only refused | 200 404 409 | `TestVendorHireRecoveryRealProcess` | — | verified by the real internal services |
| `POST /reviews/{id}/challenge` | never called | 202 404 409 | `TestVendorRentalAndVerifiedReviewRealProcess` | — | verified by the real internal services |
| `POST /service-bookings/{id}/visit/decline-change` | never called | 200 404 | `TestVendorEmergencyAndRecurringRealProcess` | — | verified by the real internal services |
| `POST /service-bookings/{id}/visit/decline-return` | never called | 200 404 | `TestVendorEmergencyAndRecurringRealProcess` | — | verified by the real internal services |
| `POST /service-bookings/{id}/visit/revoke` | never called | 200 404 | `TestVendorEmergencyAndRecurringRealProcess` | — | verified by the real internal services |
| `POST /service-requests/{id}/cancel` | never called | 200 404 | `TestVendorEmergencyAndRecurringRealProcess` | — | verified by the real internal services |
