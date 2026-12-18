# Customer and supplier relationships

Provider migration 58 requires Procurement 54 and Point of Sale 57. Apply all prior migrations first. Preserve the tables during binary rollback. Downgrade refuses to discard customer, price or dispute history.

## Walk-ins

Use the authenticated `/api/v1/vendor-artisan` prefix. The customer endpoints are `/vendor/customers` and `/artisan/customers`. Each requires a verified owner session and an active role with an approved category. Owners can still withdraw consent or request local erasure after a role pause. Reads set private no-store and audit the contact or workspace ID.

Use `workspace_id` on lists. `source=WALK_IN` returns the external contact register, limited to 50 records per page. `source=PLATFORM` returns activity from the workspace's actual orders or accepted appointments, including product, quote, contract and warranty references where present. It omits the upstream account identifier. Transactions are never matched to people by email or phone. An Artisan relationship cannot be reached through a Vendor path, including in a dual-role workspace.

Owners record a purpose, permission evidence reference, preferred channel and explicit expiry. The implementation caps local retention at one year as an application default pending policy review. The evidence reference records the owner's attestation. It does not authenticate a customer or activate outbound communication. Matching remains scoped to workspace and role. A normalized email or international phone cannot identify two current contacts in the same scope. Corrections require a new evidence reference. Notes and optional receipt links are limited to 100 each per contact. Receipt linkage requires independent evidence and a non-conflicted, unadjusted POS receipt from the same workspace.

Withdrawal restricts the contact immediately. The register keeps only an opaque ID, state, version, purpose and expiry. Regrant needs fresh evidence and leaves the preferred channel disabled. Export requests return a reference valid for the requesting session and contact version for at most ten minutes. Read it through `GET /vendor/customers/exports/{id}` or the Artisan equivalent. The response is a private JSON attachment with details, notes, linked receipts and up to 100 recent consent decisions. It never enters the idempotency response cache.

Expiry hides the contact at read time. The Provider sweep clears expired exports and erases overdue contacts in batches, skipping preservation holds. Local erasure removes details, notes, receipt associations and export references. It preserves independent purchase records, opaque evidence references and the audit trail. Holds have no merchant release route.

## Direct suppliers

The `/vendor/suppliers` register uses the same direct profiles as [procurement](procurement.md). Owner-approved price entries pin the product type, grade, brand, unit, validity, terms and revision. A direct PO proposal must specify the current price ID and unit amount when listed. Award checks the latest rate again. An expired list cannot silently fall back to another rate. Open direct supplier disputes block matching and cancellation until a logged resolution. The owner performance view derives delivery timing, returns and matching from actual transactions.

## Evidence and limits

`TestContactPrivacy` exercises cross-company and cross-role denial, customer separation, correction, receipt scope, export session isolation, consent withdrawal, duplicate evidence, preservation holds, retention, private event payloads and audit. `TestProcurement` exercises direct supplier rates, price replacement, dispute history and supplier performance.

VA22, VA34 and VA41 remain partial. External customer proof verification, platform-authorized contact sharing, secure Media export delivery, shared Admin hold decisions and policy-governed retention remain open. No messaging, marketing, account creation or collection authority follows from recording a relationship.
