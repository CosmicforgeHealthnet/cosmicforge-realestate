# Customer and supplier relationships

Provider migration 58 requires Procurement 54 and Point of Sale 57. Apply all prior migrations first. Preserve the tables during binary rollback. Downgrade refuses to discard customer, price or dispute history.

## Walk-ins

Use the authenticated `/api/v1/vendor-artisan` prefix. The customer endpoints are `/vendor/customers` and `/artisan/customers`. Each requires a verified owner session and an active role with an approved category. Owners can still withdraw consent or request local erasure after a role pause. Reads set private no-store and audit the contact or workspace ID.

Use `workspace_id` on lists. `source=WALK_IN` returns the external contact register, limited to 50 records per page. `source=PLATFORM` returns activity from the workspace's actual orders or accepted appointments, including product, quote, contract and warranty references where present. It omits the upstream account identifier. Transactions are never matched to people by email or phone. An Artisan relationship cannot be reached through a Vendor path, including in a dual-role workspace.

`source=INVOICE` lists outstanding issued receivables from the workspace and role. Each entry contains an invoice ID, transaction type and reference, due date, currency, outstanding minor units and an OPEN or OVERDUE state. The list excludes drafts, payables, closed balances and cases requiring Finance review. A verified payment without a matching allocation leaves the balance outstanding. The endpoint exposes no payment references, buyer identity or private line details. Support agents must use the authorized Finance path to resolve exceptions. `TestCommercialInvoices` exercised this boundary alongside `TestContactPrivacy` in a PostgreSQL race-detector run.

Migration 143 reserves each new evidence reference once per workspace across both support roles. Consent grants, withdrawals, corrections and receipt links require separate references. Previously used references are retained as opaque historical attestations. No customer label, account key, contact or receipt is copied into this register. A rolled-back contact or receipt operation consumes no evidence. Erasing a contact does not permit reuse.

Owners record a purpose, permission evidence reference, preferred channel and explicit expiry. The implementation caps local retention at one year as an application default pending policy review. The evidence reference records the owner's attestation. It does not authenticate a customer or activate outbound communication. Matching remains scoped to workspace and role. A normalized email or international phone cannot identify two current contacts in the same scope. Corrections require a new evidence reference. Notes and optional receipt links are limited to 100 each per contact. Receipt linkage requires independent evidence and a non-conflicted, unadjusted POS receipt from the same workspace.

Withdrawal restricts the contact immediately. The register keeps only an opaque ID, state, version, purpose and expiry. Regrant needs fresh evidence and leaves the preferred channel disabled. Export requests return a reference valid for the requesting session and contact version for at most ten minutes. Read it through `GET /vendor/customers/exports/{id}` or the Artisan equivalent. The response is a private JSON attachment with details, notes, linked receipts and up to 100 recent consent decisions. It never enters the idempotency response cache.

Expiry hides the contact at read time. The Provider sweep clears expired exports and erases overdue contacts in batches, skipping preservation holds. Local erasure removes details, notes, receipt associations and export references. It preserves independent purchase records, opaque evidence references and the audit trail. Holds have no merchant release route.

## Direct suppliers

The `/vendor/suppliers` register uses the same direct profiles as [procurement](procurement.md). Owner-approved price entries pin the product type, grade, brand, unit, validity, terms and revision. A direct PO proposal must specify the current price ID and unit amount when listed. Award checks the latest rate again. An expired list cannot silently fall back to another rate. Open direct supplier disputes block matching and cancellation until a logged resolution. The owner performance view derives delivery timing, returns and matching from actual transactions.

The versioned direct profile supports owner correction with `PATCH /vendor/suppliers/{id}`, an optional future `retain_until`, and a session-bound export through `POST /vendor/suppliers/{id}/export-request` and `GET /vendor/suppliers/exports/{id}`. An export includes the local profile and purpose. It excludes actor IDs, customer relationships, privileged terms and other suppliers. The download expires after ten minutes or at the profile retention deadline. Any correction invalidates prior download grants.

`POST /vendor/suppliers/{id}/erase` and the retention worker remove the label and reference once open purchase orders, unresolved disputes and preservation holds are clear. A hold also blocks workspace closure. New procurement cannot use an expired or erased supplier. Matching and dispute records retain the original independent references. Migration 127 assigns no arbitrary expiry to pre-existing records. Retention deadlines come from the controller, and the merchant cannot release a preservation hold. Changes emit `artisan.supplier.changed.v1` with the ID, state and version only.

## Evidence and limits

`TestContactPrivacy` exercises cross-company and cross-role denial, customer separation, correction, receipt scope, export session isolation, consent withdrawal, duplicate evidence, preservation holds, retention, private event payloads, audit, corrected customer groups, supplier export isolation, supplier retention and preserved records. `TestProcurement` exercises direct supplier rates, price replacement, dispute history and supplier performance.

VA22, VA34 and VA41 remain partial. External customer proof verification, platform-authorized contact sharing, secure Media export delivery, shared Admin hold decisions and policy-governed retention remain open. No messaging, marketing, account creation or collection authority follows from recording a relationship.

## Buyer-controlled aftercare

A paid Marketplace buyer can optionally share an in-app preference for a single order. Provider migration 168 stores the order reference, decision history and a revocable random alias. The customer key stays in the signed checkout. No identity, phone number or external contact is added to the register.

1. GET `/api/v1/marketplace/commerce-checkouts/{id}/aftercare-preference?order_id={order}`. An order without a preference returns `UNSET` and version zero.
2. POST the same path without the query using an idempotency key and `order_id`, current `version`, `decision` set to `GRANT`, `channel` set to `IN_APP` or `NONE` and `expires_at` within the next year. Each grant creates a fresh alias unless the buyer explicitly includes `link_order_id`. Linking requires the same buyer, same seller, a second paid order and an active unexpired preference on the earlier order.
3. The verified Vendor owner can see `aftercare.relationship_ref`, `channel` and `expires_at` on that order in the existing `source=PLATFORM` customer register. No preference allows direct marketing, reveals a Marketplace account, or gives permission to access another role's records.
4. POST `order_id`, latest `version` and `decision` set to `REVOKE` to withdraw permission on that order. Consent does not alter payment, receipt, warranty or dispute records. Expired preferences stop appearing immediately. The bounded worker removes the alias and preference, preserving decisions without the alias. Read the current status again after a version conflict.
