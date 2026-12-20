# Property Operations

This service is the candidate authority for personal and corporate property workspaces. It owns canonical account, workspace, membership, property identity and access records. Property Manager retains independent mandate authority and Vendor and Artisan retain their existing account and Provider authority.

The directory contains an API, worker and migrate command. The [Owner module](origins/owner) and [Business module](origins/business) supply the existing routes, business rules and migration chains to those commands. The API requires a signed Gateway delegation and a current canonical account session. Workspace switching issues an access token restricted to the selected workspace. Property reads also check current membership, a verified legal party and a property grant.

The [historical source archive](../../archive/README.md) supplies fixtures for migration comparisons and regression testing. The staging Compose configuration uses this service for both legacy APIs. A running environment switches to this configuration during its authorized cutover.

See [the consolidation plan](../../docs/implementation/property-operations-consolidation/master-plan.md), [the requirement register](../../docs/implementation/property-operations-consolidation/requirement-regression-matrix.md) and [the ADR](../../docs/adr/0015-property-operations-consolidation.md).
