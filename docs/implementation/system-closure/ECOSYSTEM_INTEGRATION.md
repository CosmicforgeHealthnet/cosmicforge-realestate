# CosmicForge ecosystem

The other repositories were read and not changed. Nothing below was invented: where a
product does not offer something yet, the line says so.

| Product | Read at | What Real Estate uses | State |
|---|---|---|---|
| CosmicForge Pay (`cosmicforge-ledger-engine`) | `fee5836`, 25 Dec 2026 (its `staging`; `main` is still `2485608`) and `8bf1efc`, 28 Dec 2026 (unmerged) | Hosted checkout, lookup by our reference, refunds, bank check, payouts, settlements, balance, disputes, signed callbacks | Adapter tested against a labelled double and against both versions of the product's own sandbox core, run locally. Off |
| CF Meet (`cfmeet`) | `59cd00d`, 20 Dec 2026, contract 1.34.0 | Conversations, members, calls, removal | Clients of Property Operations and Professional checked against a pinned part of its contract (`contracts/external/cf-meet`). Off |
| Centralized Admin (`centralize-admin`) | `5bf9f7f`, 5 Nov 2026 | Universal Product Admin Protocol v1 | Prepared behind a switch; future work by instruction |
| CosmicForge AI (`Cosmicforge-AI`) | `4f09c6c`, 22 Dec 2026, API 0.1.0 | Nothing yet. It plans Real Estate for after its first 16 weeks | Future work by instruction; see below |
| CosmicForge Logistics (`karrygo`) | `1eb23a9`, 6 Nov 2026 | Nothing | It has no published contract for other products. Deliveries run through Vendor and Artisan's own transport records |

## CosmicForge Pay

CosmicForge Pay is the payment gateway of Real Estate; no Paystack account is needed.
Payment is the only service that knows any gateway
([README](../../../services/payment-service/README.md#cosmicforge-pay)). Its account
settings choose the gateway, so the other services do not change when it does.

What the payer does: opens the checkout address that Payment returns, pays, and comes
back to the app. Payment then reads the result; the callback only says when to look.
A closed or expired checkout ends as a failed payment. A refund is finished only when
the core has carried it out, not when somebody approved it. The same holds for a payout.

| Missing there | Effect here |
|---|---|
| Live execution: the core is sandbox only | No real money through it |
| Carrying out refunds is on an unmerged branch (`fix/refund-payout-execution`) | With the merged version a refund stays "being processed" |
| Payouts are carried out only on that branch, and a person approves each one | Connected, and equally "being processed" with the merged version |
| Settled money leaves for the merchant's bank; nothing stays to pay beneficiaries from | Allocations cannot be funded from it, so payouts of settled money are made and recorded by hand |
| No custody or virtual accounts, no currency but NGN, no mandates | Not offered |

The full list with its effects is in the
[activation guide](../../deployment/cosmicforge-pay.md#what-cosmicforge-pay-still-has-to-offer).

The tests ran with a secret server key made in the core itself. The core sends callbacks only to public HTTPS addresses: the signature is checked here
with a header made by the core's own signing code, and a delivery over the internet
waits for a staging server.

## CF Meet

Meetings and messages open when a credential and the principals exist. Until then the
work itself goes on and the screen says that the meeting waits. A person who loses
access to the case is removed from the conversation. `scripts/contracts/cf_meet_subset.py`
compares the pinned part with a newer copy of the product.

## Centralized Admin: future integration

Not a blocker: the Admin Service here does the complete work alone. The nine steps to
connect, change keys and disconnect are in
[CENTRALIZED_ADMIN.md](../../architecture/CENTRALIZED_ADMIN.md).

## CosmicForge AI: future integration

Not a blocker: nothing waits for it, and no other AI provider is connected or may be
added (`scripts/closure/boundaries.py`).

Its published way of working is not the one prepared here. An app gets a five-minute
assistant token through its own backend (`POST /v1/auth/token`, an assertion signed with
Ed25519), then talks to the assistant directly, and the platform calls the product's
existing API as that user. The switch in Professional expects something else: one call
that drafts text from excerpts
([contract](../professional-services/EXTERNAL_ACTIVATION_REGISTER.md#contract-that-the-central-ai-service-must-offer)),
which the platform does not offer. **That switch cannot simply be turned on.**

To connect it later:

1. A decision on data protection: what may leave, and how long it stays.
2. The AI team adds Real Estate to its products and registers our public key.
3. Here: a small endpoint for signed-in people that exchanges their session for an
   assistant token. Most of what the platform asks of a product exists already:
   sign-in state, `Idempotency-Key` on writes, an OpenAPI file for each service.
4. Drafting from excerpts: either the platform offers it, or the switch is removed.
5. A joint test in staging, with a hostile document among the sources. A person still
   approves each result.
