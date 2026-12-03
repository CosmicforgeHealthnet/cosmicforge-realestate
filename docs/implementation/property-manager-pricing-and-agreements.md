# Property Manager pricing and agreements

How a manager's published prices become a locked quote, a signed agreement, source assignments and fee obligations, and how those fees are paid. Code: `services/property-manager-service/internal/pricing` (engine), `internal/catalogue` (packages and price books), `internal/appointments` (quotes, appointments, agreements, amendments), `internal/fees` (obligations, collection, payouts). Spec §§5, 6 and 15; journeys J03, J04, J05, J06, J15 and J21.

## 1. Price books

A manager (or firm) publishes a **package** (one service code and property category, immutable once published as a package version) and, per region, a **price book** holding one price rule. Publication needs a verified owner (identity or firm KYB), an active service area and active capacity for the same service, category and region.

The engine is deterministic and has no I/O. All money is integer minor units of one ISO 4217 currency; percentages are basis points with half-up rounding. A quantity the rule does not cover is rejected, never estimated.

| Model | Price | Notes |
|---|---|---|
| `FIXED_PER_UNIT` | `unit_amount_minor` × units | |
| `VOLUME` | tiered by unit count | `ALL_UNITS` (every unit at the rate of the tier the total falls in) or `MARGINAL` (each unit at its own tier's rate); tiers must be contiguous; a total that falls as units are added is refused unless the manager confirms it (`non_monotonic_accepted`) |
| `PORTFOLIO_BUNDLE` | fixed price for `included_units` | overflow `REJECT` or `PER_UNIT` |
| `WHOLE_PROPERTY` | per property | `max_units_per_property` discloses coverage |
| `PERCENTAGE` | basis points of a verified base | bases `VERIFIED_COLLECTED_RENT` or `SETTLED_BOOKING_REVENUE`, read from payment-service at billing; optional minimum and cap |
| `ONE_OFF` | per instance | interval `ONE_TIME` only |

Intervals: `MONTHLY`, `QUARTERLY`, `ANNUAL`, `ONE_TIME`. Taxes are itemised from a configured policy; inclusive taxes are shown, not added. `min_units` / `max_units` bound eligibility.

## 2. Quotes

The source (owner service or Business) asks PM for a quote over a **scope it attests**: properties it controls, each with category, ISO 3166-2 region and canonical unit ids (Business sends up to 50 properties and 2000 units each; a property without units counts as one). PM prices the scope against the published price book version (optionally pinned with `expected_price_book_version_id`, so a republished price cannot slip in), itemises every line, holds capacity for the quoted units and locks the quote until it expires. The last unit of capacity is won by exactly one quote (load test: 20 racers, one winner).

## 3. Appointment and agreement

1. The source appoints from the locked quote; the manager receives an appointment request and accepts or declines (declined or lapsed requests release capacity).
2. Acceptance builds **agreement terms**: parties, the exact package version, the attested scope, the itemised price and a term of `term_months` from billing start. The terms are an immutable agreement version with a content digest.
3. Each party accepts the **exact digest**; a stale digest is refused (409). When both have accepted, the agreement is `SIGNED` and waits for source authority.
4. The source creates its canonical assignments (Business: one per property, starting `PROPOSED`; activation needs the organisation's approval, evidence and MFA) and PM binds them to the agreement. The agreement is `ACTIVE` once the source's assignment is live; capabilities are granted and versioned by the source alone.

## 4. Amendments

Adding or removing units or properties, or changing add-ons, term or package (same service), re-prices on an amendment quote and proposes a new immutable agreement version with an effective date and disclosed proration:

`DRAFT → QUOTED → ACCEPTED_BY_PARTIES → PENDING_SOURCE → EFFECTIVE` (side states `REJECTED`, `EXPIRED`, `CANCELLED`).

Both parties accept the exact proposed digest; the source changes its assignments; the version becomes current only after PM reads the change back. The previous version stays in force until then. Signed terms never change retroactively; proration is billed as `PRORATION_CHARGE` / `PRORATION_CREDIT`.

## 5. Fee obligations

PM bills from the agreement version in force for each period, exactly once per agreement + period + charge type + instance (`MANAGEMENT_FEE`, proration lines, `ADDITIONAL_SERVICE` decided by the payer). Percentage fees use only verified, settled amounts read from payment-service. PM owns the fee terms and obligation context; payment-service owns collection, allocation, refunds and statements of record.

States: `DUE` → `COLLECTION_PENDING` → `VERIFIED` (allocated to the manager's authority, collected but not yet earned) → `SETTLED` (released on evidence). `DISPUTED` holds a fee; Admin decides (`WAIVE`, `RELEASE_HOLD`, `REFUND`). An unknown payment outcome is `PENDING_READBACK` and read back, never assumed.

## 6. Paying the fee

Decision (approved): the owner or the Business organisation pays inside CosmicForge through payment-service under the Admin-authored `MANAGER_FEE` policy (maker-checker, MFA).

- A fee is payable only after the manager's earnings wallet is registered at payment-service and attested by verification-service (`PUT /payout-beneficiary`).
- The payer's quote is locked for the payer's wallet (owner wallet; for Business, the organisation's wallet from `POST /api/v1/business/manager-fees/payer-wallet`, legal party `business-operations:<organisation>`), and a provider checkout is started.
- After the provider's signed webhook, the payer service allocates the manager's share to a beneficiary authority it issues for the canonical assignment; payment-service posts the policy's platform commission. PM reads the allocation back (`VERIFIED`).
- Finance attests the provider settlement. The payer service releases on `MANDATE`, `FEE_AGREEMENT` and `SERVICE_PERIOD` evidence. PM settles from payment-service's line state; the manager's net earnings sit in the manager's payment-service wallet.

Certified with real processes: owner payer `TestPMJ15ManagerFeePaidByOwnerRealProcess`; Business payer `TestPMJ04J15BusinessVolumeAppointmentAndFeeRealProcess`.

## 7. Termination and final fee

Termination opens a handover (`KEYS`, `DOCUMENTS`, `OPEN_TASKS`, `BALANCES`). `BALANCES` cannot complete while a fee obligation is unsettled, so a handover cannot hide an unpaid final fee (J21). Manager access revocation is allowed only where the mandate explicitly authorizes it (approved decision); otherwise the source revokes.
