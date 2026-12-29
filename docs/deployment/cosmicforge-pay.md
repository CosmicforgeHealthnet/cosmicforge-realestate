# Payments through CosmicForge Pay

CosmicForge Pay is the payment gateway of Real Estate. The Payment Service stays in charge of every amount, approval, allocation, refund and receipt; CosmicForge Pay takes and sends the money. No Paystack account is needed. The Paystack adapter stays in the code for installations that already use it, and nothing starts it unless `PAYMENT_PROVIDER_CONFIG` names it.

CosmicForge Pay is **sandbox only** today, so this guide is for its sandbox. No real money can move. Payment also refuses to start with any `PAYMENT_LIVE_*` switch on.

## What is connected

| Need | CosmicForge Pay | Here |
|---|---|---|
| Collect a payment | Hosted checkout, card or bank transfer | Connected |
| Close a checkout nobody paid | `POST .../checkout-sessions/{id}/cancel` | Connected in the adapter; a closed or expired checkout ends the payment as failed |
| Learn a result | Lookup by our reference, signed callback | Connected; a callback only says when to look |
| Refund, partial refund | Asked for here, approved by a person there | Connected |
| Check a bank account | Name of the holder; made-up accounts in the sandbox | Connected in the adapter |
| Payout destinations | Recipients | Connected; Payment binds one only after Verification has confirmed it |
| Payouts | Asked for here, approved by a person there | Connected; off until `TRANSFER` is approved in the settings |
| Settlements and balance | Batches with their payments and fees, available balance | Connected, read only |
| Disputes | Read back after a callback | Connected; only a lost dispute takes money back |

Approval at CosmicForge Pay is never booked as money that moved. Payment waits for `succeeded`.

## What CosmicForge Pay still has to offer

These are dependencies on the CosmicForge Pay project (`cosmicforge-ledger-engine`). Payment refuses each of them today instead of working around it.

| # | Missing there | Effect here until then |
|---|---|---|
| 1 | Live mode, with its licences and provider | No real payments through any part of this system |
| 2 | Carrying out approved refunds and payouts in the released version. It works on the unmerged branch `fix/refund-payout-execution` (pull request 17) | A refund or payout stays "being processed" after approval |
| 3 | Money that stays at CosmicForge Pay after settlement so that payouts can use it (custody, or a balance that can be topped up). Settling pays everything to the merchant's bank | Payment cannot prove cash behind a settled payment and refuses to fund allocations from it (`UNBACKED_SETTLEMENT`). Payouts of settled money are then made and recorded by hand |
| 4 | Safeguarding of deposits and milestone money | Payment keeps the books; it claims no custody |
| 5 | Virtual accounts for each customer | Not offered |
| 6 | Currencies other than NGN | Only NGN amounts can be paid |
| 7 | Direct debit mandates | Recurring rent is paid by hand each time |
| 8 | Our intent number on listed payments | Payment looks up the checkout of each payment in a batch, one request each |

Saved cards exist there. Payment does not use them because its own specification defers charging without the payer present.

## 1. At CosmicForge Pay

1. The owner of the merchant creates an application and a **secret key** for a server. The key can ask for payments, refunds and payouts, and cannot approve them.
2. Add a callback endpoint: `https://API-HOST/webhooks/v1/cosmicforge-pay/ACCOUNT_ID/callbacks`. `ACCOUNT_ID` is the `provider_account_id` chosen below.
3. Subscribe it to `payment.succeeded`, `payment.failed`, `checkout.expired`, `refund.succeeded`, `refund.failed`, `payout.succeeded`, `payout.failed` and `dispute.updated`, and to nothing else. Copy the signing secret.
4. Name the people who approve refunds and payouts there. Without them both wait forever.

## 2. Settings

In `${SECRETS_DIR}/payment-service.env` (mode 0600, never in Git):

| Setting | Value |
|---|---|
| `COSMICFORGE_PAY_BASE_URL` | HTTPS address of the sandbox API |
| `COSMICFORGE_PAY_RETURN_URL` | HTTPS address in the app that payers come back to |
| `COSMICFORGE_PAY_TOKEN` | the secret key |
| `COSMICFORGE_PAY_WEBHOOK_SECRET` | the signing secret |
| `PAYMENT_PROVIDER_CONFIG` | one line, from the example in `infrastructure/docker/service-env/payment-service.env.example` |

In the example, replace the two IDs with new UUIDv7 values, `merchant_ref` with the tenant ID at CosmicForge Pay, and the entity, categories and limits with approved ones. `approval_ref` names the approval on file.

Payouts are left out of the example. To test them in the sandbox, add `"TRANSFER"` to `capabilities` and set `payout_approved`, `payout_approval_ref` and `payout_fee_approved`.

In `${SECRETS_DIR}/api-gateway.env`, add `cosmicforge-pay=payment-service` to `GATEWAY_WEBHOOK_ROUTES`.

## 3. Check it

1. Make one payment and pay it on the hosted page. It becomes `VERIFIED_SUCCESS` once.
2. Leave a second checkout unpaid until it expires. It becomes `VERIFIED_FAILURE`.
3. Stop the Payment worker, pay a third one, start the worker again. One receipt, not two.
4. Ask for a partial refund and approve it at CosmicForge Pay. With the released version it stays in progress; see row 2 above.
5. Open a dispute in the sandbox. It appears as a failed callback for an operator, and takes money back only if it is lost.

To go back, set `PAYMENT_PROVIDER_CONFIG=[]` and restart. New payments then answer that no provider is available. Open ones keep their state.

## Changing keys

Replace the secret and restart the API and the worker. CosmicForge Pay signs callbacks with the old and the new secret for 24 hours. Payout destinations are recognised by a hash made with the key, so asking for the same destination after a change makes a second, equal recipient there. Bound destinations are not affected.

## Tests

`go test ./tests/integration -run CosmicForgePay` in `services/payment-service` runs against a labelled local double. The same tests passed on 29 December 2026 against the product's own sandbox code, run locally, in the released staging version (`fee5836`) and in the unmerged one (`8bf1efc`), with a real secret key made there. A callback sent over the internet waits for a staging server, because CosmicForge Pay delivers to public addresses only.
