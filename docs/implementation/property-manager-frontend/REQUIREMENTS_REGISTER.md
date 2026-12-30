# Delivery and acceptance requirements

Source: Ownesto Property Manager revision 1.0, sections 01–19 and appendices A–E. All work remains open unless evidenced in PROGRESS.md. Every journey needs separate web, Android and iOS evidence. Operation and command requirements are indexed in routes.csv and DELEGATED_ACTION_COVERAGE.csv. State guards are in ../property-manager-state-machines.md.

## Milestones

- 0 · Baseline — Pin head, inventory current apps, verify tools, gateway, auth and schema discrepancies. Establish separate build targets, tokens, CI, environment examples, generated clients and fixture validation.
- 1 · First value — Register, verify, configure firm or individual profile, publish catalogue, show dashboard and complete tailored first-run guide. Test recovery and staff invitation.
- 2 · Authority — Complete quoted appointment, digest acceptance and readback for both sources. Demonstrate isolation, revocation, conflicts, approval and step-up. Open an authorised property.
- 3 · Operations — Deliver all property tabs, command editors, field review and offline reconciliation. Cover supply, professional files, hospitality, emergencies, insurance, custody and contact delivery.
- 4 · Closure — Deliver finance, reports, complaints, amendments, handovers, settings and closure. Prove pending and failed states in addition to success.
- 5 · Release candidate — Run the full journey matrix and accessibility, performance and visual reviews. Produce reproducible builds, test evidence, known blockers, rollback steps and exact commit references.

## Required journeys

- [ ] J01 – J08
- [ ] J01    Register and verify. Publish and find the profile from the owner side. Withdraw consent and check visibility.
- [ ] J02    Verify a firm, invite staff, publish prices and replace a member. Confirm the former member loses access.
- [ ] J03    Receive an individual appointment. Check locked totals and decline or accept. Try an expired quote.
- [ ] J04    Exercise business volume pricing at tier boundaries and compare the quote with the agreement.
- [ ] J05    Review both signatures, reject a stale digest and verify the current version after an amendment.
- [ ] J06    Wait for source assignment. Verify partial removal, suspension and reactivation against portfolio access.
- [ ] J07    Draft a listing, arrange a viewing and recommend an application. Verify authority before the decision.
- [ ] J08    Prepare terms, complete move-in, issue a notice and process move-out. Inspect obligations and history.
- [ ] J09 – J15
- [ ] J09    Record inspection evidence offline. Reconnect twice, reconcile a stale edit and send an urgent task for review.
- [ ] J10    Compare artisan quotes, request approval, assign work and complete after rework. Verify source outcome.
- [ ] J11    Inspect land, record fit-out work and request professional help. Revoke data-room access and verify denial.
- [ ] J12    Review an offer, diligence documents, conditions and closing handover. Verify restrictions on sensitive files.
- [ ] J13    Manage a stay, turnover and damage evidence. Check dated reservations and the resulting report.
- [ ] J14    Assign a hotel room, handle a guest request, verify clean status and review night audit exceptions.
- [ ] J15    Track a payer-approved fee through collection and settlement. Test a delayed payout without double submission.
- [ ] J16 – J22
- [ ] J16    Submit an immutable report, inspect feedback and appeal a complaint. Verify external decision readback.
- [ ] J17    Open a communication context, verify participant removal, quiet hours and unavailable meeting provider.
- [ ] J18    Transfer a key, report compromise and confirm access revocation. Check retained custody history.
- [ ] J19    Report an insurance incident and attach evidence. Ensure pending claims stay pending without proof.
- [ ] J20    Submit a command, lose the response, revoke authority and check recovery without a duplicate commit.
- [ ] J21    Resolve handover items, test residual access expiry and verify former manager restrictions.
- [ ] J22    Restart an isolated worker with delayed or duplicate events. Verify one result and consistent refreshed cards.

## Additional release checks

- [ ] Ownesto ID and two-sided linking with expiry, revocation and receipts
- [ ] Guide version, progress, replay and cross-device conflict handling
- [ ] Secure recovery and restored session
- [ ] Staff removal and immediate denial
- [ ] Reject wrong workspace and cross-property access
- [ ] Durable intent and uncertain outcome recovery
- [ ] Chart values and matching filtered drill-down
- [ ] First login through server-confirmed guide completion
- [ ] Separate equipment return, payout readback and all 30 assignment scenarios
- [ ] Browser matrix, native runtime, accessibility, large histories, release CI and rollback
