# CosmicForge Real Estate — final specification closure matrix

* **Specification:** CosmicForge Business Property Operations Full Backend Implementation Spec v1.0 (Product v6.0): Sections 1–27, BO-1–BO-18, Appendix A/B, Annex D.1–D.42, Annexes E–J.
* **Branch:** `staging`. **Pass start:** `38f03ac`. Final SHA and CI evidence: `REAL_ESTATE_FINAL_INTERNAL_BACKEND_CERTIFICATION.md`.
* **This file supersedes** the status columns of `business-operations-full-spec-requirements-matrix.md`, `business-operations-bo-01-18-final-workstream-status.md` and the verdict sections of `cross-service-backend-final-closure.md` / `business-operations-final-backend-system-closure.md`. Those files keep their historical evidence.

## Legend

**Status** (only these values are used):
`PASS_VERIFIED` · `EQUIVALENT_IMPLEMENTATION_VERIFIED` · `EXTERNAL_ACTIVATION_PENDING` · `LIVE_DEPLOYMENT_PENDING` · `NOT_APPLICABLE_WITH_JUSTIFICATION` · `INTERNAL_BLOCKER_REMAINS`.
A row whose internal implementation is verified but which also needs a live partner/provider shows `PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING`.

**Certification level:** `U` unit · `I` integration (real PostgreSQL, embedded JetStream where events are involved) · `C` contract double for another service · `P` real-process E2E (real service binaries, isolated PostgreSQL per service, NATS JetStream, real API Gateway, `tests/e2e`). Every named test was executed in this pass, locally and/or on Linux CI; see the certification report for runs.

**Owning service:** `BO` = business-operations-service, `IO` individual-owner, `MP` marketplace, `PM` property-manager, `AR` artisan, `PS` professional-services, `AD` admin, `PAY` payment, `VER` verification, `MED` media-document, `NOT` notification, `GW` api-gateway.

Paths are relative to `services/business-operations-service` unless another service is named. "Engine" = the governed ops-domain engine (`internal/http/operational_domains*.go`, generated from `scripts/contracts/business_ops_domains.py`): tenant/scope RBAC, recent MFA, version-bound independent approvals, separation of duties, Idempotency-Key, optimistic versions, immutable `operations_history`, `audit_events`, transactional outbox, and a DB state-guard trigger equal to the API transitions.

## Sections 1–27

| Req | Required functionality | Owner | Implementation | Database | API | Event | Worker | Security | Named test(s) | Level | Status | Remaining dependency |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| S1 | Architecture boundaries: BO is supply authority; never ledger, verification, media store or chat store | BO | `internal/app`, boundary scripts | one DB per service; no foreign tables | — | outbox→JetStream | outbox relay | `check-business-operations-boundaries.sh`, `check-architecture.sh` | Structure + Backend lint jobs; `TestCrossServiceCertificationFlows` | I, P | PASS_VERIFIED | — |
| S2 | Bounded-context package layout, cmd/{api,worker,migrate} | BO | `internal/*` per context | — | — | — | — | architecture import check | Backend lint | U | PASS_VERIFIED | — |
| S3 | Accounts, sessions, MFA, organisation scopes, RBAC, SoD, approvals, break-glass, SSO-ready | BO | `internal/auth`, `organisation`, `workforce`, `approvals` | business_accounts…security_events | `/auth/*`, `/staff`, `/roles`, `/approvals` | `business.staff.updated.v1` | access expiry | MFA, SoD, version-bound approvals | auth/staff/approval suites; `TestCrossServiceTenantIsolationAndConcurrentInventory` (tenant + actor-domain) | I, P | PASS_VERIFIED | KYB provider: EXTERNAL_ACTIVATION_PENDING |
| S4 | Enterprise inventory graph, hierarchy audit, external-id mapping, async bulk import | BO | `internal/portfolio`, `internal/inventory` | portfolios…inventory_edges | `/properties`, `/units`, `/imports` | `property.*.v1` | import worker | scope RBAC | `inventory_graph_test.go`, `hierarchy_test.go`, `TestBusinessImportPreviewResumeDedupeAndSafeRecovery` | I | PASS_VERIFIED | — |
| S5 | Database catalogue | BO | migrations 00001–00041 | 411 tables; 21 proven equivalences; 0 gaps | — | — | — | runtime grants script | `TestBusinessCompleteCatalogueMatchesActualPostgreSQL`; `generate_business_database_catalogue.py --check` | I | PASS_VERIFIED | — |
| S6 | Channel Manager Hub; Marketplace first-party connector first; OTA optional | BO, MP | `commercial_channel_*`, `internal/distribution` | channel_* tables | `/channels/*`, `/channel-conflicts` | `channel.*.v1`, `listing.*` | dispatcher, inbound, reconciliation | signed provider callbacks, replay protection | channel suites; `TestCrossServiceCertificationFlows/1` | I, P | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING | Booking.com, Airbnb partner certification |
| S7 | Inventory, rate plans, restrictions, holds, amount_minor+currency, immutable snapshots | BO | `internal/inventory`, `internal/revenue` | inventory_*, rate_* | `/inventory`, `/rate-plans`, `/rates/bulk-*` | `inventory.changed.v1`, `rate_plan.changed.v1` | hold expiry | approvals on rate activation | commercial suites; concurrent last-unit holds in `TestCrossServiceTenantIsolationAndConcurrentInventory` | I, P | PASS_VERIFIED | — |
| S8 | RMS: forecasts, explainable recommendations, simulator, approval/autopilot limits, rollback | BO | `internal/revenue` | demand_snapshots…pricing_decisions | `/revenue/*` | `pricing.*.v1` | forecast, pricing publisher | approval bands, floors/ceilings | `TestBusinessJourneyRMSBookingDataToAutopilotChannelAndMonitoring`, RMS suites | I, C | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING | licensed market data |
| S9 | Canonical reservation engine, every source, fencing, append-only modifications | BO | `internal/reservations` | reservations… | `/reservations/*` | `reservation.*.v1` | hold expiry | fencing, idempotent source | reservation suites; `TestCrossServiceCertificationFlows/2`; concurrent holds E2E | I, P | PASS_VERIFIED | — |
| S10 | PMS: front desk, folio, cashier, night audit, offline replay | BO | `internal/hospitality` | stay_records, folios, cashier_shifts, night_audits | `/front-desk/*`, `/folios`, `/night-audit/*` | `reservation.checked_*`, `night_audit.closed.v1` | night audit, cashier | supervisor overrides | `TestBusinessJourneyHotelOperationsExtensionChargesCheckoutNightAudit`; `TestCrossServiceCertificationFlows/3` | I, P | PASS_VERIFIED | — |
| S11 | Guest CRM, loyalty, service recovery, corporate contracts | BO | `internal/crm` | guest_profiles… | `/guests`, `/service-recovery` | `guest.*.v1` | — | consent, identity-link approval | CRM suites; flow 3 identity link | I, P | PASS_VERIFIED | — |
| S12 | Unified inbox, AI suggestions, CF Meet as human-messaging authority | BO | inbox, `internal/integrations/cfmeet` | communication_contexts (no message bodies) | `/communication-contexts` | `support.case.updated.v1` | CF Meet context worker | fail-closed client | `TestBusinessInboxCFMeetAuthorityPendingThenEstablishedWithoutMessageStorage`, `TestClientSpeaksPinnedCFMeetMessagingContract` | I, C | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING | CF Meet Platform Access credential and principals |
| S13 | Reviews, reputation, quality loop | BO, MP | `internal/reputation` | review_refs… | `/reviews`, `/quality-tasks` | `review.received.v1` | — | moderation immutability | s13 suites; `TestCrossServiceCertificationFlows/3` | I, P | PASS_VERIFIED | — |
| S14 | Marketing, direct commerce, consent, attribution | BO | `internal/crm` marketing | leads, campaigns, consents | `/leads`, `/campaigns` | `lead.*`, `campaign.*` | — | consent | s14 suites | I, C | PASS_VERIFIED | production email/SMS providers |
| S15 | Enterprise finance: obligations owned by BO, money movement by PAY only | BO, PAY | `internal/finance` | financial_* | `/finance/*` | `finance.approval.completed.v1` | readback | no provider calls (gate) | `s15_finance_test.go`; flow 2 real Payment collection | I, P | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING | live Paystack keys |
| S16 | API surface | BO | `internal/http` | — | 1024 method/path pairs | — | — | per-route capabilities | `TestBusinessRegisteredRoutesMatchOpenAPIAndOfficialPostman` | I | PASS_VERIFIED | — |
| S17 | Internal API dependencies (VER, MED, NOT, PAY, MP, PM, AR, PS, AD, CF Meet) | all | signed `/internal/v1` clients | — | internal routes | — | — | service JWT + caller allow-lists | `TestCrossServiceCertificationFlows` 1–8 | P | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING (CF Meet) | CF Meet principals |
| S18 | Event catalogue, UUIDv7 envelope, atomic outbox, idempotent consumers | all | `internal/events` | outbox_events, processed_events | — | 194 BO schemas + 24 domain-service + owner/payment/etc. | relay | producer identity checks | schema drift gates; `TestOwnerConsumedFamiliesLiveAcrossRealProducers`; flow 8 | I, P | PASS_VERIFIED | — |
| S19 | Background workers (18 listed) | BO | `internal/workers`, `cmd/worker` | leases | — | — | all 18 + partner webhook fan-out/dispatcher + migration jobs | leases/fencing | worker journeys; `TestPartnerWebhookConcurrencyFencingDuplicatesPauseRevokeAndRestart` | I, P | PASS_VERIFIED | — |
| S20 | State machines | BO | engine | DB guard triggers | — | — | — | — | `TestAnnexDDatabaseGuardsMatchEveryGeneratedDomain` | I | PASS_VERIFIED | — |
| S21 | Security, privacy, step-up, SSRF, signed webhooks, legal holds | BO | auth, engine, webhooks | security_events | — | — | retention | MFA, SoD, SSRF | security suites; `TestPartnerWebhookUnsafeDestinationsRejectedAtCreateVerifyAndDial`; isolation E2E | I, P | PASS_VERIFIED | — |
| S22 | Resilience and concurrency | all | fencing, readback, outbox | — | — | — | — | — | `TestJourney09PaymentAndBrokerOutageRecoverWithoutDuplicateEffects`; flow 8 broker outage; concurrent holds E2E; Admin activation with Payment down | I, P | PASS_VERIFIED | off-server backup: LIVE_DEPLOYMENT_PENDING |
| S23 | OpenAPI and Postman handoff | all | generators | — | — | — | — | — | Contracts workflow (`--check --validate`, metaschema) | U | PASS_VERIFIED | — |
| S24 | CI, migration and certification gates | all | 5 workflows | goose empty→head, upgrade | — | — | — | gitleaks, govulncheck, Trivy | 5 workflows on final SHA | I, P | PASS_VERIFIED (repository) / LIVE_DEPLOYMENT_PENDING | staging deploy |
| S25 | Implementation workstreams | — | see BO table | — | — | — | — | — | — | — | see below | — |
| S26 | Production blockers | — | adapters behind interfaces | — | — | — | — | — | — | — | EXTERNAL_ACTIVATION_PENDING | Payment provider, KYB, OTAs, messaging providers, e-sign, locks, accounting, market data, financing, insurance |
| S27 | Competitive acceptance | — | `business-operations-section-27-competitive-acceptance.md` | — | — | — | — | — | — | — | PASS_VERIFIED for objective capability; superiority unproven | live outcome data |
| App. A | Research sources | — | sourced in Section 27 report | — | — | — | — | — | — | — | NOT_APPLICABLE_WITH_JUSTIFICATION (reference list, no behaviour) | — |
| App. B | Repository baseline | — | 7 domain + 4 platform services + gateway, DB per service | — | — | — | — | — | `TestCrossPlatformBootsEveryOwningService` | P | PASS_VERIFIED | — |

## BO-1 to BO-18

| WS | Status | Evidence |
|---|---|---|
| BO-1 Bootstrap/auth/KYB | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING (KYB provider) | auth/MFA/capacity suites; flow onboarding in every cross E2E |
| BO-2 Organisation/RBAC/approvals | PASS_VERIFIED | approvals suites; isolation E2E |
| BO-3 Portfolio/inventory graph | PASS_VERIFIED | inventory suites |
| BO-4 Authority/verification/content | PASS_VERIFIED | `TestBusinessInventoryAuthoritativeVerificationActivationAndExpiry`; flow 1 |
| BO-5 Inventory/rate engine | PASS_VERIFIED | commercial suites; concurrent holds E2E |
| BO-6 Channel Manager Hub | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING (OTAs) | channel suites; flows 1–2 |
| BO-7 RMS | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING (market data) | RMS suites |
| BO-8 CRM/marketing/support/reputation | PASS_VERIFIED | s11–s14 suites; flow 3 |
| BO-9 Residential/commercial/land | PASS_VERIFIED | Annex D residential/commercial/land tests |
| BO-10 Sales/development/off-plan | PASS_VERIFIED | Annex D sale/off-plan tests; flow 6 |
| BO-11 Short-let | PASS_VERIFIED | hospitality/short-let suites |
| BO-12 Hotel PMS/front desk | PASS_VERIFIED | PMS suites; flow 3 |
| BO-13 Housekeeping/night audit/cashier | PASS_VERIFIED | PMS/housekeeping suites |
| BO-14 Maintenance/vendors/assets | PASS_VERIFIED | Annex D maintenance; flows 4, 8 |
| BO-15 Managers/professionals/data rooms | PASS_VERIFIED | flows 5–6 |
| BO-16 Analytics/AI/automation | PASS_VERIFIED | analytics/automation suites |
| BO-17 Risk/privacy/insurance/financing/access | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING (partners, locks) | Annex D risk/financing/insurance/access tests |
| BO-18 Full certification | PASS_VERIFIED at repository level / LIVE_DEPLOYMENT_PENDING | 5 workflows on the final SHA; staging deployment, live migrations and rollback proof are deployment tasks |

## Annex D.1–D.42

Tests for D.9–D.42 are in `tests/integration/annex_d_lifecycles_test.go` unless named otherwise. Per-feature detail: `business-operations-annex-d-01-42-closure.md`.

| D | Feature | Owner | Tables (actual) | API family | Events | Security | Named test(s) | Level | Status | Remaining |
|---|---|---|---|---|---|---|---|---|---|---|
| D.1 | Capacities | BO, VER | organisations, organisation_capacities | `/organisation/capacities` | `business.capacity.changed.v1` | VER decides `OPERATING_CAPACITY` | `capacity_verification_test.go`; cross E2E onboarding | I, P | PASS_VERIFIED | — |
| D.2 | Registration/security/KYB | BO, VER | business_accounts…security_events | `/auth/*`, `/organisation/verification` | `business.verified.v1` | MFA, devices | auth suites; cross E2E onboarding | I, P | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING | KYB provider |
| D.3 | Organisation/branches/staff | BO | branches…approval_policies | `/branches`, `/staff` | `business.staff.updated.v1` | SoD, scoped grants | staff/approval suites; isolation E2E | I, P | PASS_VERIFIED | — |
| D.4 | Banking/finance approvals | BO, PAY | financial_profiles… | `/finance/*` | `finance.approval.completed.v1` | step-up, cooling-off | `s15_finance_test.go` | I, C | PASS_VERIFIED | — |
| D.5 | Property hierarchy | BO | portfolios…inventory_edges | `/properties`… | `property.*.v1` | scope RBAC | `inventory_graph_test.go` | I | PASS_VERIFIED | — |
| D.6 | Authority/verification | BO, VER | inventory_verification_links (= authority_records) | `/inventory-nodes/{id}/verification` | `property.authority.changed.v1` | VER authority | `TestBusinessInventoryAuthoritativeVerificationActivationAndExpiry`; cross E2E supply | I, P | EQUIVALENT_IMPLEMENTATION_VERIFIED | — |
| D.7 | Bulk listing | BO | listings, listing_versions… | `/listings`, `/imports` | `listing.*.v1` | approvals | `inventory_import_test.go`; flow 1 | I, P | PASS_VERIFIED | — |
| D.8 | Leads/engagement | BO | leads, campaigns… | `/leads` | `lead.updated.v1` | consent | `s14_marketing_test.go` | I | PASS_VERIFIED | messaging providers |
| D.9 | Residential | BO, PAY | rental_offers, agreements, tenancies, rent/deposit obligations | `/tenancies`… | `tenancy.*.v1` | approvals | `TestAnnexDResidentialRentalLifecycleFromOfferToDepositRelease` | I, C | PASS_VERIFIED | — |
| D.10 | Commercial | BO | commercial_lois, commercial_terms, service_charge_budgets | `/commercial/*` | `commercial.transaction.updated.v1` | signed lease gate | `TestAnnexDCommercialLOITermsLeaseServiceChargeLifecycle` | I | PASS_VERIFIED | — |
| D.11 | Land | BO, VER | land_terms, land_allocations… | `/land/*` | `land.transaction.updated.v1` | title reference + approval | `TestAnnexDLandTitleAllocationDueDiligenceAndClosingMilestones` | I | PASS_VERIFIED | — |
| D.12 | Sales | BO, PAY | sale_* | `/sales/*` | `sale.transaction.updated.v1` | DD gates | `TestAnnexDSaleOfferUnitHoldConditionsPaymentMilestonesClosing` | I, C | PASS_VERIFIED | — |
| D.13 | Off-plan | BO, PS | progress_certifications, project_variations… | `/projects/*` | `development.milestone.updated.v1` | MFA, distinct actor | `TestAnnexDOffPlanProgressCertificationVariationAndConservation`; flow 6 | I, P | PASS_VERIFIED | — |
| D.14 | Short-let | BO | shortlet_settings, incident_cases | `/shortlet/*` | `reservation.*` | — | hospitality Annex D test | I | PASS_VERIFIED | — |
| D.15 | Hotel structure | BO | property_service_catalogue… | `/hotel/*` | `hotel.inventory.changed.v1` | — | hospitality Annex D test | I | PASS_VERIFIED | — |
| D.16 | Reservations/front desk | BO | reservations… | `/reservations`, `/front-desk/*` | `reservation.*` | fencing | PMS suites; flows 2–3 | I, P | PASS_VERIFIED | — |
| D.17 | Housekeeping | BO | housekeeping_checklists, lost_found_items… | `/housekeeping` | `room.status.changed.v1` | room-ready gate | hospitality Annex D test; flow 3 | I, P | PASS_VERIFIED | — |
| D.18 | Channel pricing/RMS | BO | rate_* , pricing_* | `/revenue/*` | `pricing.*` | approvals | RMS suites | I, C | PASS_VERIFIED | market data |
| D.19 | Manager delegation | BO, PM | manager_assignment_refs, manager_performance_refs | `/manager-assignments` | `manager.assignment.updated.v1` | scoped, expiring, immediate revocation | `TestBusinessManagerDelegationScopedExpiringRevocableAndEnforced`; flow 5 | I, P | PASS_VERIFIED (+ permissions EQUIVALENT) | — |
| D.20 | Maintenance/vendors | BO, AR | vendor_quote_refs, provider_assignment_refs, warranties… | `/work-orders` | `maintenance.work_order.updated.v1` | quote-bound approval | `TestAnnexDMaintenanceQuotesProviderWarrantyAndAssetHistory`; flows 4, 8 | I, P | PASS_VERIFIED | — |
| D.21 | Professionals/data rooms | BO, PS, MED | professional_findings, data_rooms… | `/professional-appointments`, `/data-rooms` | `professional.appointment.updated.v1` | purpose/expiry grants | `TestBusinessProfessionalDataRoomGrantPurposeExpiryApprovalAndRevocation`; flow 6 | I, P | PASS_VERIFIED | — |
| D.22 | Support/communications | BO | support_cases, communication_contexts (= refs) | `/support`, `/communication-contexts` | `support.case.updated.v1` | no message storage | `TestBusinessInboxCFMeetAuthorityPendingThenEstablishedWithoutMessageStorage` | I, C | EQUIVALENT_IMPLEMENTATION_VERIFIED / EXTERNAL_ACTIVATION_PENDING | CF Meet principals |
| D.23 | Analytics | BO | analytics_snapshots, market_benchmarks, report_jobs | `/dashboards`, `/reports` | `analytics.snapshot.ready.v1` | — | analytics suites | I | PASS_VERIFIED | — |
| D.24 | Privacy/fraud/disputes | BO, AD | risk_*, disputes, privacy_requests, legal_holds | `/risk-cases`, `/disputes`, `/privacy-requests` | `risk.case.updated.v1`, `dispute.updated.v1` | manual review, appeal | `TestAnnexDRiskSignalsProtectionIncidentsAndContentSuggestions`; flow 7 | I, P | PASS_VERIFIED | — |
| D.25 | Migration/business changes/closure | BO | migration_jobs, migration_records, migration_errors, migration_source_keys, migration_history_records, organisation_change_cases, organisation_identity_history, closure_cases | `/migrations`, `/business-changes`, `/closure-cases` | `migration.completed.v1`, `business.closure.updated.v1` | approval bound to job digest; data minimisation; informational-only financial history | `TestMigrationGuestHistoryDryRunMinimisationResumeDedupeIsolationAndRollback`, `TestMigrationHistoryAndFinancialReferencesAreInformationalAndRollbackRespectsReferences`, `TestMigrationActiveReservationsUseCanonicalPathFencingApprovalAndRollback`, `TestBusinessChangesApplyRepresentativeRecordContinuityAndClosureFinancialHolds` | I | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING | legacy-software connectors; VER representative assertions; ledger import is PAY's authority |
| D.26 | Financing | BO | financing_consents… | `/financing/*` | `financing.status.updated.v1` | consent scope | `TestAnnexDFinancingConsentInsuranceComplianceAndAccessOutcomes` | I | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING | lenders |
| D.27 | Insurance | BO | insurance_* | `/insurance/*` | `insurance.claim.updated.v1` | — | same | I | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING | insurers |
| D.28 | Smart access | BO | access_*, device_health_snapshots | `/access/*` | `access.grant.updated.v1`, `access.device.alert.v1` | unknown never activates | same; `TestBusinessPMSSmartAccessLostResponseRecoversOriginalGrantAndRevokesAfterDeparture` | I, C | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING | lock certification |
| D.29 | Channel manager | BO, MP | channel_* | `/channels` | `channel.*.v1` | signed callbacks | channel suites; flows 1–2 | I, P | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING | OTAs |
| D.30 | Advanced RMS | BO | pricing_* | `/revenue/*` | `pricing.recommendation.created.v1` | bounded autopilot | RMS suites | I | PASS_VERIFIED | market data |
| D.31 | Reservation command center | BO | reservations… | `/reservations` | `reservation.*` | — | reservation suites; flows 2–3 | I, P | PASS_VERIFIED | — |
| D.32 | Guest CRM/loyalty | BO | guest_profiles… (`ai`/loyalty equivalences documented) | `/guests` | `guest.profile.updated.v1` | consent | CRM suites | I | PASS_VERIFIED | — |
| D.33 | Reputation | BO, MP | review_refs… | `/reviews` | `review.received.v1` | — | s13 suites; flow 3 | I, P | PASS_VERIFIED | channel review APIs |
| D.34 | AI operations | BO | ai_recommendations, automation_rules, automation_runs | `/ai/recommendations`, `/automation-rules` | `automation.action.proposed.v1` | no hidden high-impact automation | automation suites | I | EQUIVALENT_IMPLEMENTATION_VERIFIED | — |
| D.35 | Direct commerce | BO, MP | brand_profiles, packages, add_ons (promotion_codes = promotions) | `/brand`, `/packages` | `storefront.updated.v1` | — | `TestBusinessCommercialApprovedPromotionPackageAddOnPolicyPrecedence`; flow 1 | I, P | EQUIVALENT_IMPLEMENTATION_VERIFIED | — |
| D.36 | Integration/partner platform | BO | integration_clients, api_credentials, webhook_subscriptions, partner_api_rate_windows, partner_webhook_deliveries, partner_webhook_delivery_attempts, partner_webhook_replays, partner_webhook_health (00040) | `/integrations`, `/partner/v1/*`, `/webhooks/{id}/health`, `/deliveries`, `/deliveries/{id}/replay`, `/signing-secret-rotation` | `integration.health.changed.v1` | fingerprint keys, scopes, rate limits, HMAC signing, SSRF-safe dialing, `integrations:replay` + MFA | `TestAnnexDPartnerAPIScopesRateLimitSandboxRotationAndRevocation`, `TestPartnerWebhookSignedDeliveryFilteringTenantIsolationAndRotation`, `TestPartnerWebhookUnsafeDestinationsRejectedAtCreateVerifyAndDial`, `TestPartnerWebhookRetryQuarantineMaxAttemptsNoAckAndReplay`, `TestPartnerWebhookConcurrencyFencingDuplicatesPauseRevokeAndRestart` | I | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING | real partner endpoints; production secret manager mount |
| D.37 | Tax/currency/fiscal | BO, PAY | tax_profiles (= tax_rules), currency_policies (+ display policy), fx_rate_refs, fiscal_periods, reservation_display_conversions | `/tax-profiles`, `/currency-policy`, `/fx-rates`, `/fiscal-periods/{id}/currency-report` | `fiscal.policy.updated.v1` (FX, tax profile, currency policy) | approval-bound policy changes; no conversion of settlement | `fx_test.go`, `TestDisplayCurrencyPolicyFXSnapshotStalenessMismatchAndFiscalReport`, `TestDisplayConversionAppliesAfterTransactionCurrencyTax`, `TestAnnexDFXFreshnessOrganisationChangeAndClosureContinuity` | U, I | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING | live FX provider; tax-law policy content |
| D.38 | Night audit/close | BO | night_audits, close_exceptions (= night_audit_exceptions + financial_exception_cases) | `/night-audit/*` | `night_audit.closed.v1` | supervisor approvals | PMS suites | I | EQUIVALENT_IMPLEMENTATION_VERIFIED | — |
| D.39 | Group/corporate/events | BO | group_blocks… | `/groups`, `/events` | `group.booking.updated.v1` | — | `pms_groups_test.go` | I | PASS_VERIFIED | — |
| D.40 | Content intelligence/digital twin | BO, MED | content_suggestions, digital_twin_refs… | `/content-suggestions`, `/digital-twin` | `content.quality.changed.v1` | operator confirmation | risk/content Annex D test | I | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING | 3D provider |
| D.41 | Offline continuity/DR | BO | offline_operation_receipts, reconciliation tasks, branch_incidents | `/offline-sync`, `/reconciliation-tasks` | `reconciliation.required.v1` | expected versions | `TestBusinessPMSOfflineStaleAssignmentDurableTaskAndRealReplay` | I | PASS_VERIFIED / LIVE_DEPLOYMENT_PENDING | off-server backup/restore drill |
| D.42 | Reservation risk/protection | BO | reservation_risk_projection, protection_case_refs… | `/reservation-risk`, `/protection-cases` | `reservation.risk.changed.v1` | advisory only, human review | risk Annex D test | I | PASS_VERIFIED | — |

## Annexes E–J

| Annex | Requirement | Status | Evidence |
|---|---|---|---|
| E | Required route catalogue | PASS_VERIFIED | 213/213 Annex E pairs registered among 1024 (`generate_business_api_inventory.py --check`) |
| F | High-risk permission/approval matrix | PASS_VERIFIED | `internal/http/approval_policies.go` (adds `COMMERCIAL_MIGRATION_COMMIT`); replay requires `integrations:replay` + MFA; Admin financial policy maker-checker with MFA (`TestAdminFinancialPolicyAuthoringAcrossServices`) |
| G.1 | Publish to Marketplace and channels | PASS_VERIFIED (P) | `TestCrossServiceCertificationFlows/1` |
| G.2 | Inbound external reservation | PASS_VERIFIED (I) / EXTERNAL_ACTIVATION_PENDING | channel inbound/dedupe suites with simulated connector; real OTA access pending |
| G.3 | Marketplace reservation + Payment | PASS_VERIFIED (P) | flow 2; concurrent holds E2E |
| G.4 | Dynamic pricing application | PASS_VERIFIED (I, C) | `TestBusinessJourneyRMSBookingDataToAutopilotChannelAndMonitoring` |
| G.5 | Hotel check-in/checkout | PASS_VERIFIED (P) | flow 3 |
| G.6 | Night audit | PASS_VERIFIED (I) | `TestBusinessJourneyHotelOperationsExtensionChargesCheckoutNightAudit` |
| G.7 | Off-plan allocation | PASS_VERIFIED (I, P) | Annex D off-plan tests; flow 6 certification evidence |
| H | KPI definitions | PASS_VERIFIED | `/dashboards`, `/revenue/dashboard` suites |
| I | Postman folder contract | PASS_VERIFIED | `TestBusinessRegisteredRoutesMatchOpenAPIAndOfficialPostman` (1024) |
| J | Final closure criteria | PASS_VERIFIED at repository level; staging-deployment criterion LIVE_DEPLOYMENT_PENDING | see certification report, section "Annex J checklist" |

## Items with status `INTERNAL_BLOCKER_REMAINS`

None. Known limitations that are not blockers are listed in the certification report, section "Known limitations".
