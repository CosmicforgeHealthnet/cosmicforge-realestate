# System audit

Baseline: staging commit `ad4f7de`, the last certified state before this work. The
whole repository was read again, including the archived origins, contracts, stacks and
workflows. Findings that could be repaired here were repaired.

## Found and repaired

| Finding | Consequence | Repair | Evidence |
|---|---|---|---|
| Every service signed people in with a password | Contrary to the product rule | Codes by email or phone in every service; hashes removed by forward migrations | `TestPasswordlessMigrationKeepsEveryAccount`, `TestBusinessPasswordlessMigrationKeepsEveryCompany`, [ADR-0016](../../adr/0016-one-passwordless-identity.md) |
| Personal and company work needed separate registrations | Two identities for one person | One Property Operations identity; companies are created, joined and switched from it | `TestOneIdentityCreatesCompaniesAndChangesContacts`, `TestOneIdentityAdoptsAnEarlierCompanySignIn` |
| Losing email and phone meant losing the account | No way back | Recovery through the Verification Service, a waiting period and notice to the old contact | `TestAccountRecoveryAcrossServices`, [ADR-0018](../../adr/0018-account-recovery-by-identity-check.md) |
| Access tokens of an ended session worked until they expired | Up to 15 minutes of access after sign-out | Session checked on each request | `TestLogoutRemoteRevocationAndIDOR` |
| Administration covered few services | Staff could not act on most records | 151 lists and 90 operations over all services, through each owner's own routes | `TestAdministrationAcrossServices`, `TestEveryAdministrativeOperation`, [ADMINISTRATION.md](../../architecture/ADMINISTRATION.md) |
| A company held by the platform could reactivate itself | Enforcement could be undone | A hold only the platform lifts | `TestPlatformHoldOfACompany`, `TestPlatformHoldOfAListing` |
| A listing stayed public after its proof of ownership ended | Unproven property on the market | The listing leaves when the proof does | `TestOwnerListingLeavesWithItsProof` |
| A paused listing returned without the identity check | Publication rule could be avoided | The check runs again | `TestOwnerStaleListingNeedsIdentityToReturn` |
| A hanging Redis held every gateway request for seconds | One dependency slowed everything | A quarter of a second, then a budget in each replica | `TestStalledRedisKeepsABudgetPerReplica` |
| An administrator could record a manager-fee refund that never happened | Books without money | Recorded only when Payment confirms it | `TestPMJ15ManagerFeeRefundedToOwnerRealProcess` |
| Approved artisans could not take repairs once self-registration was off, as in staging | No repair could be sourced from the platform | The approval of the company opens repairs; its loss closes new ones and keeps unfinished ones | `TestApprovedArtisanTakesOwnerWork`, `TestVendorArtisanPublicRouteCompatibility` |
| Building models of up to 500 MB passed the upload rules but not the scanner's default limit | Large drawings always rejected after deployment | Limits set in both stacks; a file the scanner cannot read completely is refused, not called clean | `infrastructure/docker/staging/docker-compose.yml` |
| The production stack had four of eleven services | Production could not have been deployed | Written from the staging stack and checked on every push | `scripts/ci/production_stack.py --check` |
| The promotion workflow asks for twelve images and the evidence of the old layout; eleven images exist | Promotion to production stops with an error | **Kept closed on purpose.** The [topology review](../property-operations-consolidation/staging-topology-review.md) reserves this change for a separate release decision. Commits `6efbd0b` and `232aa77` had changed it without that decision; the change was withdrawn and nothing was promoted | `.github/workflows/promote.yml` |
| Tests of the company router, event names and database boundary were left behind when the services were joined | A regression there could pass unseen | Written again for the joined service, for owners and companies | `TestRouterHealthAndUnimplementedRoutes`, `TestOriginRefusesAnotherDatabase`, `TestOwnerOriginRefusesAnotherDatabase`, `TestOriginSettingsCannotNameADatabase` |
| Payment had a fixed database pool | It could not be fitted to the server | `DB_MAX_CONNS` as in the other services | `TestPlatformMixedLoadRealProcess` |
| Nothing kept an outside provider inside the service that owns it | A second payment, file or AI client could appear unnoticed | A scan of the source on every push | `scripts/closure/boundaries.py` |
| Nobody could appoint the first administrator except by editing the database | An installation without a safe start | `migrate first-supervisor`, once, recorded | `TestFirstSupervisorIsAppointedOnce` |
| CosmicForge Pay had gained checkout, lookup and callbacks since its adapter was written | A payer had no page to pay on | The adapter uses them; a refund counts only when carried out | `TestCosmicForgePayAdapter`, `TestCosmicForgePaySignatureVector` |
| 86 Owner and Company requirement groups named no test | Claims without proof | Code, routes, behaviour tests and refusal tests named and checked by a program | [REQUIREMENTS_REGISTER.md](REQUIREMENTS_REGISTER.md) |

## Kept as it was

- Four user types besides Property Operations keep their own accounts: marketplace
  customer, property manager, vendor and artisan, professional. Staff have theirs.
  One email address in two of them is still two accounts; nothing links them alone.
- `archive/` holds the two former property services for regression and migration
  proof. No image is built from it and no stack starts it.
- `vendor-artisan-service` keeps `artisan-service` as its name in tokens and calls.
- The earlier paths under `/api/v1/owner`, `/api/v1/business` and `/api/v1/artisan`
  still answer.

## Known limits

These are not hidden behind the verdict of the acceptance report.

- `apps/` belongs to the frontend work. The Flutter and web clients there still have
  the earlier password screens and cannot sign in until they use the new steps.
- The import of the two former property databases was rehearsed on PostgreSQL 18
  before passwords were removed. The scripts still sign in the old way. A cutover of
  existing data needs that rehearsal again, on PostgreSQL 18. A new installation does
  not need the import.
- People who only ever had a company sign-in and lost both contacts and second factor
  have no personal identity to check against; an administrator handles them.
- No outside penetration test was made.
