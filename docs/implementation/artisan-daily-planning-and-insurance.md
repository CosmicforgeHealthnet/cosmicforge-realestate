# Accepted visit planning, urgent safety and insurer work

## Daily planning

An authorized owner can preview a day of accepted appointments with Provider POST `/artisan/calendar/route-suggestions`. Choose the IANA `time_zone`, local `day`, `workspace_id`, an inter-region `transfer_minutes` allowance from 0 to 180 and two to eight `visits`. Select bookings and current versions from the private calendar. Each entry contains `booking_id` and `version`.

Omit both `earliest_start` and `latest_end` to pin the original appointment. Supply both RFC3339 timestamps to explore a wider interval that contains the complete appointment. The interval stays within the requested local day. Urgent appointments and visits with assigned crews remain fixed. A request to move those stops fails. The owner can change the proposed windows, pin more stops or leave the original calendar unchanged.

The planner reads only confirmed, scheduled, upcoming bookings on the owner's own worker calendar. It checks active workspace, role, category and review coverage. Other slots, private leave and employment shifts block candidate times. A day with more than 64 calendar records is declined to bound the search. No customer coordinates, contacts or door codes enter the calculation.

The search considers all feasible orders, preserving each duration and minimizing region changes. The selected transfer allowance applies between consecutive selected stops in different regions. The original calendar wins a tie when feasible. Otherwise the earliest finish wins. This is a regional planning estimate without road distance, navigation or traffic information. `booked_region_changes` and `suggested_region_changes` show the comparison. A proposed move has `requires_reschedule` set. A separate authorized reschedule and approval are required before any appointment changes. This read creates no holds or dispatches.

## Safety before requesting urgent work

Marketplace POST `/service-requests/safety-check` accepts an `incident`. The next question appears in `question`. Submit accumulated answers as `immediate_danger`, `hazard_present` and `safe_access`, each `YES`, `NO` or `UNKNOWN`. No files, addresses or contact information are accepted. This check is private and transient.

The supported trade incidents are `PIPE_LEAK`, `BLOCKED_DRAIN`, `FLOOD_DRAINAGE`, `ELECTRICAL_FAULT`, `POWER_FAILURE`, `LOCK_REPAIR` and `FIRE_SYSTEM_FAULT`. Each has a separate hazard question. An immediate danger declaration, `ACTIVE_FIRE`, `SECURITY_THREAT` or `TRAPPED_PERSON` returns `PUBLIC_EMERGENCY`. The response directs the caller to public emergency services. It does not dispatch responders. Unsafe or uncertain conditions return `HOLD`.

Only `TRADE_ASSESSMENT` returns `may_request_assessment=true`. For a guided request submit the three answers as `urgent.safety_check` with the matching incident and `safe_for_visit=true`. Marketplace validates before sharing evidence and Provider checks again before accepting the request. Existing clients can continue using the original safety declaration. Availability, qualifications, quoted callout, budget and acceptance remain independently enforced.

## Insurer work and confirmation

Provider migration 205 retains an event reference per new claim history entry. GET `/internal/v1/vendor-artisan/insurance/claims/{id}/notice` is restricted to Marketplace. It returns the current `id`, `event_id`, `state` and `version`. Only a buyer-authored claim includes `buyer_ref`. Claim evidence, addresses, financial details, policy numbers and narratives stay outside this response.

With the insurer adapter disabled, a referral remains `EXTERNAL_ACTIVATION_PENDING`. The authenticated adapter can report an inspection, decline, repair order, replacement order or monetary decision for the exact referral. A repair or replacement order remains an outstanding obligation. The adapter must supply a distinct completion decision, authorized remedy, original decision reference, work reference, completion timestamp and a fresh evidence digest. A claim marked `AWAITING_CONFIRMATION` exposes the reported work and `confirmation_digest` only through the private claimant timeline.

The original claimant can POST `/insurance/claims/{id}/work-response` through Marketplace for a buyer claim or Provider for a provider claim. Supply the exact `version`, `confirmation_digest` and `action`. `DISPUTE` reopens insurer review with the disputed work reference. `CONFIRM` marks the insurance work `FULFILLED`. Confirmation acknowledges delivery only. The handler leaves warranties, service obligations, payment balances and statutory rights unchanged. Monetary claims still require independent Payment reconciliation and a matching settlement receipt before `SETTLED`.

## Focused checks

- Provider `TestAcceptedJobRouteSuggestions` covers locked stops, unauthorized access, stale revisions, impossible travel, leave, cancelled bookings and schedule immutability.
- Marketplace `TestEmergencySafetyQuestions` covers all seven questions and verifies that unsafe requests reach no provider. Provider `TestUrgentRepairs` checks guided dispatch at the signed service boundary.
- Provider `TestProviderCoverage/work` exercises inspection, repair, dispute, replacement, confirmation, event binding and closure. Marketplace `TestCustomerIncidentEvidenceAndClaim` checks the confirmation response and rejects submitted waiver fields.
