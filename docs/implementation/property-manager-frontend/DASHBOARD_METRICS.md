# Dashboard definitions

P056 is the operational source for visible mandate counts, overdue tasks, open reconciliation, pending approvals, uncertain commands, task-state counts and assignee workload. These are current values across visible work. The date range changes the schedule only. The client groups visits by the local calendar day. The week strip selects a day and the agenda opens task detail.

P166 supplies its own performance period. P068 supplies earnings by currency. Manager earnings are distinct from rent and owner balances. P167 provides the portfolio readback. Do not compare snapshots as historical trends. Missing measures, advanced firm and branch filters, saved layouts, workload name resolution and complete filtered drill-down verification are pending.

Performance is scoped to the current account or finance-authorised firm. Choose 7, 30, 90 or 365 days. The browser and Flutter compare equal preceding periods. Capacity is a current snapshot and is excluded from historical comparison. Missing data is labelled unavailable. PostgreSQL calculates the median across all matched completion times and separately by priority. A fixture dashboard is in evidence/chromium-comparison.png.

After cc7d04d9, P056 supports optional firm_id in both clients. Mandate totals and freshness now use the same permission-scoped query as P167. Staff quick actions check role and scope, and exclude source-reserved operations. Task counts, schedule, workload and outstanding items use the selected firm when provided. The unfiltered view covers all visible work. No interval comparison is applied to current counts. The schedule still caps at 500. P167 supports q across property or mandate references and counts all filtered records even on an empty page.
