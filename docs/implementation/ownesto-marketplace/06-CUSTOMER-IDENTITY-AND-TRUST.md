# Customer identity and trust passport

## Signing in

As before: a code to a confirmed email address or phone number. No passwords, no outside
sign-in. A step that binds, pays, shares or closes needs a sign-in or code from the last 15
minutes (`STEP_UP_REQUIRED` otherwise). One code a minute per address, and a limited number
per hour, so an app should ask once for several steps.

A lost contact is replaced after an identity check that a person decides. Until then the
account is guarded: no payment, no new link, no change of the payout side.

## Trust passport

`/trust-passport` is a wallet of statements. Each has a kind, a source, an optional document,
an expiry and a state. Nothing counts as verified because the customer said so:

| Kind | Who confirms |
|---|---|
| Identity | Verification only |
| Income, employment, funds, other evidence | A reviewer, who says what was looked at |
| Reference | The referee, once, through a link; the customer may challenge it |
| Rental and payment history | Computed from finished records and payments, not writable |

- `GET` says what is missing for a journey.
- A share names the recipient, the purpose, exactly which items and until when. Ending it
  ends access at once, also to files already listed. Every opening is recorded for the customer.
- Pictures and scanned pages are handed over with the recipient's mark in the picture. For a
  PDF the reference is shown over it; the file itself is not changed (`marked: false`).
- A refusal can be appealed; somebody else decides the appeal.
- There is no score. The lists for owners show facts with their source.

## Company representatives

A person speaks for a company only through a group whose company was verified, with the
permission `SIGN` for that person. The limit and the end of the authority are part of it. See
[10](10-RENTAL-AND-TENANCY.md#companies).

## Not available

A provider for government registers, liveness and face comparison is not chosen. Decisions are
made by a person and say so (`basis`), see [24](24-EXTERNAL-ACTIVATION-REGISTER.md).
