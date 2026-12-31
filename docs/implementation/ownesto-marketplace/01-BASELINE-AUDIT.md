# Baseline audit

Audited commit: `ed700c3d193c36700dd87d6d9a4df7debf3a7102` on `staging`, 30 December
2026. The system before it was certified at `53653bd` with 1,242 requirements and 1,540
tests. That certification had set the Customer backend aside as an assignment of its
own; this is that assignment.

## What existed

| Area | Found | Decision |
|---|---|---|
| Customer accounts | Sign-in by code, sessions, recovery by identity check, account holds | Reused unchanged |
| Public operations | 311, listed in [baseline-operations.txt](baseline-operations.txt) | All kept, none renamed or removed |
| Goods, custom orders, equipment hire, artisan jobs, warranties | Complete journeys with Vendor and Artisan | Reused |
| Professional services for clients | Complete, through signed calls | Reused; customer projects added as a new source |
| Private short stays | Booking and payment for listings of private owners | Extended with search by nights, stay desk and reviews |
| Hotel supply of companies | A receiver of rooms and rates, no customer search | Extended |
| Homes, offices, land, developments | Private listings readable; no common search, no companies | New |
| Viewings, applications, leases, purchases | Existed for owners and companies; customers had no way in | New customer side over the existing records |
| Property passport | Professional records linked to a property | Extended with title review, cases, purchases and claims |
| Sale transfer | Needed an owner account of the buyer | Extended: a purchase is kept for a buyer without one |
| Construction | Projects of owners and companies only | New: projects of a customer, over the same contracts, inspections and money rules |
| Ownesto ID, linked accounts | Missing in all five applications | New |

## What was wrong and is corrected

- A customer could only buy with an owner account. The purchase now exists without one.
- Company offers for sale, lease and off-plan had no public statement. Companies now
  publish offers with a proof and a review.
- The proof of a listing was looked at once. It is now looked at before each commitment
  and listings stop when it ends.
- A payment page that the customer left without a provider notice was only noticed by
  the customer. The payment service now asks the provider about opened pages.
- The old web client in `apps/marketplace/web/src/Buyer.jsx` still speaks of passwords.
  Frontends belong to another assignment; the handoff says what to replace.

## How the audit was made

Operations, tables, events and tests were taken from the contracts, migrations and
sources of the commit, not from older reports. The numbers of today are in
[18-API-COVERAGE.csv](18-API-COVERAGE.csv): `at_baseline` marks what existed, and
`answered_in_tests` what a test really called.
