# Security and privacy

| Danger | Answer | Proof |
|---|---|---|
| Guessing whether an account exists | Same answer, same shape for sign-in, links, groups and closure | `TestLookupsRevealNothing`, `TestAccountRecoveryRevealsNothing` |
| Reading another person's record by its ID | Every read asks for account, record and permission; the answer is `404`, not `403` | `TestMarketGroupsShareOnlyWhatTheyShould`, process journeys |
| A role that grows by linking | A link opens named scopes only and is not passed on | `TestLinkingNeedsBothSidesAndTellsBoth` |
| An old session binds something | A sign-in or code from the last 15 minutes for binding steps | `TestStepUpConfirmsAnOlderSession` |
| A stolen or forgotten device | It is listed and signed out alone; a sign-in on a new kind of device is announced by email | `TestSigningOutEndsOneDeviceOrAll`, `TestANewDeviceIsAnnounced` |
| Repeating or changing a request | `Idempotency-Key` with the body's fingerprint; versions on shared records | `TestMarketTransactionsWithAnOwner` |
| A forged internal call | Signed for one receiver, a list of allowed callers, the acting account inside | `TestCallerAllowList`, `TestServiceAuthentication` |
| Files | Checked type, malware scan before use, private store, short links, access asked on every opening | `TestAccessControl`, `TestScanRejections` |
| Position and device data in pictures | Copies are drawn anew without them; the mark is part of the picture | `TestSmallAndMarkedCopies` |
| Secrets and private text in logs | Codes, contacts, documents and tokens are never logged; the secret scan runs on every push | Security workflow |
| Staff decide alone | A second person for appeals and money; every view and decision is recorded | `TestMoneyNeedsASecondPerson` |

**Identity numbers** stay in Verification. Marketplace shows states only.

**Entry codes** of places are stored encrypted, shown on request, and each reading is recorded.

## The customer's rights

`/privacy` shows what is kept and why; `/privacy-requests` asks for a copy, a correction or a
deletion with a date for the answer. The copy names every kind of data and leaves out other
people's. Optional consents can be withdrawn; that ends sharing at once.

`/account-closure-requests` refuses with a list while a lease, a payment, a purchase or a
dispute is open. After the waiting time the account is emptied: contact data, saved things,
documents and shares go. Contracts, payments and safety cases stay for the time the law asks,
under a number. A closed Ownesto ID is never used again.

## For the app

Never store tokens, codes or documents in a place other apps can read. Do not cache answers
marked `private`. Hide the last screen when the app goes to the background; the server cannot.
