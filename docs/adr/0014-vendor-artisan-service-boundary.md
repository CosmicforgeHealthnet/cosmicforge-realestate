# ADR-0014 — Vendor and Artisan service boundary

The staging implementation follows the approved single-service decision in [the v1.1 specification](../specifications/vendor-artisan-master-backend-v1.1.md). The [J39 pre-cutover record](../implementation/vendor-artisan/checkpoint-113a917.json) covers the original source component. The repository and build image now use the approved name. No runtime or database migration was performed on a host.

## Decision

Maintain eleven database-owning services and one public gateway. Use vendor-artisan-service with one identity per account, multiple workspaces and two independent role grants. Both requests two applications. All combines authorized reporting views. Neither selection creates a third role. Each membership grants specific permissions within a workspace. A grant for one trade, location or employer conveys no authority for another.

Keep artisan_db, the artisan actor domain, artisan-service issuer and service audiences, and the original event producer. Serve both public routes through one upstream. Use one Go module and image. Preserve the existing migration sequence, session checks, deduplication keys, broker subjects and durable subscriptions during the compatibility period. The [compatibility plan](../architecture/VENDOR_ARTISAN_COMPATIBILITY.md) lists the routing and token contracts. The [inventory](../implementation/vendor-artisan-inventory.json) is generated from the current interfaces, service directories and migrations.

## Authority

Marketplace owns customer interaction. Vendor owns supply and physical inventory. Artisan owns trade and labour execution. The combined workflow binds goods and installation to separate records and a single accepted breakdown. Payment authorizes and records all platform money movement. Physical cash is reconciled in the till. Identity proof comes from Verification, evidence storage from Media, policy decisions from Admin and channel delivery from Notification. Source property, design and construction approvals stay with the [authorities in the transfer register](../implementation/vendor-artisan/transfer-register.md).

## Consequences

The service needs one migration and recovery chain. A new role on an existing account reuses identity and legal proof while requiring independent eligibility. Independent marketplace sessions and source delegations remain necessary. Internal calls carry a signed caller identity and scoped actor references. Cross-service links are references to the owning system. Preserve separate booking, supply, contractor and payment histories through holds, returns, appeals, reversals and closure.

A second backend or database would split authority for the same credentials and legacy work. The component registry maps the existing service identity to the new source and image name. Only the original runtime identity can sign or receive calls as the Provider. Check both route aliases, protected downstream reads and each image digest together on every release.
