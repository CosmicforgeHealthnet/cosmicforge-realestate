# Workspace dashboards and reports

## Access

`GET /dashboard` accepts a workspace ID and an optional `VENDOR`, `ARTISAN` or `ALL` view. `PUT /dashboard/preferences` records the selected view per actor and workspace. A stale preference falls back to the first authorized role. Every read resolves current membership, verified owner and staff accounts, active grants and approved unexpired categories. Staff need the matching report permission. All requires both roles and, for staff, both report permissions and combined reporting. It grants no mutation authority.

`GET /vendor/analytics`, `/artisan/analytics`, `/combined/analytics` and `/combined/alerts` select fixed views. The response includes allowed views, permission descriptors, navigation, queues, filters, source time and live metrics. Staff assigned to a warehouse cannot widen Vendor results beyond that warehouse. Branch filters exclude service records and mixed-transaction totals. Only an unambiguous single warehouse or category can receive a whole seller order. Orders without a unique attribution remain in workspace totals. Single-role access never returns the other role's analytics. No customer names, phone numbers, profile identifiers, wallet destinations or case evidence are returned.

## Measurement

All time ranges use an inclusive RFC3339 start and an exclusive end. The default is the trailing 30 days in UTC. The maximum is 366 days. This installation accepts NGN only. Money fields use integer minor units. A missing basis or zero denominator yields null or an explicit unknown status.

| Area | Definition |
| --- | --- |
| Sales | Cohorts use order, booking or custom-order creation, POS occurrence, rental start and supplier approval. Recognized collections require an upstream allocation or recorded cash receipt. Unnumbered register conflicts are excluded. Returned and voided receipts retain their original amount and adjustment so gross sales can be reconciled to refunds. Mixed seller and labour components each contribute their own amounts once. A distinct transaction counts their shared quote once. |
| Gross and net | Gross uses verified collections and recorded cash, less confirmed refunds and outstanding refundable deposits. Net also subtracts disclosed fee and tax, and remains unknown for incomplete, partially refunded or unpriced bases. Remaining unknown financial states include settlement and available payout. The latest source facts apply to the cohort. There is no independent ledger or historical settlement reconstruction. |
| Cost and margin | Costs include recorded period expenses and production costs. Margin on recorded costs subtracts both from known net. The report cannot infer missing merchandise costs, liabilities or payroll. Invoice obligations use issue time and keep payables and receivables separate. |
| Package variance | A stepped-up owner can approve one cost baseline per draft revision through `POST /combined/packages/{id}/budget`. A paid package requires both components. Comparable packages require an approved budget and expenses allocated to issued invoices for both components. Variance equals their recorded costs less budget. |
| Stock | Physical movement histories reconstruct opening and closing quantities per SKU and unit. Turnover equals handovers less restocked returns, plus net POS sales and project dispatches, divided by average endpoint quantity. The reversal uses the date stock was restored. No unit conversion is implied. Slow movers have stock now and no positive net sales in the interval. Up to 50 SKUs appear, ordered by movement. Weekly run rate uses net positive sales normalized to seven days. |
| Appointments | Completion divides completed by confirmed bookings. Quote acceptance counts accepted requests over requests with a quotation. A revised quote never creates a second request. Occupancy divides confirmed slots by nonclosed slots starting in the period. Assignment counts use unreleased shifts. |
| Quality | Rework counts bookings with a rework history. Late pickup compares inspection with the reserved end. Returns and product, workmanship and supplemental warranty claims attach to the original order or booking cohort. Appeals, escalations and revisits count distinct affected claims from their history, including those subsequently resolved. Complaint signals and incident records use their submission times. Repeat buyers have at least two distinct attributed transactions. |

## Freshness and exports

Interactive figures use one live SQL snapshot. A bounded worker refreshes the rolling workspace projection every five minutes for recently viewed workspaces. It drops inactive projections after 24 hours. `last_rebuild` is separate from the live query time. Workers lock queued rows, skip concurrent leases and emit transactional projection or export events.

`POST /reports/exports` accepts the same filters and requires current step-up. `GET /reports/exports/{id}` returns pending status or a JSON attachment. Snapshot generation and download recheck workspace and branch permissions. A download is bound to the original verified session for 20 minutes. The worker deletes expired exports.

`POST /analytics/recommendations` returns versioned deterministic suggestions and their aggregate evidence. No external AI call, automatic dispatch, inventory order, regulated decision, fee change or payment action occurs. Route and job suggestions identify review queues. They do not perform geographic optimization or select a worker.

Focused Provider race tests are `TestDashboard` and `TestSolarPackage`. Multi-process journeys, geographic routing, richer forecasting and authoritative reversal and settlement joins remain separate evidence requirements.
