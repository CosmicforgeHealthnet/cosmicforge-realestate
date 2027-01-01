# Authority checks

| Subject | Enforced boundary |
| --- | --- |
| Anonymous | Registration and supported challenge operations only |
| Personal | Current account and active assignment, source checks at commit |
| Firm | Live membership dates, role capabilities, mandate grants and firm state |
| Field officer | Assigned work with source authority, online receipt for submitted work |
| Agreement and handover | Manager party, live mandate response role for firm handover |
| Platform services | Service JWT and delegated actor where required. No client access |

Use DELEGATED_ACTION_COVERAGE.csv for source capabilities, target record, approval, MFA and amount rules. UI visibility is advisory. Full role and property isolation tests, including review of aggregate reads and revocation during offline work, are pending.

Task review needs report.submit and separation from the assignee. Reassignment and cancellation require dispatch.assign for company mandates. The assignee may block their own task while they retain the operational grant. A past assignment alone grants no permission.

Scoped P057 record_views lists permitted property views separately from command items. Owner rent.view and Business residential:write require the relevant tenancy staff scope. A rent-only Owner assignment shows both obligations without allowing tenancy edits. A reporting grant alone opens neither balance. Changing or revoking the source grant still takes precedence on every source read.

## Professional services commissioned through a manager

The authenticated principal can list assigned requests, inspect one and accept an exact quote with step-up. Property Operations verifies the active assignment and property. Business also verifies the company and user's rights. Professional Services matches the assignment reference, property, request organisation and originating mandate. A manager cannot select a different assignment, sign for the principal, enter the property by confirming a visit, charge the owner or remove a dispute the principal opened.

The manager can follow the resulting case while their original appointment still authorises professional work. They can complain, escalate and appeal in that assignment. The manager and the underlying owner have separate complaint records. The reviewer operates through the existing internal service only. An acknowledged hazard still requires a separate resolution.

A Business assignment may explicitly include professionals.appoint. This is intentionally separate from the company professional:write permission. The company grants it through the scoped manager assignment and independent activation approval. The existing service defaults do not add it. Staff also need their PM firm scope. The service rejects future, expired and revoked assignments before professional access.
