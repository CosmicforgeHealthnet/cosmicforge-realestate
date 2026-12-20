# Property Operations

This service is the candidate authority for personal and corporate property workspaces. It owns canonical account, workspace, membership, property identity and access records. Property Manager retains independent mandate authority and Vendor and Artisan retain their existing account and Provider authority.

The directory contains an API, worker and migrate command. The API requires a signed Gateway delegation and a current canonical account session. Workspace switching issues an access token restricted to the selected workspace. Property reads also check current membership, a verified legal party and a property grant.

The candidate is exercised in disposable processes while the source services are still active in baseline deployment configuration. Source migration, credential workflows and compatibility routing must pass their acceptance gates before image or runtime cutover.

See [the consolidation plan](../../docs/implementation/property-operations-consolidation/master-plan.md), [the requirement register](../../docs/implementation/property-operations-consolidation/requirement-regression-matrix.md) and [the ADR](../../docs/adr/0015-property-operations-consolidation.md).
