# Security audit

An internal engineering audit of the source, the contracts and the running services.
It is not an outside penetration test.

| Area | How it works | Tests that it holds |
|---|---|---|
| Sign-in | Codes are stored as hashes, expire, work once and allow few attempts. The answer is the same for known and unknown addresses | `TestCodesAreLimitedAndExpire`, `TestSignInAnswersAlikeForEveryAddress` |
| Second factor | Needed for sensitive acts, fresh within minutes, codes not reusable | `TestPSSECActorAndServiceBoundary`, `TestStaffAdministration` |
| Sessions | Refresh tokens rotate; reuse ends the family; an ended session stops its access token at once | `TestAccessTokenValidation`, `TestLogoutRemoteRevocationAndIDOR` |
| Tokens | Ed25519, issuer per service, one audience; a token of one product opens no other | `TestTokenRejections`, `TestVerifierRejections` |
| Roles and resources | Checked in the service at the record, not only at the gateway | `TestRolesAndPermissions`, `TestStaffScopeGrantsAndImmediateRevocation` |
| Tenants, records by number | A foreign record is "not found" | `TestCrossServiceTenantIsolationAndConcurrentInventory`, `TestHTTPAuthenticationAndOwnership` |
| Service calls | Signed, addressed, short-lived, replay refused; internal paths are not on the gateway | `TestPMGatewayForgedTokensAndMassAssignmentRealProcess`, `TestBusinessSupplyWebhookExplicitRegistrationAndInternalIsolation` |
| Input | Unknown fields and oversized bodies refused; values reach the database as parameters only, and the few composed statements take table and column names from fixed lists in the code | `TestDecodeJSON`, `TestMaxBody` |
| Callbacks in | Signature over the raw body, time window, once per event | `TestDurableWebhookRecoveryAndReplay`, `TestPartnerWebhookSignedDeliveryFilteringTenantIsolationAndRotation` |
| Callbacks out | Private, local and redirected addresses refused at creation and at each call | `TestPartnerWebhookUnsafeDestinationsRejectedAtCreateVerifyAndDial` |
| Limits | Per route and caller, shared by the replicas, kept in each replica when Redis is away | `TestRateLimiting`, `TestStalledRedisKeepsABudgetPerReplica` |
| Files | Type by content, checksum, malware scan, private by default, links of minutes | `TestScanRejections`, `TestCaseEvidenceAccess` |
| Money | Approval bound to amount and purpose; a second person where the financial policy asks for one; journals cannot be changed | `TestMoneyNeedsASecondPerson`, `TestLedgerInvariantsImmutableAndReversal` |
| Administration | Exact permissions; suspended staff lose access at once; nobody raises their own rights | `TestStaffAdministration`, `TestAdministrationAcrossServices` |
| Audit | Append-only for the program's own database role | `TestRecordAndAppendOnly` |
| Secrets | Read from files or the environment, never printed; history and tree scanned | `TestSecretNeverPrints`, `TestSecretsRedacted`, gitleaks |
| Dependencies, images | govulncheck per module, Trivy per image and for configuration, on every push and weekly | Security and Images workflows |

Repairs made by this audit are in [SYSTEM_AUDIT.md](SYSTEM_AUDIT.md). The threat models
and detailed reviews: [Property Operations](../property-operations-consolidation/security-and-load-results.md),
[Professional](../professional-services/THREAT_MODEL.md),
[Vendor and Artisan](../vendor-artisan/security-and-privacy.md),
[Company](../business-operations-section-21-security.md),
[Payment](../../product/payments/ARCHITECTURE_AND_AUTHORIZATION.md).

## Open risks

| Risk | Owner |
|---|---|
| No independent penetration test | Before production: the operator |
| A phone number can be taken over by exchanging the SIM card. Sensitive acts ask for the second factor, and SMS is off today | Operator: prefer an authenticator for staff and companies |
| The people who hold a database administrator's password can change audit rows | Operator: separate roles, log shipping |
| A copy of a file already downloaded cannot be recalled | Accepted; downloads are recorded |
| Archived programs import an old password library; they are not built into any image | Accepted; checked by `boundaries.py` |
