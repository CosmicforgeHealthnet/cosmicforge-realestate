# Payments

All money goes through `payment-service` and CosmicForge Pay. Marketplace stores no card, bank
or provider data. Amounts are integers in minor units of one currency.

## A bill

1. The agreement in Property Operations says what is due, to whom and in which parts.
2. `GET /transactions/{id}/payment` shows it. `payable: false` comes with a reason.
3. `POST` with the amount that was shown opens the one payment of this bill. A changed amount
   is refused (`AMOUNT_CHANGED`).
4. The customer pays on the provider's page and may lose the connection there. The provider's
   notice, or our own question to the provider about opened pages, brings the result.
5. The payment service divides the money by the approved policy, holds what a condition
   protects and releases it when the condition is proved.
6. The owner's or company's record is settled from the same fact. Only then does the bill say
   `RECEIVED`.

## When something is odd

| Case | What happens |
|---|---|
| The page is opened twice, two devices pay | One payment for one bill; a second collection goes to reconciliation |
| The notice comes twice or late | Counted once |
| The card is refused or the page expires | The bill says `FAILED` and can be paid again on a new page. The old attempt stays on record; money that still arrives for it is an exception for staff |
| The hold ended before the money came | Review: confirm if still free, otherwise refund |
| The outcome is unknown | `UNDER_REVIEW`; no new attempt before it is known |
| A refund | Returns to the instrument that paid; the state follows the provider |
| A chargeback | The balance of the receiver is reduced or becomes a debt |

`/payments/statement` shows payments, refunds and what is held, with the time of the facts.

## Policies

Money needs an active policy for the key, or `NO_ELIGIBLE_PROVIDER` or a policy error results.

| Sold | Policy keys |
|---|---|
| Homes | `RESIDENTIAL_INITIAL`, `RESIDENTIAL_SUBSEQUENT`, `TENANCY_RENEWAL`, `RESIDENTIAL_DEPOSIT` |
| Commercial, land lease | `COMMERCIAL_LEASE`, `LAND_LEASE` |
| Purchases | `PROPERTY_PURCHASE`, `LAND_PURCHASE`, `OFF_PLAN` |
| Private short stays | `SHORT_LET` |

Each key allows only its own release conditions, for example `LAND_PURCHASE`: survey, title,
encumbrance, possession, closing. The categories and the highest amount of the provider account
must include them. [24](24-EXTERNAL-ACTIVATION-REGISTER.md) has the list for the activation.

Real money stays off: live operations refuse to start without the separate approval.
