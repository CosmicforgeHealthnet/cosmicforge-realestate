# ADR-0015 Property Operations consolidation

Status is accepted for isolated implementation. The active topology remains governed by the existing release criteria while the new topology is being tested.

## Decision

Property Operations will own one database and account authority for personal and corporate workspaces. Property Manager, Vendor and Artisan, Marketplace, Professional Services, Admin, Payment, Verification, Media and Notification retain their existing boundaries. The Gateway remains the public ingress.

Use `property_operations_db` with `property_operations` for the canonical authority. Rehearse all 41 Owner and 58 Business source migrations independently in `po_owner` and `po_business`. Each source history has its own migration journal. Converge ownership, account and property identity through explicit references. Keep Owner title records and co-owner consents, and Business portfolio, graph, staff and approval workflows in their own modules where their rules differ.

Use `(origin, source_id)` for preserved aliases. An origin marks the legal context and survives the old deployment identity. Equal UUIDs, addresses, names, email addresses and telephone numbers do not establish equivalence. Verification references and recorded review evidence are required before linking. The reconciliation output includes both missing and conflicting rows. Conflicts confer no new access.

## Runtime boundaries

```mermaid
flowchart LR
    Client["Mobile and existing clients"] --> Gateway["API Gateway"]
    Counterparts["Marketplace, Manager, Provider and Professional"] --> API
    Gateway --> API
    subgraph Candidate["Property Operations"]
        API["API with typed receiving routes"]
        Worker["One worker process"]
        Migrate["One migration command"]
        subgraph Database["property_operations_db"]
            Canonical["property_operations"]
            Owner["po_owner"]
            Business["po_business"]
        end
        API --> Canonical
        API --> Owner
        API --> Business
        Migrate --> Database
        Worker --> Database
    end
    Worker --> Events["JetStream with original origin streams"]
    API --> Verification["Verification authority"]
    API --> Payment["Payment authority"]
```

The API and worker select among scoped pools connected to the same database. The scoped startup search paths use the matching source schemas. SQL and event records retain their original source IDs and qualified origin. Each source command commits its changes and delivery record in the same transaction. The consolidated worker runs the original relays and durable consumers with their signed identities and existing receipt history.

## Compatibility and credentials

Keep the existing Owner and Business issuer, actor and service audiences for the bounded compatibility window. Route a request signed for an old audience through its own verifier and storage context within the consolidated process. Policies select the authenticated receiving contract. Earlier approvals and service identities remain meaningful for historical records.

The canonical account issuer serves new sessions. An exchange from an old origin requires a trusted token and a current source session with appropriate authentication strength. Joining existing identities requires proof of both identities and consent, with recovery under existing Verification and Admin authority. Password hashes and encrypted MFA credentials remain inside the owning schema until their compatible migration has passed recovery and revocation tests.

Workspace choice issues a scoped canonical access token. A subsequent operation checks the signed account, session and workspace against the current account, verified legal party, active membership and resource-specific grant. Current source permissions, verification, ownership, approval digests, PM mandates and settlement readback remain authoritative for delegated obligations.

## Delivery and recovery

Keep original business identifiers and financially significant digests. Payment alone owns funds and keeps its wallet, collection, settlement and journal identifiers. During rehearsal inspect the original outbox and processed events independently and preserve original event IDs, leases and receipts in the reconciliation record. Never replay a payment or notification simply because its row was migrated.

Verify route, migration, command, inbox and outbox parity in disposable processes before configuring an environment to use the consolidated authority. One source writer owns each live obligation. An actual cutover requires a separate authorized window. Source databases remain recoverable after cutover.

## References

[Consolidation plan](../implementation/property-operations-consolidation/master-plan.md), [baseline evidence](../implementation/property-operations-consolidation/baseline-evidence.json), [domain-owned authentication](0006-domain-owned-authentication.md) and [Vendor and Artisan boundary](0014-vendor-artisan-service-boundary.md).
