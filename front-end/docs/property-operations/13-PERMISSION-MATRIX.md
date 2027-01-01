# Permissions

Canonical account actions require an authenticated account session. Workspace origin adoption also requires authoritative verification and the backend's eligible role and membership rules. A scoped property read requires a current grant on the selected workspace. Business analytics requires the actual `analytics:read` capability for the mapped source property. Owner reports and listing commands require the original owner-domain capabilities. The gateway and domain services authoritatively check the action.

The browser fixture exercises one individual, one representative and one staff workspace. Current backend tests separately exercise revoked company sessions, scoped actions and membership loss. Complete interactive checks for all role, spending, delegation and approval combinations are open.

Company verification and team management require a current representative origin for the exact company. Initial team setup additionally requires DRAFT or KYB_PENDING. The business service enforces prior activation, delegated access, recent proof and independent approval. The active team view requires a verified membership. Delegated staff administration is still outstanding.

Personal inquiries use portfolio read for the list and the leads.manage read and mutation checks at property scope for detail and decisions. See origins/owner/internal/usecases/leads.go. A PATCH carries the current revision. Commands carry a retry key. Customer intake is a signed Marketplace test fixture only.

Viewing slots use property-scoped viewings.manage read or mutation checks in owner/internal/usecases/viewings.go. A slot may be at most eight hours and capacity is limited to 200.

J31 uses the canonical session. Only the four other products in services/verification-service/internal/ownesto/links.go are offered. Acquisitions are limited to Marketplace and engagements to Artisan or Professional Services. Owner-held property, project and record scopes require separate consent. The submitted version and incoming consent hash bind approval to displayed terms. Reporting an active link suspends sharing for review. Restoring requires can_restore and recent confirmation.

Viewings require portfolio read for the queue and property-specific viewings.manage read or mutation via owner/internal/usecases/viewings.go. Occupied-property consent is recorded by reference. Supplying a manager reference grants no additional delegation. The service validates the assignment.

Rental applications use owner portfolio read to list and property-specific CapApplicationReview for detail and screening. CapApplicationDecide governs the decision. CapOffersManage governs offers. The server validates current authority, listing price version, applicant action and state transitions. Automated flags are displayed only as advisory evidence. Company offers have a separate contract.

Personal agreements use owner portfolio read for the queue and legal template read for active templates. Detail and history require read access to CapAgreementsManage. Mutations require the corresponding action on the property. Only drafts allow signer changes per SetAgreementParticipants in owner/internal/usecases/agreements.go. A seller or landlord cannot confirm for a Marketplace counterparty.

Purchase claims added after 475ed5a0 use a separate canonical account context. Candidates require a current acquisitions.read link to Marketplace. Check the recipient workspace and the legal buyer before claiming. Seller access resolves the current verified workspace scope and the original seller. See services/property-operations-service/internal/app/property_claims.go and internal/passport/claims.go. The separate Marketplace customer endpoints cannot use owner credentials.

A claimant can withdraw their own claim from the account context. This action checks ownership of the claim, version and permitted state. It skips the receiving workspace and link check in propertyClaims.act. Starting a claim and confirming receipt still require a matching recipient workspace.

Personal tenancy reads and mutations require an owner bearer with property-scoped CapTenancyManage. Payment history and rent obligations require CapRentView. Decisions use CapTenancyManage. Tenant acknowledgement, payment receipt projection and dispute arbitration remain with their actual actors.

Deposit detail requires Read(CapRentView), proposals require Do(CapTenancyManage), concessions require Do(CapDisputesManage). Notice list and commands require CapNoticesIssue. Legal templates require ActLegalTemplatesRead. The application cannot attest platform delivery.

Property claims use the canonical account and selected party. Match company registration against the selected verified company. Seller reads and objections require the original workspace. The service enforces party eligibility and claim ownership.

Individual property routes require owner origin access and CapUtilitiesManage (Read for lists, Do for changes). Utility type and unit remain fixed after creation. Account changes and bill transitions carry If-Match. Records and readings are matched to the selected property and account.

Personal service charges require owner origin access with CapServiceCharges read or write. The service validates property scope. Draft modifications, approval and closure use the last read version. Append-only entries require an open approved budget. Delegated manager approvals remain independent.

Maintenance detail and changes use CapMaintenanceReq reads. Triage, sourcing, self-sourced quotes and job events, cancellation and warranty use CapMaintenanceReq writes. Approvals, change proposals and decisions, completion, tenant splits and external receipts use CapMaintenanceApprove. Offering a split also requires a fresh step-up. The server checks authorisation and current terms on every request.

CapAssetsManage controls register and schedule reads and writes. Reports require CapPropertyView for reading and CapPropertyEdit for decisions. Retired schedules and closed or approved reports cannot be edited.

For J19 the personal bearer is issued for the selected individual workspace. Owner service enforces CapShortletManage on settings, inventory reads and turnover, CapPricingManage on date rates, CapAvailability on calendar changes and CapShortletBookings on stay, extension and claim operations. The exact routes and aliases are in 12. A listing ID is never inferred from a similar property address.

Professional decisions use the canonical personal or business professional-services prefix with a current scoped session. Request detail, discussions, conflict decisions and quote acceptance require different grants. See the exact route requirements in 12. A request visible to staff implies no company-wide financial authority. No signature confirms a charge.

Mandate reads and writes keep the current workspace bearer. The company grant and recent second factor requirements appear in 12. The interface limits actions by state. The service remains the authority for fresh credentials and role grants.

A professional work decision needs the current party, an active or paused mandate, the exact pending item and digest, and the origin’s binding authority. Personal commitments require recent second factor. Acknowledgement requires an open warning. Only an open question from the professional can be answered. Company customer communications require support:read or support:write, and reviews require reviews:read or reviews:write at the relevant property. Works permissions resolve the verified holder account or organisation. See customer_relations.go and customer_projects.go.

Professional charge decisions stay in the current personal or company origin. Company approval checks the organisation, amount, operation and digest before sending a versioned decision. Eligibility, separation of duties and step-up remain service decisions.

My authority resolves the current verified business source and reads /api/v1/business/staff/me with the matching origin token. The queue uses the canonical scoped token. The UI checks direct grants for the exact target or inherited company grants, denies, amount and currency, previous reviewers and requester. The service enforces live role, timing, MFA, delegated powers and separation of duties. Delegated-only and intermediate inherited authority can require further client support.

Report access is bound to the current professional client and workspace. The service records reads and checks each file request. A mismatch in mandate, report, revision or manifest blocks acknowledgement.

Document lists require the current client identity, STANDARD confidentiality and client visibility. Quarantine blocks downloads. Re-check the target document and mandate before a new revision. The source service controls scanning and final authority.

Handover requires a scoped client, a previously accepted ended mandate and a different eligible active successor. The service enforces client and origin restrictions.

Client-scoped complaints require a matching record, mandate and version on the selected page before a decision. A proposal is required for acceptance. An unanswered complaint can escalate only after the response deadline. The service adjudicates eligibility and repeat objections.

Client-scoped booking and timeline. Entry permission applies to the scheduled professional or named representative. No automatic property access on confirmation.

Hierarchy reads require hierarchy:read. Mutations check direct or inherited company hierarchy:write and deny precedence. Child creation also requires a fresh active parent. Status change controls require company authority. The service enforces resource boundaries and recent authentication.

staff:read and server scope checks gate the directory and individual history. staff:write and recent MFA are required on handover start, completion and adverse membership decisions. Successor acknowledgement requires the designated membership and recent authentication. No rights transfer by acknowledgement.

Owner origin access is issued by the unified account. Session and device changes recheck the selected account records. Remote sign-out and device removal refuse the identified current sign-in. Trust requires fresh proof when requested by the service. Only the authenticated recipient can remove a push device.

Customer inbox · A current workspace token selects the origin reference page. Conversation and review lists are requested by source_property_id. The service checks the current holder and company support:read, support:write, reviews:read or reviews:write on the property. Clients conservatively show actions backed by direct property or inherited company grants with no matching deny and no amount limit. The workspace works register is limited in these clients to OWNER and REPRESENTATIVE pending clarification of ordinary staff scope. Its service currently checks ownership or organisation through seller and projects.Holder without a distinct staff capability.

Passport actions use live property scope and retained owner authority. Business properties require property:read/write for records, offers and sharing, content:read/write for reviews and cases. Company report consent uses professional:read/write. Specific grants, version checks, fresh factors and backend denials still apply.

Projects require the canonical site and retained owner checks. Business requires finance:read at company and projects:read on site. Creating adds finance:write and projects:write. Approval, schedule and revocation require finance:approve and projects:write. Commercial approval must be supplied for company ceiling and schedule approvals. The origin enforces budget and identity, current authority, company and consent rules.

Site review uses scoped project authority. Business acceptance requires finance:approve, projects:write and commercial approval, plus development scope when attaching a milestone. Defects require project read or write as applicable. Business aftercare requires finance:read plus projects, housekeeping and maintenance rights on the property. Authority and version checks remain with the origin.

Project payments require the scoped property authority and grant. Company controls additionally check projects:write and finance:write and retain commercial expense approval. A grant or handover decision alone never initiates a payment.

Supply orders use the primary verified ownership version in Personal. Company catalogue uses maintenance:read, order reads add company finance:read. Commands use maintenance:write with finance:write or finance:approve, and commercial approval where required. Proposals resolve the active inventory node under property:read and bind the chosen budget line. Amount-limited or indirectly inherited permissions outside this conservative projection still require fuller coverage.

Supplier site actions require personal ownership authority or current company finance:write and maintenance:write. Handover additionally checks finance:approve for companies. Review of submitted work checks maintenance:approve. Server authority, recent verification and current order state remain mandatory.

Request publication checks current source ownership and co-owner consents for individuals. Company requests require maintenance access to the property and company finance permissions for the action. Company publication requires finance:approve and the server’s independent commercial approval. An amount-limited grant alone cannot satisfy the company check without a specified amount at that authorisation step.

Policy history and detail require policies:read. Creating and revising require policies:write on the selected scope. Activation requires company-wide policies:write. The origin enforces current authority, permissions, policy version and separation of duties. Unsupported or denied changes are refused.

A company buyer needs applicable supply approval access and approvals:create in the active company to submit an independent commercial expense request. The server verifies the requester and linked decision when applying the approved reference.

Personal profile, private contacts and account status use the current account’s owner origin proof. The service applies ActProfileRead to reads and ActProfileWrite to mutations. A published profile or trusted contact confers no company or ownership authority. The four account eligibility checks never authorise an operation on their own.

Sales require the personal OWNER role. The current workspace token selects the personal sale register, detail and diligence handlers. The owner origin proof is minted for creation and status changes. The service enforces ActPortfolioRead, primary owner CapSaleManage and transaction-specific consent, verification and authority. The four equivalent origin paths are traced to professional_work.go and routes_sale.go in the matrix.

Personal data rooms use the current workspace and sale management capability. The sensitive grant action can demand fresh proof. A grant requires explicit categories, purpose, recipient domain and ID, expiry and confirmation.

Offer acceptance and counter-offers require seller authority, identity policy and any applicable co-owner consents. Transfer requires fresh proof and separate ownership authority. Unit transactions cannot transfer a whole property.

Transfer list and acceptance rely on the current personal account and verified email. Case actions check the current property, case and version. Opening and evidence submission require fresh proof when challenged. No client decision can approve an ownership change.

The 30 representative capabilities are generated directly from DelegableCapabilities in the owner's authz/property_rules.go. Run `python scripts/operations/property_operations/frontend_grants.py --check` to detect drift. Owner-only authority, transfer, payout, manager assignment, property archive and sale capabilities cannot be selected. Party changes require owner.sensitive_grant and property ownership management. The backend evaluates co-owner thresholds.

Privacy uses the signed-in personal owner's origin access. ActPrivacyRequest covers records and preferences. ActPrivacyVerify requires step-up. Case decisions belong to operators.

Disputes require personal OWNER context. The service verifies ActAccountDispute and record ownership for existing cases. Creating a property case requires CapDisputesManage on its resolved property. Only personal account and payout targets use ActAccountDispute on creation.

Manager proposals and assignment writes use manager.assign and co-owner consent where required by the service. Generate the five role ceilings from delegation.go and intersect with the 30 delegable permissions in frontend_grants.py. Empty selections are invalid. Review requests use their current property, version and digest.

J11 · Search and profile via owner ActManagerSearch or published directory with no bearer. Owner quotes and appointment decisions require manager.assign across the attested scope. Server rechecks mutable property on appointment.

J11 uses manager.assign for the affected properties. The effective role grants come from the owner service’s default role sets. Disclose requested capabilities separately, including the absence of opt-in access.revoke and pricing.manage from the default short-let role.

Report and invoice reads require manager.assign read access. The report comment service checks the same read capability. Rating, complaints and fee changes require manager.assign action authority. The property-manager service verifies the relationship. Checkout additionally requires authority over the invoice and an eligible beneficiary.

Customer records require the holder or business pms:read on the selected property and pms:write to make changes. Media validates the holder's verified origin uploader and organisation after the property and deal checks.

Personal records verify the selected canonical mapping and original property identity. The source checks property.view or the specific ownership, assets or utilities read policy. Company inventory honours structure, property and descendant permissions, with no parent name lookups outside the visible page.

Guest requests require current business membership, a mapped property and pms:read. Sending also requires pms:write. The gateway translates the canonical property filter. For an answer the service looks up the stored request in the same organisation, checks the property grant, then delegates to the existing booking rules.

Personal advice requires the active OWNER workspace. The service uses portfolio read for the register and the property professional capability for appointment decisions. Both clients recheck the selected practitioner and current appointment. The service enforces property and sale authority, version and grant lifetime. Professionals retain their own sign-in.

Company advice checks professional:read and professional:write, data_room:grant for access changes, sales:read and sales:write for transaction conditions, and effective property scope. Generated owner actions in frontend_company_work.py preserve second-factor, separation, evidence and reference rules from business_ops_domains.py.

Offer lists and details require content:read on the selected place. The clients check direct scope or inherited company grants and exclude deny entries. Parcel and development pickers also check parcel:read or development:read. Property drafts resolve the property again with property:read. Creation and ordinary changes require content:write. Return and publication require publication:approve. Publication additionally needs a fresh second factor and an independent reviewer. Server authority is final.

Inventory creation requires the appropriate write grant on the branch or parent. Edits require write on the node. Web and Flutter obtain fresh origin access and check organisation, capability and returned resource identity. The backend decides inherited access. Some deeper delegated grants are not yet reflected by client controls.
