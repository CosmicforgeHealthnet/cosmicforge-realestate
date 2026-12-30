# Dashboard specification

Personal Overview reads the owner dashboard aggregate using the current personal origin credential. It presents property and tenancy totals, property and listing status breakdowns, urgent work counts, separate rent and deposit figures, and the next 14 days. The property and listing status bars use keyboard-accessible buttons and a table. They preserve the status filter when opening individual records.

The company view uses canonical property records for selection and the company dashboard for the selected property and reporting period. It reports room nights and occupancy, cancellation and no-show rates when available. It uses the origin property mapping from the scoped gateway. Company portfolio-wide analytics, comparisons, action queues, additional modules and full mobile parity are open.

Both clients now read the personal dashboard and persist section selection and ordering through PUT /owner/dashboard/preferences. Action items stay visible. The preference update preserves the default property and does not change any ledger record. Only the web preference update has signed process evidence.
