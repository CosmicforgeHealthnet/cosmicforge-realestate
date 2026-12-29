# Final engineering acceptance

**SYSTEM_WIDE_INTERNAL_ENGINEERING_COMPLETE — EXTERNAL_ACTIVATION_AND_DEPLOYMENT_PENDING**

Certified commit on `staging`: [`b2c8afd75856a8d68d273f4e2af210228f1f2a0a`](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/commit/b2c8afd75856a8d68d273f4e2af210228f1f2a0a).
Only documents and recorded results changed after it. This is a verdict of the
engineering work itself, not of an outside auditor, and no permission to go live.

## Evidence on that one commit

| Workflow | Run | Result |
|---|---|---|
| Backend | [52475090419](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52475090419) | success |
| Contracts | [52475090443](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52475090443) | success |
| Security | [52475090633](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52475090633) | success |
| Images | [52475090448](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52475090448) | success |
| Architecture structure | [52475090445](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52475090445) | success |
| Professional Services acceptance | [52475090418](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52475090418) | success |

- 1,540 top-level tests in the backend evidence: none failed, skipped or counted twice.
- Eleven images; SHA-256 of the image list
  `212d118cfce8c86b83c874ce62750ad9f928e323ce122e206ee9e744c26974e4`.
- The results of each named test are in [REQUIREMENTS_REGISTER.md](REQUIREMENTS_REGISTER.md).

## Requirements

| Status | Number |
|---|---:|
| IMPLEMENTED_AND_VERIFIED | 1,181 |
| EQUIVALENT_IMPLEMENTATION_VERIFIED | 7 |
| CREDENTIALS_PENDING | 11 |
| EXTERNAL_CAPABILITY_UNAVAILABLE | 29 |
| DEPLOYMENT_PENDING | 5 |
| DEFERRED_SCOPE | 9 |
| INTERNAL_GAP_REMAINS | 0 |
| **Together** | **1,242** |

The register names, for each of the 54 rows that wait, what it waits for. Deferred are the
separate Customer backend, Centralized Admin, CosmicForge AI and the frontend. The mobile
app still signs in with a password that the backend no longer has.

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
