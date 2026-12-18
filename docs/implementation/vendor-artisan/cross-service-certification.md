# Cross-service certification record

This record covers disposable process runs and targeted regressions. Use the [journey index](../vendor-artisan-requirements-matrix.md#process-journeys) for the expected outcome and current review of each of the 43 journeys. The [machine-readable matrix](../vendor-artisan-requirements-matrix.json) binds tests to packages. Separate runs can identify regressions but cannot establish a final joint result.

## Test environment

The [harness](../../../tests/e2e/platform_test.go) builds the gateway and each owning service's API, worker and migrate binary. The [cross-service setup](../../../tests/e2e/cross_platform_test.go) starts them with temporary ports, separate databases, Redis and JetStream. Services use independent identities, audience checks and delegated users. Use the committed test harness on the exact candidate. Some development runs reused previously built race binaries in isolated directories. Release evidence must use a clean build.

| Journeys | Participants and assertions | Evidence boundary |
| --- | --- | --- |
| J01 through J09 | Gateway, Provider, Notification, Verification, Media and Admin exercise both prefixes, OTP, role expansion, expired credentials and scoped memberships. Migration tests retain version 4 work and consumer evidence. | [Role exercise](../../../tests/e2e/vendor_role_grants_test.go), [registration](../../../tests/e2e/vendor_registration_test.go) and [staff consent](../../../tests/e2e/vendor_contact_test.go). Check both the current matrix and the final Backend logs. |
| J10 through J17 | Category policy, directory, variants, stock, price and order flows use Marketplace, Provider, Admin and the supply owners. Expired and stale offers must fail, independent counts require authorization, and manufacturing inputs must balance. | [Joined flow](../../../tests/e2e/vendor_artisan_compatibility_test.go), [price checks](../../../tests/e2e/vendor_pricing_test.go), [warehouse checks](../../../tests/e2e/vendor_warehouse_test.go) and [manufacturing](../manufacturing.md). The latest joined build is under review. |
| J18 through J24 | Rental overlap, two-seller checkout, dispatch, shortage, claims, refunds, cashier authority and CRM privacy require independent seller records. | [Rental process](../../../tests/e2e/vendor_rentals_test.go) passed in 472.41 s. [Carrier exercise](../../../tests/e2e/vendor_transport_test.go) passed within the 422.22 s solar run. Check the full POS and credit case against the latest Admin response. |
| J25 through J33 | Service publication, appointments, quotes, evidence, emergencies, recurring work, warranties and shifts use signed property authority, delegated work and Payment. | [Urgent and recurring](../urgent-recurring.md), [maintenance](../asset-service.md) and [field controls](../field-access.md). Three previous PM J10 flows passed on earlier binaries. Retest the current Owner, Business and PM changes. |
| J34 through J38 | Complaints, contractor scope, separate inspection, combined sales and financial policies require correct counterpart readback and independent approvals. | [Project supply](../project-supply.md), [coverage](../insurance-governance.md) and [combined checkout](../combined.md). The latter exercised six component allocations, one payment intent on retry and one partial refund. |
| J39 through J43 | Compatibility, outages, complete project handover, retry and contention require final CI and source checks across the full topology. | [Project handover](../project-handover.md), [recovery](migration-and-rollback.md), [load](load-results.md) and [staging review](staging-readiness.md). |

## Broker and worker recovery

The [outage exercise](../../../tests/e2e/vendor_resilience_test.go) stops the Provider worker and JetStream before a delegated Verification expiry. The test reads the exact committed event in the producer's outbox. The effect must remain absent before delivery and during the worker outage. After restart the same ID must join a processed receipt to a negative evidence signal. A further worker restart and replay with the original command key must leave one producer row and one consumer effect.

The local process run passed in 344.86 seconds with the six-path sign-in exercise, consent, privacy export, legal hold and closure. The terminal checks found no pending or dead entries among the following producers.

| Producer | Total | Pending | Dead |
| --- | ---: | ---: | ---: |
| Verification | 14 | 0 | 0 |
| Media | 24 | 0 | 0 |
| Provider | 60 | 0 | 0 |
| Admin | 22 | 0 | 0 |
| Notification | 72 | 0 | 0 |

Counts belong to this scenario only. Other services and later builds require their own checks. Preserve the final test artifacts and inspect any missing or skipped results. Logs must contain no user payloads, private keys or connection strings.
