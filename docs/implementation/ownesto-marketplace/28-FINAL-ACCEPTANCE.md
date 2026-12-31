# Final acceptance of the Marketplace backend

**MARKETPLACE_INTERNAL_ENGINEERING_COMPLETE — EXTERNAL_ACTIVATION_AND_DEPLOYMENT_PENDING**

This is a verdict of the engineering work itself. It is no outside audit, no legal opinion and
no permission to go live. Nothing was deployed, no live provider was called and no real money
moved.

## 1. The previous baseline

The earlier certification covers `b2c8afd` (recorded on `staging` at `53653bd`): 1,242
requirements, 1,540 tests, eleven images. The Customer backend was expressly left out of it; it
is this work. The Marketplace had 311 public operations when it began (`ed700c3`).

## 2. The revision

[`fbe245d7f87d557e2de95f17177797cee52f8ba9`](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/commit/fbe245d7f87d557e2de95f17177797cee52f8ba9) on
`staging`. Only documents and recorded results follow it. Its workflows ran on exactly this commit.

## 3. What was verified before

Every row of the earlier register is still in the
[system register](../system-closure/REQUIREMENTS_REGISTER.md) and was measured again in this
run, not carried over: none of the 1,242 is lost, 1,182 are verified, 7 are met in an equivalent way, 45 wait for others and 8 are deferred. One row changed: `SYS-13-I`, the deferred Customer backend, is now verified. No earlier test was removed or
skipped. Where a rule became stricter on purpose, its test now checks the stricter rule: a manager
who screened an applicant cannot also decide, and a conversation closes to its reader when the
assignment ends.

## 4 and 5. What is new

| Status of the new rows | Number |
|---|---:|
| Implemented and verified | 302 |
| Met in an equivalent way, verified | 16 |
| Waiting for an outside ability | 17 |
| Waiting for an account or key | 1 |
| Internal gap | 0 |
| **Together** | **336** |

The [register of this specification](02-REQUIREMENTS-REGISTER.md) lists every clause of the
document with its tests. The public contract of Marketplace has 543 operations, 232 more than at
the start. The recorder saw 462 of them answered successfully in a test through Marketplace
itself and says so per operation ([18](18-API-COVERAGE.csv)). The others are earlier operations
of vendors, artisans and professionals, which the tests of those services call under their own
names, and a few whose code is shared with another service and tested there.

| Service | Changed for |
|---|---|
| marketplace-service | The whole customer side |
| property-operations-service | Purchases, claims, projects, legal review, publication, access, conversations, reviews, bills of customers |
| verification-service | Registry of Ownesto IDs and links, customer trust checks |
| payment-service | Collections of customers, repeated questions to the provider, refunds |
| professional-services-service, vendor-artisan-service | Projects of customers, their quantities, defects, photographs and payments |
| media-document-service | Small and marked copies, more kinds of files |
| property-manager-service | Ownesto ID and links; a mandate can be accepted while news arrives |
| admin-service, notification-service | Reviews by staff; new messages |
| api-gateway | Routes and limits |

Migrations: [19](19-DATABASE-AND-MIGRATIONS.md).

## 6. Regression

1,676 top-level tests in 17 suites, 1,540 before: none failed, none skipped. The count of each suite is in
the [test report](../professional-services/TEST_AND_CERTIFICATION_REPORT.md). Two tests moved with their code into
the shared package `projectcharge`; the acceptance check looks for them there.

## 7. Between the services

| Subject | Evidence |
|---|---|
| Ownesto ID | `TestFiveApplicationsGiveFiveIdentifiersAndNoLink`, `TestParallelRegistrationGivesOneIdentifier` |
| Linked accounts, both directions | `TestAccountLinksAcrossServices` |
| Rent, live, leave | `TestCustomerRentalRealProcess` |
| Company lease | `TestCustomerCompanyLeaseRealProcess` |
| Land, six flats, later link, manager | `TestCustomerConstructionRealProcess` |
| Joint buyers and a company | `TestCustomerBuyersRealProcess` |
| Stay, race and refund | `TestCustomerStayRealProcess` |
| Fraud, ended proof, disputed claim | `TestCustomerProtectionRealProcess` |

These start the real programs with their own databases, message broker and gateway. Outside
providers are labelled doubles. All scenarios A–P and AT01–AT09: [21](21-END-TO-END-JOURNEYS.md).

## 8. Workflows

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

## 9. Images

The Images workflow built and scanned eleven images and added a parts list (SBOM) to each; the
SHA-256 of the list is `412fdc33396b94e3f9a3a3e6c1a6abb0ea8b83a316394a7221c4b1ab53d1d557`. They were pushed to the registry of the project and used
nowhere.

## 10. Monitoring

90 alert rules: 76 for all services, 57 before, and 14 of Professional Services. 17 are for the customer side ([23](23-PERFORMANCE-AND-RESILIENCE.md)), with
tests in the Contracts workflow. They need a server and an address before they reach anybody.

Under load: search p95 712 ms at 205 requests a second, dashboard p95 153 ms, no errors, with
100,001 places on one shared four-core machine. This says nothing about real servers.

## 11. What waits for others

| | Number |
|---|---:|
| An ability somebody else must offer | 46 |
| An account or key | 12 |
| A server | 5 |
| Deferred by the owner (Centralized Admin, CosmicForge AI, frontend) | 8 |

Each with its reason, the step and who takes it: [24](24-EXTERNAL-ACTIVATION-REGISTER.md) and
[27](27-REMAINING-GAPS.md). The most important:

- A sandbox merchant and key of CosmicForge Pay, then permission for real money.
- Accounts and keys for email (Resend) and SMS (Termii). Without one of them nobody can sign in.
- Providers for identity, face and company checks; until then staff check papers. A staff check
  is never shown as a confirmation of a public registry.
- Contracts with finance, insurance, lock and meter partners; a published call contract of CF Meet.
- A server, domains and the release decision ([26](26-STAGING-DEPLOYMENT-RUNBOOK.md)).

## 12. Internal gaps

None is known: 0 rows of the register say `INTERNAL_GAP_REMAINS`. Known limits that are no gap of the
specification:

- Who takes over a company's deal starts a new conversation with the seller; the old one
  belongs to the colleague who wrote it.
- Rent is not taken automatically. Every payment needs the customer's own confirmation.
- PDF files carry their mark as an overlay; pictures carry it in the image.
- Works on a Marketplace screen, biometrics, voice input, offline use and translations belong to
  the application ([25](25-FRONTEND-HANDOFF.md)).
- The web page `apps/marketplace/web/src/Buyer.jsx` still asks for a password that no longer
  exists.
