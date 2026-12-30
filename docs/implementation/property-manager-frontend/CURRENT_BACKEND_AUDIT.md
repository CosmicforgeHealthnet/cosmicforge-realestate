# Property Manager baseline

Fetched origin/staging ed700c3d193c36700dd87d6d9a4df7debf3a7102. This equals the guide revision. No intervening additions, modifications, deprecations or removals. Each appendix D and E pair resolved by method and complete path. The Go registry generates both JSON OpenAPI documents and the Property Manager Postman folder.

| Inventory | Result at baseline |
| --- | --- |
| Public | 268, including 253 bearer operations, 15 anonymous and 125 keyed writes |
| Internal | 43 signed service operations excluded from all clients |
| Commands | 61 from internal/commands/registry.go, matched keys, firm constants and required fields with C |
| State machines | 17 rows in property-manager-state-machines.md |
| Backend journeys | J01–J22 in property-manager-cross-service-certification.md |
| Schema | 28 SQL migrations |
| Clients | Empty web and mobile targets. Property Operations uses Next, TypeScript and Flutter. Its browser sessions are domain specific. Shared auth frontend directories contain no implementation. |

## Boundaries and findings

- The gateway forwards a PM bearer to the PM live-session check. Property Operations owns the individual and business projections and final delegated decisions. Its legacy account-link consent flow does not supply cross-domain Ownesto IDs. No shared ID or tutorial progress contract found in gateway, shared or service sources.
- The generator emits open success data for every operation, even 204. All 44 source path parameters were emitted as UUID. P042, P249 and P255 omit handler queries. Anonymous embedded inputs also need flattening.
- P184–226 use professionalclient with authority checks at every request. Upstream schemas belong to Professional Services. Keep authority fields out of client inputs. Check null object handling, file access after revocation, query scoping and actual upstream schemas.
- Fieldwork loads at most 500 mandates before filtering or counting. Staff term and scope checks must hold across portfolio, task and dashboard reads. Dashboard dates affect calendar only. Performance and fee statements have separate windows.
- Artisan supply, professional quotes and payment allocations belong to their respective services. Use PM projections and readbacks. Verification cases reference scanned Media. Notification delivery, CF Meet availability, allocation settlement and identity decisions are asynchronous. Inspect event schemas in contracts/events/property-managers and worker inventory in ../property-manager-api-event-worker-inventory.md.
- Historical service tests and process journeys are distinct from client verification. This audit is a source inventory. Per-handler response reconciliation and live cross-service proof are open.

## Ownership

Worktree pm-delivery is isolated. Do not edit apps/property-operations, Marketplace or Artisan. Regenerate only the PM folder of shared Postman. Ownesto-v2 assets supply the palette, DM Sans, Fraunces and logos.

992f5819 adds 15 public account link and permanent ID routes, P271 to P285, bringing the totals to 285 public, 43 internal and 30 PM migrations. The shared domainkit routes use the central verification registry. Do not fork identity.

Post-audit additions through the Professional Services increment include P269–P270 for education, P271–P285 from shared identity and P286–P287 for mandate-scoped offering selection. Current public total 287, service-only 43. There are now 46 mandate source paths and 45 scoped professional proxies. Existing references in the original audit retain their numbers.

The preference addition brings Property Manager to 289 public operations, 43 internal operations, 31 migrations and 61 delegated catalogue entries. The owner reservation read also adds a separate service-only route to Property Operations. It is not a public PM operation.
