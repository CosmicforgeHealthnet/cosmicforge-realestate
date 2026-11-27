# Business Operations — Section 27 competitive acceptance (sourced)

Spec: `docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md` §27 and Appendix A.
Competitor sources were read on **2026-11-13**. All are public pages listed in the source register at the end.

## How to read the verdicts

There are two separate verdicts per criterion:

* **Repository coverage** says what this repository implements and tests.
  * `PASS_VERIFIED` means real handlers, PostgreSQL integration tests, and process E2E tests where noted.
  * `PASS_INTERNAL / EXTERNAL_ACTIVATION_PENDING` means the internal behaviour is verified, but a third party must still issue access or credentials.
* **Competitive claim** compares against Booking.com and Airbnb host tooling.
  * `OBJECTIVE_COVERAGE` means a documented capability exists in CosmicForge that the cited competitor documentation does not describe, or describes more narrowly. This compares documented features, not quality.
  * `PARITY_OR_BETTER_UNPROVEN` means the comparison depends on outcomes such as forecast accuracy, revenue uplift, guest satisfaction or response time. These were **not measured**, because there is no production data, no A/B test and no access to competitor accounts.
  * `NOT_COMPARABLE` means the competitor does not publish a comparable capability.

No statement here says CosmicForge is *better* than Booking.com or Airbnb in market outcomes. Superiority in revenue, conversion or satisfaction remains **unproven** until live operation produces data.

## Criteria

| # | Criterion (§27) | Repository coverage | Repository evidence | Competitor capability, as documented | Competitive claim |
|---|---|---|---|---|---|
| 1 | Multi-channel inventory and rate sync without external channels becoming source of truth | PASS_INTERNAL / EXTERNAL_ACTIVATION_PENDING (Booking.com and Airbnb adapters stay disabled until partner certification) | Canonical inventory calendar, holds, oversell prevention. Channel sync jobs use deltas, quarantine, readback, ambiguous-commit handling and outage lease recovery. Tests: `TestBusinessCommercialSignedPublicationAmbiguousCommitReadbackAndPause`, `TestBusinessCommercialChannelOutageLeaseRecoveryAndCanonicalRestrictionPause`, `commercial_inventory_test.go`. Real-process E2E flow 1 (publication to Marketplace discovery). | Booking.com's ARI API lets a provider "set inventory, pricing, and restrictions for a property's rooms on Booking.com" [S1]. It does not state which system is authoritative. Airbnb tells PMS-connected hosts to "resync availability from the software first" on mismatch, and warns that "a rule in the software can open or block dates without you realizing it" [S10]. | OBJECTIVE_COVERAGE for canonical authority with readback and quarantine (documented here; not described in [S1]/[S10]). Live multi-OTA sync is **unproven**: no OTA connection is active. |
| 2 | CosmicForge Marketplace as a first-party direct channel | PASS_VERIFIED (real processes) | Marketplace has its own DB (4 migrations) and is never an inventory, reservation or payment authority. Discovery reads published supply. Quotes, holds and reservations go through Business internal endpoints. Payment goes through the Payment Service (gateway intent read plus signed provider webhook). Business auto-confirms on VERIFIED collection. Verified reviews require Business-confirmed completed stays. Process E2E flows 1–3 in `TestCrossServiceCertificationFlows`. | Booking.com and Airbnb are themselves the marketplace; their partner APIs give a provider no first-party channel of its own [S1][S8]. | NOT_COMPARABLE (different business model). Coverage is verified. Commercial performance of the channel is **unproven**. |
| 3 | Pricing/RMS explainability and enterprise control vs Airbnb/Booking insights | PASS_VERIFIED | Forecasts and recommendations carry provenance (inputs, model version, drivers). Approval is required above bounds. Autopilot is bounded with rollback. Unknown channel outcomes never count as success. Tests: `rms_*_test.go`, `TestBusinessJourneyRMSBookingDataToAutopilotChannelAndMonitoring`, `TestBusinessJourneyRMSUnknownChannelOutcomeNeverSucceeds`. | Airbnb dynamic pricing uses "hundreds of factors across local demand, listing details, and seasonality". It shows "how competitive your prices are and why we recommend the prices we do", with optional min/max limits and a preview before applying [S5]. AI earnings insights "analyze local data to highlight what's impacting your earnings" [S7]. Booking.com Market Insights provides demand, booking window, booker, pace and sales-statistics reports; the reports do not include rate recommendations [S2]. | OBJECTIVE_COVERAGE for enterprise controls: maker-checker approval, bounded autopilot and rollback are not described in [S5]/[S7]. Explainability parity or superiority and forecast accuracy are **PARITY_OR_BETTER_UNPROVEN** (no accuracy benchmark). |
| 4 | Hotel/short-let operations beyond OTA dashboards (front desk, folio, housekeeping, maintenance, smart access, night audit) | PASS_VERIFIED. Smart-lock hardware activation is external. | PMS front desk, folios, cashier, night audit, groups, access credentials, offline operation. Annex D checklists, lost & found, linen. Tests: `journey_pms_test.go`, `pms_*_test.go`, `TestAnnexDHospitalityChecklistsLostFoundLinenSettingsServicesExperiments`. Process E2E flow 4 (maintenance → Artisan → Business verification). | Airbnb reservations offer actions, private co-host notes, alerts (e.g. a disconnected smart lock), cancellation cutoffs and an earnings breakdown [S9]. Airbnb smart locks support one compatible lock per listing (Schlage, August, Yale; US/Canada) with automatic time-limited codes [S11]. Professional tools add multi-calendar, rule-sets, fees, tasks and insights [S12]. | OBJECTIVE_COVERAGE: folio, cashier and night audit are not described in [S9]/[S11]/[S12]. Operational efficiency versus competitor tooling is **unproven**. |
| 5 | Enterprise RBAC/approvals exceed co-host/team permissions | PASS_VERIFIED | Scoped grants, MFA step-up, independent approvals bound to an operation digest (version and amount), separation of duties, delegation expiry. Tests: `approvals_http_test.go`, `security_concurrency_test.go`. Process E2E flow 5 (manager mandate → delegated action → revocation) and flow 7 (Admin maker-checker with MFA). | Airbnb co-hosts have three levels: "Full access", "Calendar and messaging access" and "Calendar access". Full-access co-hosts can invite or remove co-hosts "without the listing owner's approval" [S4]. The article does not mention MFA, amount limits or audit [S4]. | OBJECTIVE_COVERAGE: granular scopes, amount-bound maker-checker approval and step-up MFA versus three fixed levels as documented in [S4]. |
| 6 | Messaging automation/AI/action suggestions with CF Meet as native human communication authority | PASS_INTERNAL / EXTERNAL_ACTIVATION_PENDING | Inbox AI grounding, injection defence, action cards, approved auto-reply (`TestBusinessInboxAIGroundingInjectionActionCardsAndApprovedAutoReply`). CF Meet authority (`TestBusinessInboxCFMeetAuthorityPendingThenEstablishedWithoutMessageStorage`). **New:** an authenticated client for the published CF Meet Messaging contract v1.16.0 (`internal/integrations/cfmeet/client.go`). Requests are validated against the pinned schema in `contracts/external/cf-meet/messaging-v1.subset.json` (`TestClientSpeaksPinnedCFMeetMessagingContract`; this is a contract double, not process E2E). The client is configuration-gated by a Platform Access credential and fails closed. | Airbnb messages offer AI auto-replies, suggested actions with "interactive card[s]", and priority messages [S6]. Booking.com's Messaging API covers conversations, attachments and structured self-service requests; the page does not mention AI [S3]. | Comparable feature set (AI replies and action cards exist on both). Parity or superiority in reply quality is **PARITY_OR_BETTER_UNPROVEN**. CF Meet live activation is **pending** (needs a credential and principals; see the CF Meet section). |
| 7 | Review/reputation and service recovery as first-class workflows | PASS_VERIFIED | Verified intake, deduplication, history, quality loop, response policy with approval and ambiguous readback, disputes. Tests: `TestBusinessReviewsVerifiedIntakeDedupHistoryQualityLoopAndMetrics`, `TestBusinessReviewResponsesPolicyApprovalAmbiguousReadbackAndDisputes`, `TestJourneyJ12ExternalReviewImportDedupAndTombstone`. Process E2E flow 3 (completed stay → verified Marketplace review → Business reputation) and flow 7 (dispute → Admin decision). | Booking.com's Guest Review API lets a partner "retrieve a property's reviews, render them in your interface, and let the property reply". It is "for internal use only" [S13]. | OBJECTIVE_COVERAGE: service-recovery workflow, approval-gated responses and dispute escalation are not described in [S13]. Reputation outcomes are **unproven**. |
| 8 | Channel profitability and settlement visibility exposing true net revenue by source | PASS_INTERNAL / EXTERNAL_ACTIVATION_PENDING (OTA remittance feeds) | `commercial_profitability_test.go`; channel remittance reconciliation and close-blocking (`TestBusinessFinanceChannelRemittanceReconciliationAndCloseBlocking`). Marketplace collections are settled by the Payment Service and read back (flow 2). | Booking.com's Payments API "exposes reservation-level payout data that can be used for reconciliation", including VCC information [S14]. Airbnb shows an itemised breakdown of what guests pay, service fees, taxes and payout [S9]. Neither source describes cross-channel net-revenue attribution. | OBJECTIVE_COVERAGE for cross-channel net attribution as documented. Accuracy against real OTA remittances is **unproven**: no live remittance feed. |
| 9 | Land, commercial, development/off-plan native, not bolted-on accommodation | PASS_VERIFIED | Annex D.9–D.13 lifecycles with Payment-readback settlement and professional certification gates: `TestAnnexDResidentialRentalLifecycleFromOfferToDepositRelease`, `TestAnnexDCommercialLOITermsLeaseServiceChargeLifecycle`, `TestAnnexDLandTitleAllocationDueDiligenceAndClosingMilestones`, `TestAnnexDSaleOfferUnitHoldConditionsPaymentMilestonesClosing`, `TestAnnexDOffPlanProgressCertificationVariationAndConservation`. Process E2E flow 6 (professional certification → Business milestone). | Booking.com connectivity [S1] and Airbnb host tools [S7][S12] cover accommodation only. | NOT_COMPARABLE: competitors publish no equivalent. Coverage is verified. |
| 10 | Every public endpoint handed off through Postman and backed by OpenAPI | PASS_VERIFIED | Business: 1006 handlers = 1006 OpenAPI operations = 1006 Postman requests (including the 2 partner API routes) (`generate_business_operations.py --check --validate`, `TestBusinessRegisteredRoutesMatchOpenAPIAndOfficialPostman`); Annex E 213/213. Domain services: 89 routes and 17 event schemas (`generate_domain_services.py --check`, also run in the Contracts workflow). | Booking.com publishes OpenAPI for connectivity APIs [S1][S2][S3]. | NOT_COMPARABLE (internal handoff criterion). Coverage is verified. |

## CF Meet (criterion 6) — inspection result

* **Repository inspected:** `CosmicforgeHealthnet/cfmeet` at commit `b9dc15be072107b79bac8c49ca6b4b9ed65d12ca`. Its public Messaging contract (`packages/contracts/bundled/public/messaging/v1.openapi.json`, version 1.16.0, server `https://api.cfmeet.com`) defines the operations Business needs:
  * `POST /v1/conversations` with `Idempotency-Key` and `CF-Acting-Principal`, and an opaque `ContextRef {namespace, reference}`;
  * `GET /v1/conversations/{id}`;
  * `POST` and `DELETE /v1/conversations/{id}/members`;
  * authentication by a `customerCredential` bearer verified by Platform Access.
* **Connected:**
  * Business now speaks this contract (`cfmeet.Client`). It is wired in the API and worker when `CFMEET_API_BASE_URL`, `CFMEET_API_CREDENTIAL` and `CFMEET_ACTING_PRINCIPAL_ID` are set.
  * Only the opaque reference `communication-context:<id>` leaves Business. The subject, property, reservation and message bodies stay in Business.
  * Without configuration, the client stays `Unavailable` and contexts remain `PENDING_AUTHORITY`.
* **External activation required** (owned by CF Meet, not this repository):
  1. A Platform Access project, environment and service-account credential with `conversations.create` and `conversations.manage` scopes for Real Estate.
  2. A BOT_OR_SERVICE acting principal.
  3. Principal issuance for Real Estate accounts. CF Meet spec §102/§104: `POST /internal/v1/principals/ensure` is restricted to CF Meet's FIRST_PARTY login authority under CF Meet service auth.

  Until principals exist, participants are returned as `PendingParticipants` and are not admitted.
* **Process E2E:** not run. Running CF Meet means building its Rust services (messaging, platform-access, gateway) and provisioning Platform Access, which is outside this repository. Per the mission rule, the contract double does not count as process E2E.

## Source register (accessed 2026-11-13)

| Id | Source | URL |
|---|---|---|
| S1 | Booking.com Rates & Availability API | https://developers.booking.com/connectivity/docs/ari |
| S2 | Booking.com Market Insights — understanding the reports | https://developers.booking.com/connectivity/docs/market-insights-api/understanding-the-market-insights-api |
| S3 | Booking.com Messaging API — overview | https://developers.booking.com/connectivity/docs/messaging-api/understanding-the-messaging-api |
| S4 | Airbnb Help 1534 — co-host permissions | https://www.airbnb.com/help/article/1534 |
| S5 | Airbnb — Introducing dynamic pricing | https://www.airbnb.com/resources/hosting-homes/a/introducing-dynamic-pricing-777 |
| S6 | Airbnb — Respond faster in the Messages tab | https://www.airbnb.com/resources/hosting-homes/a/respond-faster-in-the-messages-tab-770 |
| S7 | Airbnb — New tools to host smarter | https://www.airbnb.com/resources/hosting-homes/a/new-tools-to-host-smarter-not-harder-776 |
| S8 | Airbnb Software Partners | https://www.airbnb.com/software-partners |
| S9 | Airbnb — Reservations redesigned | https://www.airbnb.com/resources/hosting-homes/a/reservations-redesigned-765 |
| S10 | Airbnb Help 2683 — property management software | https://www.airbnb.com/help/article/2683 |
| S11 | Airbnb Help 3478 — smart locks | https://www.airbnb.com/help/article/3478 |
| S12 | Airbnb Help 2499 — professional hosting tools | https://www.airbnb.com/help/article/2499 |
| S13 | Booking.com Guest Review API | https://developers.booking.com/connectivity/docs/review-api |
| S14 | Booking.com Payments API | https://developers.booking.com/connectivity/docs/payments-api/understanding-the-payments-api |

S8 was cited from Appendix A and not re-read in this pass. All other sources were fetched on the access date above.

## 2026-11-27 reconciliation

The ten criteria were re-checked against the final implementation. No criterion changes
status. Additions that strengthen existing evidence without changing any claim:

* Criterion 1 (multi-channel sync without external source of truth): concurrent
  Marketplace holds for the last unit produce exactly one reservation across real
  processes (`TestCrossServiceTenantIsolationAndConcurrentInventory`).
* Criterion 5 (enterprise RBAC/approvals): cross-tenant and cross-domain rejection is
  now certified through the real gateway; Admin financial policy uses maker-checker with
  step-up MFA (`TestAdminFinancialPolicyAuthoringAcrossServices`).
* Partner platform: outbound signed webhook delivery is implemented and integration-tested;
  live partner endpoints are external activation.

Booking.com and Airbnb remain optional, contract-only channels; first-party Marketplace
readiness does not depend on them. No commercial-performance superiority is claimed.
