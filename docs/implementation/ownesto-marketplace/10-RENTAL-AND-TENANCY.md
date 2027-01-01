# Renting and living

`GET /transactions` lists everything a customer has begun, with `next_actions`. An app shows
those actions and does not work out rules itself.

| Step | Operation | Decided by |
|---|---|---|
| Ask, view | `POST /inquiries`, `/viewings`, answers under `/transactions/{id}/actions` | Owner, company or manager |
| Apply | `POST /applications` (a draft nobody sees), `…/submit` | The owner side; each named person agrees first |
| Offer, lease, sign | actions of the offer and the agreement | Both sides; the signed version is fixed by its digest |
| Pay | `GET, POST /transactions/{id}/payment` | The agreement; the payment service says what arrived |
| Move in | condition report, keys (`/access`) | Both sides |
| Live | `/resident-issues`, `/utilities`, `/utility-bills`, `/works-permissions`, `/conversations` | The owner side, the manager, the artisan |
| Somebody leaves or joins | `/occupancy-changes`, `/withdraw`, `/agree` | The holder approves in their workspace (`/workspaces/{id}/occupancy-changes`), which writes the addendum; who joins agrees to exactly that text. They must be an active member of a group of the tenant. The tenancy, rent and deposit stay with who signed |
| Renew, give notice, move out | actions of the tenancy | Rules of the agreement |
| Deposit | the settlement after the inspection; the tenant can challenge each deduction | Both sides, then a refund by the payment service |

The lease is complete only after the deposit is settled
(`DEPOSIT_SETTLEMENT_PENDING` until then).

## Groups

A household, a couple, a delegation or a company (`/groups`). Each member has named
permissions; the documents of one applicant are never shown to another. Costs are divided to
the last unit. A manager of the group cannot leave it without one.

## Companies

A lease for a company needs a group whose company is verified and a member who may sign. The
landlord sees company, representative and authority. Letters of intent, terms, approvals,
service charge, fit-out and renewal use the existing commercial records of the landlord. When a
colleague leaves, `POST /groups/{id}/handovers` passes the deal to another one, who must agree;
the landlord keeps the same customer and learns who signs.

## Limits

Rent cannot be collected by itself every month: the payment provider offers no mandate to us
yet. Reminders, payment pages, arrears, approved late fees and statements work.
