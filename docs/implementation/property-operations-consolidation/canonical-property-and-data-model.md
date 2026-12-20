# Canonical property data model

Property Operations connects to one PostgreSQL database. The private Owner and Business namespaces preserve original UUIDs, relational graphs, migration histories, queues and signed obligations. The canonical schema owns account links, workspace membership, property identity, and the workspace grants that permit canonical access.

| Record | Identifier and authority |
| --- | --- |
| Canonical property | UUIDv7. Independent of a source property's UUID, address or display name. |
| Source reference | Origin plus original property UUID. The original property, children and relationship identifiers remain intact. |
| Workspace grant | Exact canonical property and workspace, state, expiry and authority evidence. |
| Source-backed grant | Exact source account, legal workspace where applicable, original property and verification case. |
| Match review | Ordered pair of canonical property records with independent decision and evidence. Open reviews create zero authority. |

Origin adoption requires a current legal workspace and the same active origin session. The property record and associated title evidence must belong to that origin. Owner adoption checks the primary ownership record, active property and matching property authority case. Business adoption checks the verified inventory node version, exact organisation and current representative. The canonical service reads the case back from Verification before creating the reference and grant. Retrying for the same source returns its existing canonical ID. Replaying a request cannot restore a revoked grant. Imported source evidence is rechecked on reads, so expired title, stale node authority and revoked legal membership stop access.

Original Owner property, unit and asset relations and the Business portfolio inventory graph remain available to their source handlers and test suites. A canonical detail response preserves that handler's DTO and supplies the checked canonical ID in `X-Canonical-Property-ID`. Direct ID lookups cannot transfer rights between the two origin namespaces. The [candidate API handoff](candidate-api-handoff.md) lists the available personal and Business reads, their source permissions and response formats.

A source record can be adopted independently without collapsing duplicate names or addresses. The migration review queue retains conflicting identities and candidate property matches without granting access. Cross-origin consolidation of a reviewed property, complete canonical graph traversal and conversion of delegated records require the remaining acceptance checks.
