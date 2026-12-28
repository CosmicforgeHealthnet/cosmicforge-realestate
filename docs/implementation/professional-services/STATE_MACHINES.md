<!-- Written by scripts/professional_services/documents.py. Do not edit. -->

# State machines

The code refuses a move that is not listed, and a database trigger refuses it
again. `TestPSStateMachinesMatchTriggers` compares both lists.

## accounting_exports

| From | To |
|---|---|
| READY | ACCEPTED, FAILED |
| FAILED | ACCEPTED |

Ends in: ACCEPTED.

## ai_jobs

| From | To |
|---|---|
| QUEUED | SENT, FAILED, CANCELLED, PURGED |
| SENT | READY, FAILED, CANCELLED, PURGED |
| READY | ACCEPTED, EDITED, REJECTED, PURGED |
| FAILED | PURGED |
| CANCELLED | PURGED |
| ACCEPTED | PURGED |
| EDITED | PURGED |
| REJECTED | PURGED |

Ends in: PURGED.

## approvals

| From | To |
|---|---|
| PENDING | APPROVED, DECLINED, STALE |
| APPROVED | STALE |

Ends in: DECLINED, STALE.

## assistants

| From | To |
|---|---|
| INVITED | ACTIVE, DECLINED, ENDED, EXPIRED |
| ACTIVE | ENDED, EXPIRED |

Ends in: DECLINED, ENDED, EXPIRED.

## batch_rows

| From | To |
|---|---|
| VALID | QUEUED, CANCELLED |
| QUEUED | ASSIGNED, UNALLOCATED, CANCELLED |
| UNALLOCATED | QUEUED, ASSIGNED, CANCELLED |
| ASSIGNED | ACCEPTED, QUEUED |
| ACCEPTED | DELIVERED, COMPLETED, ENDED |
| DELIVERED | COMPLETED, ENDED |
| ENDED | QUEUED, CANCELLED |

Ends in: CANCELLED, COMPLETED.

## batches

| From | To |
|---|---|
| DRAFT | RUNNING, CANCELLED |
| RUNNING | FINISHED, CANCELLED |
| FINISHED | RUNNING |

Ends in: CANCELLED.

## bid_partners

| From | To |
|---|---|
| INVITED | ACCEPTED, DECLINED, REMOVED |
| ACCEPTED | REMOVED, DECLINED |

Ends in: DECLINED, REMOVED.

## bids

| From | To |
|---|---|
| DRAFT | SUBMITTED, WITHDRAWN |
| SUBMITTED | DRAFT, WITHDRAWN, INADMISSIBLE, REJECTED, AWARDED |
| WITHDRAWN | DRAFT |

Ends in: AWARDED, INADMISSIBLE, REJECTED.

## bookings

| From | To |
|---|---|
| PROPOSED | CONFIRMED, CANCELLED |
| CONFIRMED | IN_PROGRESS, CANCELLED, PROPOSED, NO_SHOW, COMPLETED |
| IN_PROGRESS | COMPLETED, CANCELLED |

Ends in: CANCELLED, COMPLETED, NO_SHOW.

## case_entries

| From | To |
|---|---|
| OPEN | DONE, WAIVED, REMOVED, REPAIRED, APPROVED, SUPERSEDED |
| DONE | OPEN |
| WAIVED | OPEN |
| REPAIRED | OPEN, DONE |
| APPROVED | SUPERSEDED |

Ends in: REMOVED, SUPERSEDED.

## case_templates

| From | To |
|---|---|
| DRAFT | PUBLISHED, RETIRED |
| PUBLISHED | RETIRED |

Ends in: RETIRED.

## cases

| From | To |
|---|---|
| OPEN | CLOSED |
| CLOSED | OPEN |

Ends in: no final state.

## certificates

| From | To |
|---|---|
| VALID | SUPERSEDED, REVOKED |

Ends in: REVOKED, SUPERSEDED.

## challenges

| From | To |
|---|---|
| OPEN | UPHELD, REJECTED |

Ends in: REJECTED, UPHELD.

## charges

| From | To |
|---|---|
| PROPOSED | APPROVED, DECLINED, CANCELLED, PAID_EXTERNAL |
| DECLINED | CANCELLED, PROPOSED |
| APPROVED | COLLECTING, CANCELLED, PAID_EXTERNAL, FAILED |
| COLLECTING | UNKNOWN, PAID, FAILED |
| UNKNOWN | PAID, FAILED, COLLECTING |
| PAID | REVERSED |
| REVERSED | PAID |
| FAILED | PAID |

Ends in: CANCELLED, PAID_EXTERNAL.

## clients

| From | To |
|---|---|
| ACTIVE | INACTIVE, ARCHIVED |
| INACTIVE | ACTIVE, ARCHIVED |

Ends in: ARCHIVED.

## complaints

| From | To |
|---|---|
| OPEN | ANSWERED, WITHDRAWN, ESCALATED |
| ANSWERED | RESOLVED, WITHDRAWN, ESCALATED |
| ESCALATED | UPHELD, DISMISSED |
| UPHELD | DISMISSED |
| DISMISSED | UPHELD |

Ends in: RESOLVED, WITHDRAWN.

## conversation_members

| From | To |
|---|---|
| PENDING | ACTIVE, REVOKING, REVOKED |
| ACTIVE | REVOKING |
| REVOKING | REVOKED |

Ends in: REVOKED.

## conversations

| From | To |
|---|---|
| OPEN | CLOSED |

Ends in: CLOSED.

## courses

| From | To |
|---|---|
| DRAFT | PUBLISHED, CANCELLED |
| PUBLISHED | CLOSED, CANCELLED |

Ends in: CANCELLED, CLOSED.

## cpd_entries

| From | To |
|---|---|
| CLAIMED | VERIFIED, REJECTED |
| VERIFIED | REVOKED |

Ends in: REJECTED, REVOKED.

## cpd_plans

| From | To |
|---|---|
| ACTIVE | ENDED |

Ends in: ENDED.

## cpd_rules

| From | To |
|---|---|
| ACTIVE | RETIRED |

Ends in: RETIRED.

## credentials

| From | To |
|---|---|
| DRAFT | SUBMITTED, UNDER_REVIEW |
| SUBMITTED | UNDER_REVIEW |
| UNDER_REVIEW | VERIFIED, REJECTED, EXPIRED |
| REJECTED | UNDER_REVIEW |
| EXPIRED | UNDER_REVIEW, VERIFIED, REVOKED |
| VERIFIED | UNDER_REVIEW, EXPIRED, SUSPENDED, REVOKED |
| SUSPENDED | VERIFIED, EXPIRED, REVOKED |

Ends in: REVOKED.

## credit_notes

| From | To |
|---|---|
| DRAFT | ISSUED, CANCELLED |

Ends in: CANCELLED, ISSUED.

## enrolments

| From | To |
|---|---|
| WAITLISTED | PAYMENT_DUE, ENROLLED, CANCELLED |
| PAYMENT_DUE | ENROLLED, EXPIRED, CANCELLED |
| ENROLLED | COMPLETED, NOT_COMPLETED, CANCELLED |
| NOT_COMPLETED | COMPLETED |

Ends in: CANCELLED, COMPLETED, EXPIRED.

## escalations

| From | To |
|---|---|
| OPEN | ACKNOWLEDGED, RESOLVED |
| ACKNOWLEDGED | RESOLVED |

Ends in: RESOLVED.

## evidence_items

| From | To |
|---|---|
| REQUESTED | PROVIDED, UNAVAILABLE |
| UNAVAILABLE | PROVIDED |
| PROVIDED | ACCEPTED, REJECTED, QUARANTINED |
| REJECTED | PROVIDED, QUARANTINED |
| ACCEPTED | PROVIDED, QUARANTINED |
| QUARANTINED | PROVIDED |

Ends in: no final state.

## external_payments

| From | To |
|---|---|
| RECORDED | CONFIRMED, REJECTED |

Ends in: CONFIRMED, REJECTED.

## firm_invitations

| From | To |
|---|---|
| INVITED | ACCEPTED, DECLINED, REVOKED, EXPIRED |

Ends in: ACCEPTED, DECLINED, EXPIRED, REVOKED.

## firms

| From | To |
|---|---|
| UNVERIFIED | UNDER_REVIEW, CLOSED |
| REJECTED | UNDER_REVIEW, CLOSED |
| EXPIRED | UNDER_REVIEW, CLOSED |
| VERIFIED | UNDER_REVIEW, EXPIRED, SUSPENDED, CLOSED |
| UNDER_REVIEW | VERIFIED, REJECTED |
| SUSPENDED | VERIFIED |

Ends in: CLOSED.

## institution_clients

| From | To |
|---|---|
| ACTIVE | REVOKED |

Ends in: REVOKED.

## institutions

| From | To |
|---|---|
| APPLIED | APPROVED, REJECTED |
| REJECTED | APPLIED |
| APPROVED | SUSPENDED |
| SUSPENDED | APPROVED |

Ends in: no final state.

## invoices

| From | To |
|---|---|
| DRAFT | ISSUED, VOID |
| ISSUED | VOID, PARTIALLY_PAID, PAID, CREDITED |
| PARTIALLY_PAID | PAID, ISSUED, CREDITED |
| PAID | PARTIALLY_PAID, ISSUED, CREDITED |

Ends in: CREDITED, VOID.

## leads

| From | To |
|---|---|
| NEW | QUALIFIED, PROPOSED, LOST |
| QUALIFIED | PROPOSED, LOST |
| PROPOSED | WON, LOST |
| LOST | NEW |

Ends in: WON.

## leave_requests

| From | To |
|---|---|
| REQUESTED | APPROVED, DECLINED, CANCELLED |
| APPROVED | CANCELLED |

Ends in: CANCELLED, DECLINED.

## legal_holds

| From | To |
|---|---|
| ACTIVE | RELEASED |

Ends in: RELEASED.

## mandate_changes

| From | To |
|---|---|
| PROPOSED | ACCEPTED, DECLINED, WITHDRAWN |

Ends in: ACCEPTED, DECLINED, WITHDRAWN.

## mandates

| From | To |
|---|---|
| PENDING | ACTIVE, TERMINATED, EXPIRED |
| ACTIVE | PAUSED, COMPLETED, TERMINATED, EXPIRED |
| PAUSED | ACTIVE, TERMINATED, EXPIRED |
| EXPIRED | ACTIVE, CLOSED |
| COMPLETED | CLOSED |
| TERMINATED | CLOSED |

Ends in: CLOSED.

## mentorships

| From | To |
|---|---|
| PROPOSED | ACTIVE, DECLINED |
| ACTIVE | ENDED |

Ends in: DECLINED, ENDED.

## offerings

| From | To |
|---|---|
| DRAFT | PUBLISHED, WITHDRAWN |
| PUBLISHED | PAUSED, WITHDRAWN |
| PAUSED | PUBLISHED, WITHDRAWN |

Ends in: WITHDRAWN.

## passport_components

| From | To |
|---|---|
| PROPOSED | ACCEPTED, REJECTED, WITHDRAWN |
| ACCEPTED | REVOKED, SUPERSEDED, WITHDRAWN |

Ends in: REJECTED, REVOKED, SUPERSEDED, WITHDRAWN.

## payouts

| From | To |
|---|---|
| REQUESTED | APPROVED, REJECTED |
| APPROVED | REJECTED, SUBMITTED, UNKNOWN |
| UNKNOWN | SUBMITTED, PAID, FAILED |
| SUBMITTED | PAID, FAILED, UNKNOWN |
| PAID | FAILED |

Ends in: FAILED, REJECTED.

## plans

| From | To |
|---|---|
| CURRENT | REPLACED |

Ends in: REPLACED.

## portfolio_exports

| From | To |
|---|---|
| READY | REVOKED |

Ends in: REVOKED.

## portfolio_items

| From | To |
|---|---|
| REQUESTED | PERMITTED, REFUSED, WITHDRAWN |
| PERMITTED | WITHDRAWN |

Ends in: REFUSED, WITHDRAWN.

## portfolio_statements

| From | To |
|---|---|
| OPEN | APPROVED |

Ends in: APPROVED.

## portfolios

| From | To |
|---|---|
| ACTIVE | CLOSED |

Ends in: CLOSED.

## protected_reports

| From | To |
|---|---|
| RECEIVED | UNDER_REVIEW, CLOSED |
| UNDER_REVIEW | CLOSED |

Ends in: CLOSED.

## quotes

| From | To |
|---|---|
| DRAFT | ISSUED, WITHDRAWN |
| ISSUED | ACCEPTED, DECLINED, WITHDRAWN, EXPIRED, SUPERSEDED |

Ends in: ACCEPTED, DECLINED, EXPIRED, SUPERSEDED, WITHDRAWN.

## reports

| From | To |
|---|---|
| DRAFT | REVIEW, WITHDRAWN |
| REVIEW | DRAFT, FINAL |
| FINAL | DRAFT, SIGNED |
| SIGNED | SUPERSEDED, WITHDRAWN, QUARANTINED |
| QUARANTINED | SIGNED, WITHDRAWN |

Ends in: SUPERSEDED, WITHDRAWN.

## restrictions

| From | To |
|---|---|
| ACTIVE | LIFTED |

Ends in: LIFTED.

## reviews

| From | To |
|---|---|
| PUBLISHED | HIDDEN, WITHDRAWN |
| HIDDEN | PUBLISHED |
| WITHDRAWN | PUBLISHED |

Ends in: no final state.

## room_questions

| From | To |
|---|---|
| OPEN | ANSWERED |

Ends in: ANSWERED.

## service_requests

| From | To |
|---|---|
| OPEN | QUOTED, DECLINED, REFERRED, WITHDRAWN, EXPIRED |
| QUOTED | OPEN, ACCEPTED, DECLINED, REFERRED, WITHDRAWN, EXPIRED |

Ends in: ACCEPTED, DECLINED, EXPIRED, REFERRED, WITHDRAWN.

## standing_agreements

| From | To |
|---|---|
| PROPOSED | ACTIVE, DECLINED, ENDED |
| ACTIVE | ENDED |

Ends in: DECLINED, ENDED.

## subscription_bills

| From | To |
|---|---|
| DUE | COLLECTING, VOID |
| COLLECTING | PAID, FAILED |
| PAID | REVERSED |

Ends in: FAILED, REVERSED, VOID.

## subscriptions

| From | To |
|---|---|
| TRIAL | ACTIVE, EXPIRED, CANCELLED |
| PENDING | ACTIVE, EXPIRED, CANCELLED |
| ACTIVE | PAST_DUE, CANCELLED |
| PAST_DUE | ACTIVE, CANCELLED, EXPIRED |

Ends in: CANCELLED, EXPIRED.

## tasks

| From | To |
|---|---|
| OPEN | IN_PROGRESS, DONE, CANCELLED |
| IN_PROGRESS | OPEN, DONE, CANCELLED |
| DONE | OPEN |

Ends in: CANCELLED.

## tenders

| From | To |
|---|---|
| DRAFT | OPEN, CANCELLED |
| OPEN | EVALUATION, PRICED, CANCELLED |
| EVALUATION | PRICED, CANCELLED |
| PRICED | AWARDED, CANCELLED |

Ends in: AWARDED, CANCELLED.

## webhook_deliveries

| From | To |
|---|---|
| PENDING | DELIVERED, DEAD, CANCELLED |

Ends in: CANCELLED, DEAD, DELIVERED.

## webhooks

| From | To |
|---|---|
| UNVERIFIED | ACTIVE, REVOKED |
| ACTIVE | REVOKED |

Ends in: REVOKED.

## work_entries

| From | To |
|---|---|
| DRAFT | SUBMITTED, DELETED |
| SUBMITTED | APPROVED, REJECTED, DRAFT |
| REJECTED | DRAFT, DELETED |
| APPROVED | LOCKED, CORRECTED |
| LOCKED | APPROVED |

Ends in: CORRECTED, DELETED.

## workspace_memberships

| From | To |
|---|---|
| ACTIVE | SUSPENDED, REVOKED, LEFT |
| SUSPENDED | ACTIVE, REVOKED, LEFT |
| REVOKED | ACTIVE |
| LEFT | ACTIVE |

Ends in: no final state.
