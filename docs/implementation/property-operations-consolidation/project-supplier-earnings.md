# Project payables and supplier consent

## Who can read the amount

The original Owner or Business service calls `POST /internal/v1/vendor-artisan/project-supply/contracts/{id}/payables` with a signed service token, `sponsor_id`, the approved `schedule` and, after acceptance, the `receipt`. The path ID is the Professional contract ID. For an Owner the delegated actor must equal the sponsor and there can be no organisation. For Business the signed organisation must equal the sponsor. Property Operations first checks its own active property, tenant and grant permissions. Provider checks the retained schedule against its local request, principal, inspector, grant, contract and version. After handover Provider recomputes the original outcome and compares the digest. The earlier Professional proposal path remains closed after acceptance.

Each item in `data.items` has its own `reference_id`, line, request, payee account and workspace, category, gross ceiling in NGN minor units and evidence digest. A split order has separate items for each supplier award. The projection excludes equipment and any material order without an issued invoice.

| Item | Reference | Original gross and evidence | Additional `receipt_digest` |
| --- | --- | --- | --- |
| Material | Awarded order ID | Exact invoice from that award's seller for the dispatched quantity and price | Principal matches the invoice against all received quantities. |
| Trade | Confirmed booking ID | Accepted project quote for that request and committed amount | Independent project inspector accepts the completed visit and report. |

An issued invoice or accepted quote can support a proposal before a receipt exists. When the receipt arrives before the seller confirms a previously approved instalment, Provider permits that single addition. It still rejects any change to an existing receipt, payee, original invoice or quote, price or scope. A milestone requires receipt evidence. A final charge also requires the independently reviewed and accepted handover. The sponsor and Payment services control approval, cumulative limits, protection, collection, refunds and settlement.

## How a supplier confirms earnings

A workspace owner with a recently verified session calls `POST /api/v1/vendor-artisan/project-supply/{id}/earnings` with an `Idempotency-Key`. The path ID is the item reference above. The request names the original `source_domain`, `sponsor_id`, `grant_id`, `charge_id` and approved charge `digest`. The retained `/api/v1/artisan` alias dispatches the same command.

Provider reads the approved charge from the original authority using `GET /project-authorizations/{grant}/charges/{charge}?digest=…` under its signed internal prefix. An Owner read includes the exact `sponsor_id` query parameter. A Business read includes the original signed organisation. Both use a service principal. Provider independently verifies the current workspace owner, seller role, product or service scope, category and legal proof. The verified seller account or business workspace determines the wallet.

Payment receives one authority keyed by charge ID and bound to the approved digest. The net cap is the approved amount less tax and fee. Materials use `GOODS` and trades use `MILESTONE`. Customer deposits and externally recorded settlements cannot create a supplier earnings authority through this command. A successful response identifies the `authority_id` and approved `digest` and returns `earnings_ready: true`. This confirms only the registration. Use Payment's own receipt to determine whether money moved. Retry an uncertain registration with its original idempotency key.

## Evidence and limits

- `TestOwnerProjectPayable` and `TestProjectMaterialCompletion` cover two matched split awards and one separately delivered furniture invoice, original Owner and Business readbacks, wrong sponsor and caller, unconfirmed receipts, and refusal to convert project supply into managed-order invoices.
- `TestCompanyFieldTeams` covers the approved trade quote before completion, independently accepted work, company beneficiary registration and refusal to use the customer booking payment route.
- The three PostgreSQL fixtures verify exact payee, per-charge authority, net cap, replay and mismatched approval handling with local source, Verification and Payment doubles. `TestPropertyOperationsSignedRoutes` checks distinct sender, audience and delegation requirements for the consolidated transport. These fixtures exercise no external rails.
- `TestVendorArtisanPublicRouteCompatibility` includes a consolidated-only path for one development containing the actual verified grant property. It checks canonical property translation, independent inspection, Business milestone certification, binding of each evidence version to the same approved handover and refusal of missing or stale references. The milestone receipt is separate from project settlement evidence.
