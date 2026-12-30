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
