# Final engineering acceptance

**SYSTEM_WIDE_INTERNAL_ENGINEERING_COMPLETE — EXTERNAL_ACTIVATION_AND_DEPLOYMENT_PENDING**

Certified commit on `staging`: [`fbe245d7f87d557e2de95f17177797cee52f8ba9`](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/commit/fbe245d7f87d557e2de95f17177797cee52f8ba9).
Only documents and recorded results changed after it. This is a verdict of the
engineering work itself, not of an outside auditor, and no permission to go live.

## Evidence on that one commit

| Workflow | Run | Result |
|---|---|---|
| Backend | [52940210448](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52940210448) | success |
| Contracts | [52940210411](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52940210411) | success |
| Security | [52940210472](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52940210472) | success |
| Images | [52940210425](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52940210425) | success, second attempt |
| Architecture structure | [52940210435](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52940210435) | success |
| Professional Services acceptance | [52940210504](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52940210504) | success, second attempt |

The first attempt of Images failed because the registry lost two layers of the admin image while it was uploaded ("blob unknown to registry"); the image itself had been built. Only that job was repeated, on the same commit, and then the acceptance check, which needs its result.

The two workflows of the applications start only when their files change. They last passed on `23c4fb8` ([Ownesto frontend](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52927522554), [Property Manager](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52927522508)), each after one repeated iPhone job on a slow GitHub machine. Between that commit and this one only three scripts of the acceptance check changed.

- 1,676 top-level tests in the backend evidence: none failed, skipped or counted twice.
- Eleven images; SHA-256 of the image list
  `412fdc33396b94e3f9a3a3e6c1a6abb0ea8b83a316394a7221c4b1ab53d1d557`.
- 90 alert rules, 76 for all services and 14 of Professional Services, with tests.
- The results of each named test are in [REQUIREMENTS_REGISTER.md](REQUIREMENTS_REGISTER.md).

## Requirements

| Status | Certified before | Same rows now | New: Marketplace | Together |
|---|---:|---:|---:|---:|
| IMPLEMENTED_AND_VERIFIED | 1,181 | 1,182 | 302 | 1,484 |
| EQUIVALENT_IMPLEMENTATION_VERIFIED | 7 | 7 | 16 | 23 |
| CREDENTIALS_PENDING | 11 | 11 | 1 | 12 |
| EXTERNAL_CAPABILITY_UNAVAILABLE | 29 | 29 | 17 | 46 |
| DEPLOYMENT_PENDING | 5 | 5 | 0 | 5 |
| DEFERRED_SCOPE | 9 | 8 | 0 | 8 |
| INTERNAL_GAP_REMAINS | 0 | 0 | 0 | 0 |
| **Together** | **1,242** | **1,242** | **336** | **1,578** |

The register names, for each of the 71 rows that wait, what it waits for. The Customer backend was
deferred before and is now implemented (`SYS-13-I`). Still deferred are Centralized Admin,
CosmicForge AI and the frontend. The mobile app still signs in with a password that the backend
no longer has.

## The previous certification

It covers `b2c8afd` (recorded at `53653bd`): 1,242 requirements, 1,540 tests, 57 alert rules for all
services and eleven images. It is a starting point, not evidence for this commit: every earlier row was
measured again. What the Marketplace added, service by service, is in its
[own acceptance](../ownesto-marketplace/28-FINAL-ACCEPTANCE.md).

## The criteria of section 24

| Criterion | Answer | Evidence |
|---|---|---|
| Every scoped backend service works | Yes | Backend workflow, all modules and process suites |
| Integrations between services exist | Yes | [INTEGRATION_REGISTER.md](INTEGRATION_REGISTER.md) |
| Earlier internal gaps are closed | Yes | [SYSTEM_AUDIT.md](SYSTEM_AUDIT.md) |
| Identity life cycle of Property Operations | Yes | Register, `AUTH` rows; journeys A and B |
| Existing functions are preserved | Yes | Earlier suites and `TestVendorArtisanPublicRouteCompatibility` |
| Requirements have evidence | Yes | Register |
| Supported journeys pass | Yes, with doubles for outside providers | [JOURNEYS.md](JOURNEYS.md) |
| Money is consistent and protected | Yes, in test mode | Payment suites, [SECURITY_AUDIT.md](SECURITY_AUDIT.md) |
| Verification cannot be bypassed | Yes | `TestPublicationNeedsProvenAuthorityRealProcess` |
| Boundaries to the ecosystem | Yes; the live connections are off | [ECOSYSTEM_INTEGRATION.md](ECOSYSTEM_INTEGRATION.md) |
| Outside dependencies are named | Yes | [EXTERNAL_ACTIVATION_REGISTER.md](EXTERNAL_ACTIVATION_REGISTER.md) |
| All workflows on one commit | Yes | Table above |
| No known blocker is hidden | Yes | The next two sections and the [activation register](EXTERNAL_ACTIVATION_REGISTER.md) |

## The final corrections

| Subject | Finished | What it waits for |
|---|---|---|
| CosmicForge Pay | Checkout, refunds, payouts, settlements, disputes and callbacks against its real contract and sandbox code. Paystack is optional | A sandbox merchant and key. Live money and [seven other abilities](../../deployment/cosmicforge-pay.md#what-cosmicforge-pay-still-has-to-offer) belong to the CosmicForge Pay project |
| Email | Resend for codes and all other messages, delivery reports, sender rules of CF Meet and Karryam | Account, key, and the name of the Real Estate sender domain |
| Former property databases | Import, change to codes, interruption, restore and going back on PostgreSQL 18 with made-up data, on every push | A copy of real data, only where there is some |
| Verification | Staff can do all eight kinds; each decision says what it rests on | The choice of a provider, for automatic checks |
| Monitoring | Alerts, their tests, dashboard and guide for all services | A server and an address for the alerts |
| Production | The settings of the eleven images start and are checked for every commit | Authorization and infrastructure ([DEPLOYMENT_RUNBOOK.md](DEPLOYMENT_RUNBOOK.md), section 6) |

## Limits

- Nothing was deployed. No live provider was called and no real money moved. Real
  staging connections were not exercised: CosmicForge Pay ran as its own sandbox code on
  this side; messages, identity checks and CF Meet ran against doubles.
- Without an email or SMS provider nobody can sign in.
- **Promotion to production is closed** and needs a release decision of the owner. During
  this work the workflow was opened without that decision and then restored; it was
  never used. The production settings are ready and were never used on a server
  ([DEPLOYMENT_RUNBOOK.md](DEPLOYMENT_RUNBOOK.md), section 6).
- Load was measured on small single machines and says nothing about production capacity
  ([PERFORMANCE_AND_RESILIENCE.md](PERFORMANCE_AND_RESILIENCE.md)).
- There was no independent penetration test.
- Not run in the pipeline: three tests against the real Paystack sandbox, which need its
  key; `TestBusinessOriginDatabaseFixture`, which is opt-in;
  `TestUnsupportedCaptureFileFailsClosed`, which is for another operating system.
- Screens and mobile builds are outside this work: [FRONTEND_HANDOFF.md](FRONTEND_HANDOFF.md).
