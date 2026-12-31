# Architecture

## Who decides about what

| Service | Decides |
|---|---|
| `marketplace-service` | Customer accounts, profile, preferences, saved places and searches, drafts of applications, groups, trust passport, cases, settings, rewards, the search index |
| `property-operations-service` | Properties, owners, listings, viewings, applications, leases, sales, purchases, claims, legal review, customer projects, access to places, conversations, reviews |
| `payment-service` | Every amount, payment, refund, deposit and payout |
| `verification-service` | Identity, licences, Ownesto IDs and links |
| `professional-services-service` | Professionals, mandates, reports, contracts and inspections of projects |
| `vendor-artisan-service` | Goods, orders, equipment, jobs, installed products, warranties |
| `property-manager-service` | Mandates of managers |
| `media-document-service`, `notification-service`, `admin-service` | Files; messages; the desks of staff |

The six applications stay separate. Each service reads only its own database. There is
no second Customer service: the customer side is `marketplace-service`.

## Four rules

**The source decides.** Marketplace keeps a *record* for each transaction: a copy of what
the source last said, for lists, tasks and the calendar. A command goes to the source as
a signed call with the customer's identity; the answer replaces the copy. When the source
is away, the list still opens and says that it may be old, and a command fails with `503`
without having done anything.

**Look again before a commitment.** The search answers from an index. A request, an offer,
an application or a booking reads the listing and its proof again at the source first.

**No transaction is open during a call.** A command is noted first, then the other service
is asked, then the result is stored. The same `Idempotency-Key` returns the same answer.

**Money is a fact of the payment service.** A lease, a sale or a project names what is due.
The payment service says what arrived. Coming back from a payment page proves nothing.

## Where the code is

`services/marketplace-service/internal/market` holds the customer side added here: one
file per area, and `*_routes.go` with every operation. `internal/customer` holds what
existed before. In `services/property-operations-service/internal`:

| Package | Holds |
|---|---|
| `passport` | Records of a property, legal review, cases, purchases, claims, handover |
| `projects`, `projectpayments` | Building work of customers and its payments |
| `relations` | Conversations, reviews, access to places, progress and remedies of deals |
| `app/customer_*.go` | The signed operations that Marketplace calls |

The two halves for private owners and companies (`origins/owner`, `origins/business`)
got only what the customer side needs: offers, customer records, collections and transfers.

## Decisions

| Decision | Reason |
|---|---|
| Company offers are governed records of the existing company record engine | One approval and history model for companies |
| Ownesto IDs live in Verification (ADR-0019) | A neutral place all five applications already ask |
| A purchase is kept apart from the seller's record | It must outlive the seller's account and wait for a buyer without one |
| The customer's right to build is asked at the moment of each step | A withdrawn permission or a disputed title stops work at once |
| Search order `relevance` uses a stored value (`fullness`) | The first page comes from an index, also with 100,000 places |
