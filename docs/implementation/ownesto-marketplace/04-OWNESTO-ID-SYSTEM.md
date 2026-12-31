# Ownesto ID

Decision record: [ADR-0019](../../adr/0019-ownesto-id-and-linked-accounts.md).

- Ten characters from `ABCDEFGHJKLMNPQRSTUVWXYZ23456789`, at least one letter and one
  digit, drawn with the secure generator. Input is trimmed and put in capitals; anything
  else is refused.
- One per account in Marketplace, Property Operations, Property Manager, Professional
  Services and Vendor & Artisan. Roles, companies and workspaces get none, and neither
  does administration staff.
- Never changes, never given to anybody else, also after the account is closed.
- Public. It signs nobody in, receives no money and proves nothing.

## How an account gets one

A trigger marks a row in `ownesto_profiles` of the application inside the transaction that
opens the account. The application reports it to the registry when the person looks at it,
otherwise its worker does. The registry inserts it atomically and draws again on a
collision; repeating the report returns the same ID. Until then `GET /me/ownesto-id` says
`PENDING`, sign-in works and linking is not offered.

Accounts from before the migration are reported the same way, in batches that continue
after a stop. A suspended or closed account changes the state in the registry.

## Tables

In `verification_db`: `ownesto_accounts`, `ownesto_link_requests`, `ownesto_links`,
`ownesto_link_events`, `ownesto_link_alerts` and a list of blocks. In each application:
`ownesto_profiles` and the messages it still has to send.

## Proof

`TestFiveApplicationsGiveFiveIdentifiersAndNoLink`, `TestParallelRegistrationGivesOneIdentifier`,
`TestCollidingIdentifiersAreDrawnAgainAndNeverReused`, `TestAccountLinksAcrossServices`.
