# Security and privacy, tested again

Tested by our own automated tests. **No independent penetration test has taken place.**

| Subject | What was tried | Test |
|---|---|---|
| Other people's records | A second customer asks for the records, files, refunds, groups, orders and conversations of the first: `404` | every customer journey, `TestCrossServiceTenantIsolationAndConcurrentInventory` |
| Organisations | A verified second company reads and changes nothing of the first | `TestCrossServiceTenantIsolationAndConcurrentInventory` |
| Tokens of another application, forged tokens, fields nobody may set | Refused | `TestPMGatewayForgedTokensAndMassAssignmentRealProcess`, `TestServiceAuthentication`, `TestCallerAllowList` |
| Roles | A lender, adviser, heir, resident or group member sees what was opened to them and nothing else; an ended role sees nothing | `TestCustomerDailyLifeRealProcess`, `TestMarketGroupsShareOnlyWhatTheyShould` |
| Who lives somewhere | Only the tenant who signed asks, only the holder decides, only who joins agrees, and only to the text they read; nobody else sees it, no account number is shown | `TestRoommateIsReplacedWithTheHoldersApproval` |
| Consent | Withdrawn consent ends sharing at once | `TestCustomerDailyLifeRealProcess`, `TestProviderPrivacyClosureRealProcess` |
| Sessions | One device, one chosen device or all are signed out; a used refresh token ends its session | `TestSigningOutEndsOneDeviceOrAll`, `TestCustomerDailyLifeRealProcess` |
| Codes | Wrong, old, used, too many, too soon | `TestAccountRecoveryIsGuarded`, `TestStepUpConfirmsAnOlderSession`, shared account tests |
| Whether somebody has an account | The same answer either way | `TestLookupsRevealNothing`, `TestAccountRecoveryRevealsNothing` |
| Linking | A report suspends the link; restoring it too early is refused, and it brings back no revoked right | `TestAccountLinksAcrossServices` |
| Limits on calls | Shared between gateways, also when Redis comes back | gateway `ratelimit` tests |
| Files | Wrong type, wrong checksum, infected, foreign; short links | `TestScanRejections`, `TestAccessControl` |
| Inner details | Answers and logs show no SQL, address or secret; inner routes do not exist outside | `TestUnknownErrorsMapToInternal`, `TestOpenAndInvalidURLNotLeaked`, `TestSecretsRedacted`, `TestInternalRoutesNeverExposed` |
| Production settings | Every program refuses to start with missing or weak settings, and starts with the examples; doubles do not exist in normal builds | `TestProductionConfigurationStarts`, `TestCarrierFixtureIsolationOfInsurer` |

## Found and corrected

- The refund of a project payment showed who got which part and who approved it ([32](32-BACKEND-CORRECTIONS.md), 11).
- Professional commitments accepted an old sign-in (1).
- Signing out was all or nothing, and a stolen phone could not be signed out alone (13).
- A sign-in on a new device was not announced (15).

## Scans

| Scan | Result |
|---|---|
| `govulncheck` over every Go module | nothing found in code that is called |
| `gitleaks` over the repository | nothing found |
| Security workflow on the certified commit | [39](39-FINAL-API-CERTIFICATION.md) |
| Images workflow: every image is scanned and has a parts list | [39](39-FINAL-API-CERTIFICATION.md) |

## What others have to do

An independent penetration test before the service opens to the public, on the real servers.
