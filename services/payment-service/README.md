# payment-service

Type: **shared platform service**  
Database authority: **payment_db**

Shared payment, ledger, refund, payout, settlement and reconciliation authority.

## Non-negotiable boundaries

- This service is the only application service allowed to read/write `payment_db`.
- It must never query another service's database.
- Immediate cross-service needs use authenticated `/internal/v1/*` APIs.
- Durable asynchronous propagation uses versioned events over NATS JetStream with an outbox where state and event publication must be atomic.
- Public/client routes and internal service routes remain separate.
- Service-to-service calls carry calling service identity, request ID, trace ID, and actor/organization context where applicable.
- Deployment packaging uses Docker; Docker is not required for local development.

## Implemented scope

Master blueprint v1.0 Sections 1–14 are extended locally: universal purpose
wallets and role grants, immutable double-entry accounting, accepted quote and
allocation workflows, protected money, manual rent, remedies/refunds, controlled
local internal transfers, authoritative statements/accepted-terms invoices,
independent capability evidence and an actual signed Individual Owner consumer.

The [Sections 11–14 closure](../../docs/product/payments/PAYMENT_SECTIONS_11_14_CLOSURE.md),
[traceability register](../../docs/product/payments/SECTIONS_11_14_TRACEABILITY.md)
and [architecture/operations guide](../../docs/product/payments/SECTIONS_11_14_ARCHITECTURE_AND_OPERATIONS.md)
state the final software scope and external gates. Prior closures remain historical.
Paystack TEST collection/verification and refund submission evidence is preserved;
terminal refunds, merchant transfers/DVAs, staging and lawful custody remain separately
unobserved or blocked. Local fixtures do not establish financial approval.

Live collections, transfers, custody and refunds remain disabled. Customer cash-out,
saved authorization reuse and automatic recurring rent execution remain deferred.
There is no automatic debit worker or raw journal/balance-edit HTTP endpoint.

API: `go run ./cmd/api`; worker: `go run ./cmd/worker`; migration:
`go run ./cmd/migrate up`. Supply owned `DATABASE_URL` and standard service
signing/trusted keys; the worker also requires `NATS_URL`. Provider config may
be `[]`: the service runs without any provider, and Paystack is never required. The API health defaults
to :8080 and worker health to :8081. The independent module and Docker image
build api/worker/migrate binaries.

The [implementation register](../../docs/product/payments/IMPLEMENTATION_COVERAGE.md),
[architecture/auth matrix](../../docs/product/payments/ARCHITECTURE_AND_AUTHORIZATION.md),
[schema](../../docs/product/payments/FINANCIAL_SCHEMA_AND_INVARIANTS.md),
[provider and recovery guide](../../docs/product/payments/PROVIDERS_AND_OPERATIONS.md),
[test evidence](../../docs/product/payments/TEST_EVIDENCE.md),
[external dependencies/handoff](../../docs/product/payments/EXTERNAL_DEPENDENCIES_AND_HANDOFF.md)
and [closure record](../../docs/product/payments/CLOSURE_REPORT.md) state the actual
implemented behavior and certification limits. No real sandbox, staging or
production approval is implied by local passing tests.

## CosmicForge Pay

CosmicForge Pay is the payment gateway. The [activation guide](../../docs/deployment/cosmicforge-pay.md)
has the settings, the checks and what the product still has to offer. The Paystack
adapter is optional.

`provider: "cosmicforge-pay"` in `PAYMENT_PROVIDER_CONFIG` connects to the
CosmicForge Pay core (CUFS, `cosmicforge-ledger-engine`), through
`COSMICFORGE_PAY_BASE_URL`. `merchant_ref` is the merchant's tenant ID,
`credentials_ref` names the variable, or `_FILE`, with its secret API key, and
`webhook_ref` the one with the signing secret of the callback endpoint. Payers
come back to `COSMICFORGE_PAY_RETURN_URL`. Change a key by changing the secret
and restarting the API and worker; the core signs with both callback secrets
for 24 hours.

The adapter uses only what that core serves today, which is sandbox only:

| Need | CosmicForge Pay core 0.1.0 (its `staging` branch) | Here |
|---|---|---|
| Collect a payment | `POST /v1/merchants/{tenant}/checkout-sessions`, idempotent, with a hosted page | connected |
| Learn its result | `GET .../checkout-sessions?reference=` and `GET .../intents/{id}` | connected, by read-back |
| Callbacks | `CosmicForge-Signature`, HMAC-SHA256 with a time | `/webhooks/v1/cosmicforge-pay/{account_id}/callbacks`; each one is read back |
| Refund, partial refund | intent of kind `refund`; a person there approves it | requested and followed; done only when the core reports `succeeded` |
| Close an unpaid checkout | `POST .../checkout-sessions/{id}/cancel` | `CancelCharge` |
| Bank check, payout destination | `POST .../banks/resolve`, `.../recipients` | `VerifyBank`, `CreateRecipient`, `FetchRecipient`; an account number is never logged or used as a reference |
| Payouts | `POST .../payouts`; a person there approves it. Carried out only on an unmerged branch | requested and followed; needs the `TRANSFER` capability with its own approval; paid only when the core reports `succeeded` |
| Settlements, balance | `GET .../settlements/{id}`, its payments, `.../balances` | read only; no proof of custody |
| Disputes | `GET .../disputes/{id}` | only a lost dispute is booked as a reversal |
| Custody, virtual accounts, live mode | not offered | unavailable |

Subscribe the endpoint there to `payment.succeeded`, `payment.failed`,
`checkout.expired`, `refund.succeeded`, `refund.failed`, `payout.succeeded`,
`payout.failed` and `dispute.updated`, and add `cosmicforge-pay=payment-service` to the gateway's
`GATEWAY_WEBHOOK_ROUTES`.

Deposits, instalments, milestones, bookings, invoices, vendor payments,
reconciliation and disputes are kept by this service whatever the provider.
Approving work never pays for it: each payment has its own approval.

The `TestCosmicForgePay…` tests run against a labelled local double. Set
`CF_COSMICFORGE_PAY_URL` and `CF_COSMICFORGE_PAY_TENANT_FILE` (the output of
the core's `seed` command, with a `secret_key` added if there is one) to run them against the real sandbox core.
Add `CF_COSMICFORGE_PAY_APPROVES_ONLY=1` for a version that approves refunds and
payouts without carrying them out. The payout test needs two confirmed payments of
earlier days there, `FUND-30000` and `FUND-2500`.

## Approved project payments

Configure the Payment API with `INDIVIDUAL_OWNER_SERVICE_URL`,
`BUSINESS_OPERATIONS_SERVICE_URL` and `PROPERTY_OPERATIONS_SERVICE_URL`
(projects of Marketplace customers) for the participating origins. The
URLs may resolve to the consolidated host. The original signed service,
payer account and company delegation still have to match. An unconfigured
origin cannot authorize a project payment.

Each installment, deposit, milestone or final payment has its own source
approval. The [internal API](../../contracts/internal/openapi/payment-service.yaml)
accepts this as `project` on a locked quote. Payment rechecks the approval
at collection and uses the existing goods or trade policy. Each order or
booking has one cumulative ceiling across payment modes. An expired or
ambiguous attempt keeps its reservation for reconciliation. Retry with
the original charge and idempotency key.

The source must present separate acceptance evidence before a funded
beneficiary line can be released. A refundable deposit stays on the
payer's segregated liability line. An approved return uses the original
instrument through the existing case and refund review.

An `EXTERNAL` quote cannot create an intent. Signed sources can submit a
transfer reference to `POST /internal/v1/project-external-records` with
`Idempotency-Key` set to `project-external:<quote_id>`. Payment requires
independent proof of final direct settlement, both parties, amount,
currency, approval digest and settlement time. Only the dedicated
`PROJECT_SETTLEMENT_READBACK` test adapter can supply that proof. Without
an approved reader this operation remains unavailable. A verified record
appears in `receipt.external` and never credits a wallet, funds an allocation
or establishes a fee waiver.

Run `go test -p 1 -count=1 -run '^TestProject' ./tests/integration` against
a disposable PostgreSQL test cluster. The tests use signed local origin
fixtures and local financial provider doubles.
