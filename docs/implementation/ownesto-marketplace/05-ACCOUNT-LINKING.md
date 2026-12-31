# Linked accounts

The operations are the same in all five applications, under each one's prefix:

| Operation | Meaning |
|---|---|
| `GET /me/ownesto-id` | My ID, or `PENDING` |
| `POST /link-requests` | Ask another account, found by Ownesto ID, email or phone |
| `POST /link-requests/contact-codes`, `…/verify` | Prove another contact of mine with a code before searching by it |
| `GET /link-requests` | Asked of me and by me |
| `POST /link-requests/{id}/{approve, reject, cancel, report}` | Answer |
| `GET /account-links`, `/account-links/history`, `/account-links/notices` | Links in force, everything that happened, and the messages with their state |
| `POST /account-links/{id}/{revoke, report, restore}` | End, report, or ask to go on after a suspension |

## Rules

- The answer to a search is the same whether an account exists or not. A matching email or
  phone number suggests nothing and links nothing.
- The request names the purpose and the scopes. The other person sees exactly this in their
  own application, never in an email. The approval names the hash of what was shown; a
  changed scope needs a new request.
- Asking and approving need a sign-in or a code from the last 15 minutes. A request ends
  after ten minutes. Two requests in opposite directions become one, and both still agree.
- No link to oneself, within one application, or twice for one pair.
- A link connects two accounts. A–B and B–C never make A–C.
- Limits per account, target and device, with a cool-down and a block after a report.

## Afterwards

Both sides are told in the application, by email and by SMS: six messages, each once. Each
keeps an honest state: `QUEUED`, `SENT` (a provider took it), `DELIVERED` (a receipt came),
`FAILED`, `UNAVAILABLE` (no confirmed address or no channel). A failed SMS never links again.

Either side can revoke, and the scopes stop at that moment. A report suspends the link until
staff decided. Staff can end or restore a link and cannot approve one for a person. When the
verified names of the two accounts differ, the link shares nothing until staff looked at it.

## What a link opens

Only its scopes, and the service that owns the data still applies its own rules. For
`PURCHASES`, Property Operations may list the purchases that the customer agreed to share,
see [08](08-OWNERSHIP-AND-PROPERTY-CONTINUITY.md). Ending a link stops new sharing. Ownership
that was approved on its own evidence stays.
