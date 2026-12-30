# Screen register

| Screen | Web | Flutter normal entry |
|---|---|---|
| Welcome, sign-in, registration, code, MFA and required setup | Account entry | Passwordless entry |
| Device preferences | Settings | Settings |
| Contact changes and notifications | Settings | Account settings |
| Personal identity review | Settings | Open |
| Lost-contact recovery | Sign-in recovery | Open |
| Personal and company picker, company creation and invitation acceptance | Workspace picker | Workspace picker |
| Personal and company aggregate overview | Workspace Overview | Limited retained overview |
| Personal property list and draft creation | Portfolio | My properties |
| Canonical company property records | Portfolio | Properties with retained inventory view |
| Personal listing drafts and lifecycle controls | Listings | Open |
| Personal tenancy details and rent obligations | Tenancies | Open |
| Professional discovery and quote requests | Professionals, personal and company | Open |
| Maintenance reporting and short-let reservation readback | Maintenance and Short lets | Open |
| Portfolio report, queued PDF generation and authorised link | Reports | Open |
| Workspace tour and replay | Overview and Help | Open |

Web currently uses a single route with in-page navigation. Full deep-link and screen-state restoration are remaining work.

## Evidence review

The workspace chooser and settings open identity review on Flutter. Personal property details on both clients open ownership evidence and case history. File transfer and media completion are separate actions from identity submission or attachment. An attached property document needs a separate claim submission. The service supplies status and correction reasons.

Settings on both clients now includes Previous company identity. The flow requests current proof, company email verification, explicit consent and the methods returned for company MFA. Personal home includes a layout editor and a guided first draft.

## Company setup and team

Verify company opens the registration editor, incorporation certificate upload, evidence status and review controls. Set up initial team opens employees, role templates and pending invitations. After activation the representative can open Team and access from Home. Inviting an employee requires selecting grants and a reason. Revocation has a separate confirmation.
