<!-- Written by scripts/closure/marketplace_documents.py. Do not edit by hand. -->

# Database and migrations

Every service migrates only its own database. No service reads the tables of another one. The migrations below were added for the Marketplace; older ones are unchanged. Each has a way back that refuses to delete rows somebody relies on.

The Backend workflow applies all migrations to an empty database, and the migration tests of each service go up, down and up again. Marketplace fills new columns of old rows in the migration itself; places known before are read again from their source by the worker, in batches that can be interrupted (`Backfill`).

## `services/marketplace-service/migrations`

| Migration | Tables | What it is for |
| --- | --- | --- |
| `00025_account_links.sql` | `ownesto_profiles`, `ownesto_contact_codes` | Every account has one permanent Ownesto ID, kept in the registry of verification-service (ADR-0019). This table is what still has to be reported there: it is written in the transaction that creates or changes an account, so no account is forgotten when the registry is away. Accounts from before this migration are reported the same way. |
| `00026_market_properties.sql` | `market_properties`, `market_property_changes`, `market_stay_days`, `market_preferences`, `market_saved_properties`, `market_saved_searches`, `market_recent`, `market_alerts`, `market_alert_progress`, `market_comparisons`, `market_comparison_shares`, `market_comparison_notes`, `market_area_indicators` | What Marketplace knows of the places that owners and companies offer. The origin stays the authority: a row is a copy of its last public statement, hidden as soon as the origin withdraws it or the proof behind it ends. |
| `00027_market_records.sql` | `market_records`, `market_record_steps`, `market_record_sync`, `market_applications`, `market_record_actions`, `market_circles`, `market_circle_members`, `market_circle_records`, `market_circle_messages`, `market_expenses`, `market_expense_shares`, `market_expense_payments` | What a customer has open with owners and companies: viewings, applications, offers, leases, purchases, stays and what follows from them. The origin decides every state; this is a copy that lists, calendars and alerts read. |
| `00028_market_customer.sql` | `market_trust_items`, `market_trust_shares`, `market_trust_reads`, `market_consents`, `market_cases`, `market_case_entries`, `market_utilities`, `market_utility_readings`, `market_utility_bills`, `market_closures` | What a customer can show about themselves. basis says what stands behind an item: only VERIFIED was checked by the Verification service. |
| `00029_market_stays.sql` | `market_booked_nights` | A hotel offers several kinds of room through one connection. Each listing keeps its own content and calendar, and one that is paused leaves the others on sale. |
| `00030_market_benefits.sql` | `market_partners`, `market_partner_products`, `market_partner_requests`, `market_partner_steps`, `market_settings`, `market_safety_shares`, `market_deposit_keepers`, `market_reward_programmes`, `market_referral_codes`, `market_referrals`, `market_reward_entries`, `market_reward_uses`, `market_handovers` | Optional finance and insurance of partners. Marketplace shows terms, asks with the customer's consent and shows the partner's own decision. It lends nothing, insures nothing and decides nothing. |
| `00031_search_order.sql` | — | A search reads the first places of an order from an index instead of weighing every match. Without words, the freshest statement comes first; a picture and complete charges each count like a week. |
| `00032_similar_places.sql` | — | Places like one place: the nearest prices of the same city and type, of the city and of the region, without reading every place of a large city. |

## `services/property-operations-service/migrations`

| Migration | Tables | What it is for |
| --- | --- | --- |
| `00011_account_links.sql` | `ownesto_profiles`, `ownesto_contact_codes` | Every account has one permanent Ownesto ID, kept in the registry of verification-service (ADR-0019). This table is what still has to be reported there: it is written in the transaction that creates or changes an account, so no account is forgotten when the registry is away. Accounts from before this migration are reported the same way. |
| `00012_market_desk.sql` | `property_operations.legal_reviews`, `property_operations.legal_review_events`, `property_operations.publication_rules`, `property_operations.risk_cases`, `property_operations.risk_case_events` | What stands between a property and the public, and one reading of every record that names a Marketplace customer. The origins keep the records; nothing here copies them. |
| `00013_acquisitions.sql` | `property_operations.acquisitions`, `property_operations.acquisition_parties`, `property_operations.acquisition_consents`, `property_operations.property_claims`, `property_operations.acquisition_events`, `property_operations.claim_notices`, `property_operations.property_lineage` | A completed purchase of a Marketplace customer. It exists before the buyer has an account here. Payment, closing, possession, the review of the title and the official registration are different facts: the first, third and last are read from the sale; only a person decides the review. |
| `00014_customer_projects.sql` | `property_operations.works_permissions`, `property_operations.customer_projects`, `property_operations.customer_project_consents`, `property_operations.customer_project_people`, `property_operations.customer_project_units`, `property_operations.customer_project_works`, `property_operations.customer_project_schedules`, `property_operations.customer_project_milestones`, `property_operations.customer_project_files`, `property_operations.customer_project_changes`, `property_operations.customer_project_aftercare`, `property_operations.customer_project_events` | Building work that a Marketplace customer commissions. It needs no account here: the authority is a bought place whose title was cleared and whose right to build was confirmed, or the holder's permission to a tenant. |
| `00015_customer_relations.sql` | `property_operations.customer_threads`, `property_operations.customer_thread_messages`, `property_operations.customer_calls`, `property_operations.place_reviews`, `property_operations.place_review_events` | What a customer and the holder of a place say to each other. A conversation belongs to one record of the customer and ends with it. |
| `00016_customer_access.sql` | `property_operations.access_passes`, `property_operations.access_pass_events`, `property_operations.deal_files`, `property_operations.deal_file_reads`, `property_operations.remedies`, `property_operations.remedy_events`, `property_operations.financing_statuses` | How a customer gets into a place for one record of theirs. The holder of the place operates the locks; this is the permission, its limits and its history. It ends with the record, whatever the lock still accepts. |
| `00017_occupancy_changes.sql` | `property_operations.occupancy_changes` | leaves, another one joins. The tenant asks, the holder of the place decides, and who joins agrees to the words of the addendum. The tenancy stays with whoever signed it. |

## `services/property-operations-service/origins/owner/migrations`

| Migration | Tables | What it is for |
| --- | --- | --- |
| `00044_account_changes.sql` | — | Changed accounts are looked up by time, to keep their linked accounts right. |
| `00045_market_desk.sql` | — | The customer desk reads every record of one Marketplace customer. |
| `00046_customer_collections.sql` | `customer_collections`, `ended_collections` | What a customer started to pay from their own account. The accepted terms and the intent stay in the financial bindings; this row says who asked and whether the money that arrived was divided among the owners. |

## `services/property-operations-service/origins/business/migrations`

| Migration | Tables | What it is for |
| --- | --- | --- |
| `00061_market_offers.sql` | `market_offers`, `market_offer_checks`, `market_customer_actions` | Company offers of property for sale, rent, lease and off-plan purchase, and one reading of every record that names a Marketplace customer. The offer has its own state guard; the records keep theirs. Staff drafts never reach it, and next_actions is the only list of what a customer may do with a record. |
| `00062_stay_desk.sql` | `stay_desk_requests` | What a guest who booked through Marketplace asks of the hotel. A request changes no booking, room or bill: staff answer it, and use the existing reservation, stay and folio commands for what they agree to. |
| `00063_customer_collections.sql` | `customer_collections` | Payments that a customer started on a receivable that the company's finance staff approved. The obligation stays the one record of what is owed. A row only follows its payment until the money is settled. |

## `services/verification-service/migrations`

| Migration | Tables | What it is for |
| --- | --- | --- |
| `00008_ownesto_registry.sql` | `ownesto_accounts`, `ownesto_link_requests`, `ownesto_links`, `ownesto_link_blocks`, `ownesto_link_events`, `ownesto_link_alerts` | of the five applications. It never decides who a person is: identity cases stay in verification_cases, accounts and sessions in their own services. A contact point is kept only as a keyed digest. |

## `services/media-document-service/migrations`

| Migration | Tables | What it is for |
| --- | --- | --- |
| `00004_copies.sql` | `media_copies` | for it. The original never changes and its checksum stays the evidence. |

## `services/payment-service/migrations`

| Migration | Tables | What it is for |
| --- | --- | --- |
| `00016_opened_pages.sql` | `collection_checks` | When the provider was last asked about a payment page that was opened. The provider's notice can get lost, and the customer may never come back. |

## `services/notification-service/migrations`

| Migration | Tables | What it is for |
| --- | --- | --- |
| `00020_account_links.sql` | — | Messages about linked Ownesto accounts. They go to both sides and are security notices: a person cannot switch them off. |
| `00021_marketplace_property_notices.sql` | — | Never send an address, a price, a name or a direct link. |
| `00022_property_claim_notices.sql` | — | The summary names no property, person or price. |

## `services/professional-services-service/migrations`

| Migration | Tables | What it is for |
| --- | --- | --- |
| `00027_account_links.sql` | `ownesto_profiles`, `ownesto_contact_codes` | Every account has one permanent Ownesto ID, kept in the registry of verification-service (ADR-0019). This table is what still has to be reported there: it is written in the transaction that creates or changes an account, so no account is forgotten when the registry is away. Accounts from before this migration are reported the same way. |
| `00028_customer_projects.sql` | — | A Marketplace customer may commission building work on a place whose right to build Property Operations confirmed. |
| `00029_manager_repeat_requests.sql` | — | A management mandate outlives a declined, expired or withdrawn enquiry. Preserve the original mandate reference on each historical request. All other sources keep the original uniqueness rule, including closed work. |
| `00030_manager_disputes.sql` | — | Existing holds remain under the control of the original principal. |

## `services/vendor-artisan-service/migrations`

| Migration | Tables | What it is for |
| --- | --- | --- |
| `00214_account_links.sql` | `ownesto_profiles`, `ownesto_contact_codes` | Every account has one permanent Ownesto ID, kept in the registry of verification-service (ADR-0019). This table is what still has to be reported there: it is written in the transaction that creates or changes an account, so no account is forgotten when the registry is away. Accounts from before this migration are reported the same way. |
| `00215_customer_projects.sql` | — | Materials, equipment and trade work may serve a Marketplace customer's approved project. |

## `services/property-manager-service/migrations`

| Migration | Tables | What it is for |
| --- | --- | --- |
| `00029_guide_progress.sql` | `manager_guide_progress` | Education state has no effect on account, mandate or verification state. |
| `00030_account_links.sql` | `ownesto_profiles`, `ownesto_contact_codes` | Every account has one permanent Ownesto ID, kept in the registry of verification-service (ADR-0019). This table is what still has to be reported there: it is written in the transaction that creates or changes an account, so no account is forgotten when the registry is away. Accounts from before this migration are reported the same way. |
| `00031_dashboard_preferences.sql` | `manager_dashboard_preferences` | Presentation settings only. No account data, metrics or authority snapshots. |
| `00032_used_approvals.sql` | — | Both authority services return USED after consuming an exact approval. |
| `00033_visitor_receipts.sql` | — | Older deployments could keep one-time visitor codes after check-in. Only pending deliveries can still need that secret for a signed retry. |
| `00034_offline_receipt_binding.sql` | — | Existing receipts cannot reconstruct an original checklist or evidence body. |

## States

The states that the database itself allows in the new tables.

| Table | Column | States |
| --- | --- | --- |
| `market_properties` | `state` | LIVE, PAUSED, ENDED |
| `market_alerts` | `push_state` | PENDING, ACCEPTED, SENT, PARTIAL, FAILED_FINAL, SUPPRESSED, EXPIRED, UNKNOWN, SKIPPED |
| `market_applications` | `state` | DRAFT, SUBMITTED, DISCARDED |
| `market_circle_members` | `state` | INVITED, ACTIVE, DECLINED, EXPIRED, LEFT, REMOVED |
| `market_trust_items` | `state` | ACTIVE, UNDER_REVIEW, VERIFIED, REJECTED, EXPIRED, WAITING_FOR_REFEREE, DECLINED_BY_REFEREE, CHALLENGED, WITHDRAWN |
| `market_cases` | `state` | OPEN, IN_REVIEW, INFORMATION_NEEDED, DECIDED, APPEALED, CLOSED, WITHDRAWN |
| `market_utility_bills` | `state` | OPEN, PAID_OUTSIDE, DISPUTED, CORRECTED, NOTICE |
| `market_closures` | `state` | BLOCKED, WAITING, CANCELLED, CLOSED |
| `market_partners` | `state` | ACTIVE, SUSPENDED |
| `market_partner_products` | `state` | LIVE, WITHDRAWN |
| `market_partner_requests` | `state` | SUBMITTED, NEED_INFORMATION, OFFERED, ACCEPTED, ACTIVE, SETTLED, EXPIRED, DECLINED, WITHDRAWN |
| `market_safety_shares` | `state` | WATCHING, OVERDUE, SAFE, HELP, WITHDRAWN |
| `market_reward_programmes` | `state` | LIVE, ENDED |
| `market_referrals` | `state` | JOINED, REWARDED, REFUSED, REVERSED |
| `market_reward_uses` | `state` | REQUESTED, GIVEN, REFUSED |
| `market_handovers` | `state` | PROPOSED, ACCEPTED, DECLINED, REPLACED |
| `property_operations.legal_reviews` | `state` | REQUESTED, INFORMATION_NEEDED, CLEARED, REFUSED, REVOKED, REPLACED |
| `property_operations.risk_cases` | `state` | OPEN, HELD, ANSWERED, APPEALED, CLEARED, CONFIRMED |
| `property_operations.acquisitions` | `state` | OPEN, HELD, ATTACHED, TRANSFERRED |
| `property_operations.acquisitions` | `title_state` | PENDING, UNDER_REVIEW, CLEARED, INSUFFICIENT, CONTESTED |
| `property_operations.acquisitions` | `build_state` | NOT_ASKED, ASKED, CONFIRMED, REFUSED |
| `property_operations.acquisition_parties` | `state` | INVITED, CONFIRMED, DECLINED, REMOVED |
| `property_operations.property_claims` | `state` | REQUESTED, EVIDENCE_REQUIRED, UNDER_REVIEW, APPROVED, ATTACHED, CONFLICT, REJECTED, WITHDRAWN, EXPIRED, CONTESTED |
| `property_operations.claim_notices` | `state` | DUE, HANDED_OVER, REFUSED, NO_ADDRESS |
| `property_operations.works_permissions` | `state` | REQUESTED, GRANTED, REFUSED, WITHDRAWN, REVOKED |
| `property_operations.customer_projects` | `state` | DRAFT, ACTIVE, COMPLETED, CANCELLED |
| `property_operations.customer_project_people` | `state` | INVITED, ACTIVE, DECLINED, ENDED |
| `property_operations.customer_project_units` | `state` | PLANNED, BUILT, NOT_BUILT |
| `property_operations.customer_project_works` | `state` | PENDING, APPROVED, REVOKED |
| `property_operations.customer_project_milestones` | `state` | PLANNED, IN_PROGRESS, REPORTED, INSPECTED, FAILED, REWORK, HELD, ACCEPTED, DROPPED |
| `property_operations.customer_project_files` | `state` | LIVE, REPLACED, WITHDRAWN |
| `property_operations.customer_project_changes` | `state` | PROPOSED, APPROVED, REFUSED, WITHDRAWN |
| `property_operations.customer_calls` | `state` | ASKED, AGREED, DECLINED, CANCELLED |
| `property_operations.place_reviews` | `state` | PUBLISHED, CHALLENGED, REMOVED, APPEALED |
| `property_operations.access_passes` | `state` | ISSUED, USED, COMPROMISED, REVOKED, ENDED |
| `property_operations.remedies` | `state` | ASKED, OFFERED, ACCEPTED, REFUSED, DONE, CONFIRMED, ESCALATED, WITHDRAWN |
| `property_operations.financing_statuses` | `status` | PENDING, MET, NOT_MET, NO_LONGER_SHARED |
| `property_operations.occupancy_changes` | `state` | REQUESTED, APPROVED, REFUSED, WITHDRAWN, DECLINED, AGREED |
| `customer_collections` | `state` | OPEN, DIVIDED, LEFT_TO_OWNER, ENDED |
| `ended_collections` | `state` | VERIFIED_FAILURE, CANCELLED |
| `ownesto_accounts` | `state` | ACTIVE, SUSPENDED, RETIRED |
| `ownesto_link_requests` | `state` | PENDING, APPROVED, REJECTED, CANCELLED, EXPIRED, REVIEW |
| `ownesto_links` | `state` | ACTIVE, SUSPENDED, REVOKED |
| `ownesto_link_alerts` | `state` | QUEUED, SENT, DELIVERED, FAILED, UNAVAILABLE |
