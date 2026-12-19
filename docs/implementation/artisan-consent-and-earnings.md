# Artisan communication, reviews and payment statements

## Communication history and choices

Provider, Marketplace and Professional Services expose these authenticated routes. Marketplace and Professional Services delegate the current account to Provider. Clients cannot select another account through a query parameter or request field.

- `GET /communications/contexts` scans up to 20 of the caller’s current grants, newest first. Continue with `?before=` and `next_before`, including after a page where all records failed the current authorization check. This list contains resource and grant references, state and expiry only.
- `GET /communications/contexts/{id}` returns a CF Meet conversation reference only after a live authority check. Read history in CF Meet with the authorized principal. Provider stores no transcript. A reference does not confer membership. Expiry, revoked access, a replacement assignment or a closed obligation prevents access. An unconfigured adapter leaves the grant pending.
- `POST /communications/contexts/{id}/consent` replaces the caller’s three choices for one pair of grants. Use an idempotency key and the latest `preferences.consent_version`. The first version is zero. Set all three choices to false to withdraw even during an adapter outage. A stale version returns 409. A successful response acknowledges the caller's change only.
- `POST /communications/contexts/{id}/participants/revoke` revokes the caller’s membership locally and queues remote removal.

Example consent body for a single active buyer and a single active service participant

```json
{
  "grant_id": "01958e3a-ec60-7014-a397-5bdcc74b02ed",
  "peer_grant_id": "01958e3a-ec60-7014-a397-5bdcc74b02ee",
  "consent_version": 0,
  "voice": true,
  "video": false,
  "direct_exchange": false
}
```

Read context detail again for effective permissions. `voice_permitted` and `video_permitted` are the intersection of the current pair’s choices. `contact_mode` stays `MASKED` unless both explicitly choose direct exchange, in which case `EXCHANGE_IN_CF_MEET` allows them to share their own information there. Neither mode returns a phone number, email, principal identifier or join URL. An additional member invalidates old pair choices. Pending or revoking third grants also block exchanges.

The pinned CF Meet adapter manages conversation lifecycle and members. It supplies no call launch operation. A local permission therefore cannot start a call or activate a live integration. Production credentials and principal bindings remain an external dependency.

## Verified reviews

Service reviews can score `response` from 1 through 5 inside `dimensions`. Existing payloads that omit this score remain valid. A provider’s moderated reply remains a separate field on the published review. Dimension scores and averages are computed from the submitted scores of eligible moderated work. A missing score contributes neither a zero nor a vote.

## Beneficiary statements

Both the current earnings wallet and the dated Payment outcome report line amounts in minor currency units.

- `withheld_minor` is the balance frozen on the allocation and its open cases. Ordinary protected earnings and pending payout reserves remain separate.
- `disputed_minor` is the amount contested in open cases plus any whole-line dispute freeze. It is included in the withheld amount. Subtracting both would count the disputed funds twice.
- `refunded_minor` counts confirmed refunds without a financial reversal. A pending refund or a case decision alone contributes zero.

Provider reads the selected beneficiary’s authorized lines. Payment remains responsible for all transfers, holds and recoveries. A cached outcome is dated and can report `refresh_pending`. Older snapshots may lack the two new amounts until the next successful signed read.

## Targeted tests

- Provider `TestCommunicationConsent` and `TestCompanyFieldTeams` cover current grants, pair permissions, outage and revocation. Professional Services `TestCommunicationProxyScope` exercises signed forwarding and replay.
- Provider `TestVerifiedFeedbackAndRisk`, `TestResidentVisitComplaints` and `TestManagedSupply` exercise review validation. Owner `TestOwnerSupplyVisit` checks signed review forwarding.
- Payment `TestServiceBookingRefund` covers whole holds, partial disputes, release and confirmed refund. `TestRecurringVisitRefund` and `TestManufacturingAdvanceRefund` exercise separate earnings authorities. Provider `TestServiceAppointments` checks refreshed amounts from the signed outcome.
