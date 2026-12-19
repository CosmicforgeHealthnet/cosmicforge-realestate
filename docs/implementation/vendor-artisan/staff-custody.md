# Warehouse approval and staff departure

All routes below are relative to `/api/v1/vendor-artisan`. They use the existing provider session, idempotency key and command audit. The original owner remains responsible for final adjustments. A warehouse role grants no payment authority.

## Independent count review

1. A verified business owner reads `GET /workspaces/{id}/approval-rules`. To add or replace a reviewer, send `POST` to that path with `action=REQUIRE`, `warehouse_id`, `membership_id`, a reason and the current `expected_version`. The first revision uses zero. The server requires recent step-up and both warehouse and reporting permissions for the same location.
2. A warehouse employee submits a blind count using the lot version. A separate designated employee reads `GET /vendor/inventory/counterchecks` and verifies the unchanged observation by sending `count_id`, `rule_id` and a reason via `POST`. Verification requires step-up. A counter cannot verify their own observation.
3. The owner approves or declines the original count. Approval locks the location and lot and checks the current rule, active reviewer, inventory version and outstanding holds. A reassignment leaves a historical record of the old check and requires a fresh check. Declining a discrepancy remains possible.
4. To return to owner-only review, the stepped-up owner records `RETIRE` with the current version and a reason, omitting the member field. Earlier decisions remain available for audit. No rule grants unilateral approval to employees.

## Keys and physical stock

The owner posts a lot ID or an opaque warehouse key tag and the current membership version to `/employees/{id}/custody`. Use a random asset UUID for a key. Never send a door code, credential or key image. A pending record reserves the tag against concurrent assignment. It conveys no stock title, access rights or inventory movement.

The assigned employee reads `GET /employees/custody` and acknowledges physical receipt through `POST /custody/{id}/receive` with step-up. Only the owner can record return, key rotation or cancellation via `POST /custody/{id}/recover`. Reissue to the next employee only after recovery. Keep the report accurate if an asset cannot be recovered. The software cannot establish physical possession on its own.

## Departure

Revocation ends the live membership and team placement. The database opens an exit case and withdraws future shifts. The existing crew flow releases the affected crew and withdraws pending change requests. Owners must assign qualified replacements through the normal booking path. An invitation alone cannot transfer job authority.

Owners review outstanding cases at `GET /employees/handovers`. Resolve assets, reassign or retire named reviewer rules, and replace the lead on open bookings. The owner records the resolution via `POST /employees/{id}/handover` with the revoked membership version and a reason. The command rejects stale or incomplete cases. Accepted work, prior acknowledgements and count decisions remain available in the source records. Personal sessions in unrelated workspaces retain only their independently authorized rights.

## Pricing authority

Use a company invitation or a named role with `VENDOR_PRICING` to delegate price book creation. The member needs a recent step-up, an active company membership, an active Vendor grant and unexpired approval for the SKU's category. The price change requires both the current product version and the preceding price book version. Wholesale terms also require an eligible, published wholesale product.

The permission covers the company's approved categories. It gives no access to payouts, product publication, consolidated reports, warehouse authority or crew scheduling. A member can hold other explicitly assigned permissions. Retiring a role template prevents pending acceptance and preserves the exact permissions accepted previously. Recreating a label issues a new template ID. Revoke the individual membership to withdraw the existing authority.

## Private time off

Use `GET` and `POST /artisan/workforce/leave` for current and future personal leave. Supply `starts_at` and `ends_at` with an explicit UTC offset. The API accepts up to 100 open periods and collects no reason for the absence. An active field member or Artisan owner can block time across employers and solo work. Only the worker can see the dates or use `POST /artisan/workforce/leave/{id}/cancel`. Ending leave does not restore withdrawn shifts.

The account row serializes time off with new shifts, direct bookings, quote acceptance and return appointments. A shift may start exactly when leave ends. An existing shift or open appointment prevents overlapping leave. Arrange a handover and withdraw the offer before retrying. An owner can view offered availability and assignments for their own company.

## Attendance and review

`GET /memberships/{id}/performance` returns the last 720 hours for the active field member and their business owner. Time is measured from the scheduled start. The counts cover appointments with recorded attendance and current confirmed assignments. Lead assignments, arrivals, departures and appointments that ended without an arrival have the same assignment denominator. An absent arrival record alone does not establish misconduct.

Review counts distinguish pending, returned and approved submissions. A returned sheet and a corrected approval count as two submissions, one approval and one appointment. Only approved seconds contribute to the total. The response omits pay, notes, addresses, booking identifiers, receipts and other employers. Deny unrelated supervisors and co-workers, even those working the same job.
