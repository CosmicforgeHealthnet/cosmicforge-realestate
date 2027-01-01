# Navigation and feature directory

Personal web navigation includes Overview, Portfolio, Listings, Tenancies, Maintenance, Short lets, Professionals, Reports and Help. Business web navigation includes Overview, Portfolio, Professionals and Help. Workspace switching and account settings are always available from the signed-in header. The Flutter shell retains authorised property, business role and verification views and adds personal property drafting. Record search, additional dashboard customisation and coverage of the remaining operations are open.

## All tools

Both clients use the typed entries generated from apps/property-operations/feature-directory.json. Run python scripts/operations/property_operations/frontend_directory.py after edits. CI compares the generated clients to the source. Only connected destinations are listed. The directory uses local titles and keywords. It does not retrieve private records.

| Workspace | Tools |
|---|---|
| Personal | Portfolio, Listings, Tenancies, Short lets, Maintenance, Professionals, Reports, Settings, Help |
| Company | Portfolio, Professionals, Settings, Help |
| Company representative | Company destinations plus Team and access |

On web use All tools in the account header, Ctrl K or Command K. Enter opens a single match. Escape closes the dialog. On Flutter use the grid at the top of Home. Selecting a result in the sheet returns to the current session to check the destination before navigation. Help opens the workspace guide. Pins and the four recent tools are stored by account and workspace. Stored identifiers are filtered against live destinations before display. No access grants are derived from preferences. Individual role assignments, property filtering and operations remain server-authorised. A permission-aware cross-service record search remains a gap.

Enquiries is available in personal navigation and in both searchable tool directories. It opens a server-filtered queue. Customers remain in their own authentication domain and business members cannot use the personal route from a company workspace.

Manage linked accounts is in Settings, separate from Link previous identity and workplace membership. Requests and decisions use the signed-in account on either platform.

Viewings is available from the personal navigation and All tools directory. Listing-specific schedule creation stays in the listing editor.

Applications is reachable in the personal navigation and All tools on both clients. On narrow web screens the workspace navigation scrolls horizontally, the selected module scrolls into view and the labelled header controls use icons. The first header control opens the full directory.

Personal → Agreements is available from Home or All tools. The shared directory includes search terms for signatories, templates and activation. A direct agreement starts with an authorised property. Marketplace actions are absent from this directory.

Personal → Tenancies → Open tenancy contains Handover & term, Access inventory, Arrival inspection, Renewals, Move-out, Departure inspection and per-period Payment history. The directory indexes handover, inspections, arrears and renewals. Visibility follows the current tenancy status.

All tools → Property claims is searchable for personal principals and company representatives. Staff cannot enter this flow.

Personal → Maintenance → request. Available decisions depend on request and job state. Platform providers submit their own progress. Owner work history never offers provider acknowledgement.

Personal → Properties → Property details → Assets and servicing. Choose Schedule service on an active asset to carry the identifier and current interval into the new schedule.

Personal → Listings → Short-let listing → Stay rules, Nightly rates, Stay calendar. Personal → Short lets (Flutter Reservations) → Reservation → Extensions, Turnover, Damage claims. Availability of decisions follows the current reservation and related record states.

Personal and business → Professionals → My quote requests → Review request → Clarifications, conflict check and issued quotes. Permissions are evaluated by the workspace-scoped gateway. The independently authenticated professional supplies a conflict declaration and an issued quote.

Personal and business → Professionals → Mandates. The detail response is limited to 100 members and 100 changes. At the limit the UI identifies this boundary.

Mandate detail links to Safety warnings, Work approvals and Questions in both clients. These are contextual views of one agreement. The directory remains the starting point for professional work.

Professionals → Mandates → selected mandate → Invoices → invoice number → Review charge. Company approval is contextual to a selected charge.

My authority is available to active business members from Home and All tools. Personal workspaces have no access. The queue is hidden without an active direct read grant.

Delivered reports is in the Professionals directory in both workspaces. Property performance reports remain in Reports.

Select Documents on a mandate to open the client-visible document register. Only active and paused mandates allow delivery against client requests.

Professionals → Mandates → ended mandate → File handover on web and Flutter.

Professionals → My complaints. Professionals → Mandates → Service feedback.

Professionals → Professional appointments or Work timeline. The latter discloses its server limits and groups charges by currency.

My authority → Company structure appears for active verified business memberships with a current hierarchy read grant. The list preserves the server offset even when all items on a page are hidden.

My authority → Staff handovers is visible with current staff read grants. The existing Team and access view remains responsible for invitations.

Account settings use the personal account even when the last workspace was a business. Security activity and verification history page through 20 results. Sessions and sign-in devices use the service cap of 100. Push delivery registration is distinct from sign-in device trust.

Home → Customer inbox → open a property by original reference for Conversations or Customer reviews. Home → Customer inbox → Tenant works requests is independent of property import. The shared tool directory also matches messages, contacts, calls and reviews.

Property passports is a workspace tool on Home and in All tools. Professionals → Report consent has its own cursor and returns to Professionals.

Orders and suppliers is in both Home navigation and All tools. Catalogue search is scoped to the selected source property. Company ledgers include five server-side filters and use the last ID as the next cursor on full pages.

Sales is in the personal All tools directory on both clients and the personal web sidebar. Company sale actions remain separate work.

Ownership transfers is a personal tool reachable directly from web navigation and the searchable All tools directory in both clients. Filter pending or active properties and move between server pages.

The personal All tools directory includes Co-ownership and consent on both platforms. Web users can also open it in workspace navigation.

Disputes is in the personal navigation and All tools directory. Search terms include safety, case, evidence and fraud.

Property managers appears in the personal navigation and All tools directory. Search by mandate responsibilities, spending or oversight.

The desktop workspace sidebar supports a compact icon rail. Workspace name remains visible in the header when collapsed. Small screens keep the horizontal workspace navigation. Short pages begin at the top of the main region independently of navigation height.

Company offers appears in All tools and workspace search on both platforms for business workspaces. Pins and recent access use the shared directory entry. Site selection and mutations check effective grants. The register is specific to the selected company.
