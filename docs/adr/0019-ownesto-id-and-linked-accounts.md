# ADR-0019: One Ownesto ID per account, and links that both people agree to

Status: accepted

## Context

A person may have an account in each Ownesto application: Marketplace, Property
Operations, Property Manager, Professional Services and Vendor & Artisan. Every
application keeps its own accounts, sessions and database (ADR-0016). People need a
public name for an account, and a way to say "these two accounts are mine" without
any application learning who else has an account.

## Decision

**One registry.** `verification-service` keeps the only registry of Ownesto IDs and
links (`ownesto_*` tables). It already is the neutral place that every application
asks about identity. No application writes another one's database.

**The Ownesto ID** has ten characters from `A–H J–N P–Z 2–9`, at least one letter and
one digit, drawn at random. It is unique over all applications, never changes and is
never given to anybody else, also after the account closes. It is public and is
never accepted as proof of anything. Administration staff have none.

**Reporting.** A trigger marks a row in the application's `ownesto_profiles` in the
transaction that opens or changes an account. The application reports it at once when
the person looks, otherwise its worker does within seconds and keeps trying. Accounts
from before the migration are reported the same way. A late report never overwrites
a newer one.

**Finding an account.** By Ownesto ID, confirmed email address or confirmed phone
number. The registry keeps only keyed digests of the last two (`OWNESTO_LOOKUP_KEY`). A person
may search by their own confirmed contact, or by one they prove with a code. The answer
is the same whether or not an account was found. A match never links anything.

**Linking.** One account asks, with a purpose and named scopes. The other sees exactly
that in its own application and approves or refuses within ten minutes. Asking,
approving and restoring need a confirmation of the person from the last 15
minutes. An approval names the hash of what was shown. Links hold for two accounts
and are not passed on: A–B and B–C never make A–C.

**Afterwards** both sides are told in the application, by email and by SMS. The
application that owns the recipient sends the message, since only it knows the address.
Each message keeps an honest state: `SENT` means a provider took it, `DELIVERED` needs
a receipt, `UNAVAILABLE` says that there is no confirmed address or no channel.

**Ending.** Either side can revoke. Either side can report: sharing stops at once and
staff clear or end the link. A suspended account suspends its links and a closed one
ends them. When the verified names of two accounts do not agree, the link shares nothing
until staff looked at it. The consent history is append-only.

## Consequences

- A link opens only the named scopes, and the service that owns the data still checks
  its own rules. It never proves ownership of a property and never signs anybody in.
- `OWNESTO_LOOKUP_KEY` must not change: a new value hides accounts from email and phone
  search until they are reported again.
- When the registry is away, everything else works; new IDs show as `PENDING`.
- The operations and shapes are the same in all five applications
  (`shared/go/domainkit/account_link_routes.go`, `scripts/contracts/account_links.py`).
