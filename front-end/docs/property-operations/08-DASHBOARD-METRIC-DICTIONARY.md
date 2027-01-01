# Dashboard metric dictionary

| Metric | Operation and basis | Calculation and scope | Destination |
|---|---|---|---|
| Properties | `GET /owner/dashboard` | Server count of distinct personal property access records valid at read time. Scope is the signed owner account. | Personal property register |
| Properties by status | Same owner aggregate | Current property counts keyed by server status. No client extrapolation. | Personal register filtered by the selected status |
| Listings by status | Same owner aggregate | Current server groups for entitled properties. | Personal listings filtered by supported status |
| Active tenancies | Same owner aggregate | Counts ACTIVE, RENEWAL_PENDING, TERMINATION_PENDING and MOVE_OUT_PENDING across the authorised property set. | Summary only |
| Identity check | Same owner aggregate | Latest identity verification projection. | Settings |
| Needs attention | Same owner aggregate | Source counts are shown separately. Includes overdue obligations, pending applications and records awaiting owner decisions. | Summary only |
| Rent collected, last 30 days | Same owner aggregate | Payment-service confirmations and recorded off-platform evidence. Amounts grouped by currency in minor units. | Summary only |
| Rent due, next 30 days | Same owner aggregate | Remaining scheduled, due and partial obligations due in the window. Amounts grouped by currency. | Summary only |
| Arrears and deposits | Same owner aggregate | Arrears uses currently overdue or partially paid obligations in the backend period, and deposits uses held amounts. Displayed separately by currency. | Summary only |
| Room nights and occupancy | `GET /business/dashboards`, `analytics:read` on the selected property | Reported available capacity less blocked nights, committed sold nights and occupancy in basis points. Explicit reporting dates. | Summary only |
| Cancellation and no-show rates | Same business aggregate | Server Annex H cohorts. Insufficient input yields unavailable. | Summary only |

The company endpoint can return a single currency label for an aggregate across reservations. Currency-sensitive business metrics are withheld pending evidence that the underlying scope is single currency or returns grouped values. Personal monetary figures never combine currencies.

| Metric | Permission and source | Calculation and scope | Destination |
|---|---|---|---|
| Authority reviews | Owner dashboard read | Server property_verification counts per review state at read time | Summary |
| Pipeline and operations | Owner dashboard read | Distinct server categories in portfolio.pipeline and portfolio.operations. Counts can overlap and are never summed. | Summary |
| Short-let revenue | Owner dashboard read | shortlet_revenue_30d in reported minor units over the backend 30-day window, separately by currency | Summary |
| Upcoming | Owner dashboard read | Individual returned calendar events for the next 14 days | Summary |

## Portfolio report

The personal report uses GET /api/v1/owner/reports/portfolio and owner ActReportsRead, with from and to dates. Counts are server-supplied properties, rentable and occupied units, active tenancies, open maintenance and disputes, overdue obligations. Occupancy divides occupancy_bps by 100 for display only and is unavailable without rentable units. Rent due, rent collected, arrears, deposits held, maintenance spend, professional fees and net income remain separate minor-unit maps. The service calculates net income as collected rent plus short-let revenue less maintenance and professional fees. See origins/owner/internal/usecases/reports.go for included statuses and time basis. Export is a separate action. Direct filtered-record drill-down is outstanding.

Manual late fee ceiling = floor(tenancy.rent_minor × legal-policy.rules.max_late_fee_bps / 10,000), calculated with integer arithmetic in tenancy currency per rent period. The current effective agreement supplies late_fee_minor. Shown only for overdue RENT in the personal tenancy ledger. Automatic policy, absent fee, excess fee or changed review prevent submission. Requires property, agreement and tenancy read access plus tenancy management to assess. Drill down to payment history.

Utility bill shares use utility-bills allocation and original_allocation returned in the bill currency. The service applies equal weights, basis points, fixed minor units or sub-meter consumption. The first party receives rounding remainders for weighted splits. Display the returned amounts separately for each bill period. No portfolio aggregation or payment recognition.

Service-charge period and currency belong to each budget. Budget detail displays total_expected_minor and per-category expected_minor, actual_minor, billed_minor, paid_minor and adjusted_minor from getServiceChargeBudget. Compare each separately in that currency and period. No summing categories across budgets or interpreting paid items as Payment Service receipts. Read requires CapServiceCharges. Open the recorded items for supporting entries.

Professional charges · GET personal or business professional-services/timeline for the client and optional property/project. Display the server’s per-currency minor-unit amounts for up to 200 mandates. Draft invoices excluded. Awaiting means PROPOSED. Approved combines APPROVED, COLLECTING and UNKNOWN. Paid combines PAID and PAID_EXTERNAL. Refunded uses refunded_minor. Disputed uses the full amount where disputed_at exists and overlaps other categories. No FX, netting or portfolio totals. Review individual charges under Professionals → Mandates → Invoices.

Completed maintenance in a property passport comes directly from GET /properties/{id}/passport → sections.completed_maintenance. It covers the service’s accepted owner jobs or verified business work orders for this property snapshot. No currency or period filter applies. Property read authority is required. Review the maintenance entries in Records. Ownership verification is a separate status and does not guarantee legal title.

Construction projects — Spending ceiling is the selected authority’s budget_minor in NGN. Scheduled ceiling is the sum of unique bill lines’ ceiling_minor for one inspector-checked schedule version, bounded by that authority. Values are commitments, with no paid, outstanding or available cash inferred. See GET /project-authorizations/{id} and /schedule, and the same project’s bill of quantities for detail.

Handover supply total comes from the approved outcome.supply_total_minor. Validate line totals in NGN against this value on receipt GET or acceptance. It is the agreed price and does not indicate payment. Workmanship terms and equipment deposit refunds belong to individual lines. Latest aftercare status and next due date are the returned linked records.

Project payments use the selected grant’s payables, preview and payment receipt. Amounts are in currency minor units. Gross includes tax. Separate the fee deducted from the non-tax portion, tax and beneficiary net. No aggregation across references or inference of settlement from checkout. Open the corresponding charge to refresh it.

Portfolio → Property details → Inventory summary reads getBusinessInventorySummary for one workspace property. visible_count includes permitted property, linked portfolios and visible descendants. Counts by kind and state are authoritative at read time. Active counts only include ACTIVE. Bar length is active divided by visible within each kind. No currency applies. Requires current property and structure read grants. Use Hierarchy or the matching unit, facility or room list to inspect records. Individual list pages cannot supply this total.
