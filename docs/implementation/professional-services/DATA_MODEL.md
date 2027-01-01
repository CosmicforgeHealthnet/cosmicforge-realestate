<!-- Written by scripts/professional_services/documents.py. Do not edit. -->

# Data model

PostgreSQL tables of `professional_services_db`. No other service reads them, and no
foreign key leaves the database. Money is whole minor units with a currency;
quantities are `numeric`; times are `timestamptz`. References to other services
are ids together with the name of the service that owns them.

`database-catalogue.json` has every default, check and index.

| Table | Areas | Columns | References | Guards |
|---|---|---:|---|---|
| `access_log` | PS-05, PS-19 | 11 |  | access_log_fixed |
| `account_codes` | PS-21 | 5 | workspaces |  |
| `account_platform_decisions` | legacy | 7 | domain_accounts | account_platform_decisions_fixed |
| `account_preferences` | PS-18 | 19 | domain_accounts |  |
| `account_recoveries` | legacy | 23 | domain_accounts |  |
| `account_security_events` | PS-02 | 8 | domain_accounts | account_security_events_fixed |
| `accounting_exports` | PS-21 | 14 | workspaces | accounting_exports_guard |
| `ai_consents` | PS-26 | 7 | mandates |  |
| `ai_jobs` | PS-26 | 32 | domain_accounts, mandates, reports, workspaces | ai_jobs_guard |
| `ai_policies` | PS-26 | 7 | domain_accounts, workspaces |  |
| `appointments` | PS-04 | 14 | domain_accounts | appointments_guard |
| `approvals` | PS-11, PS-12, PS-22, PS-24 | 18 | mandates, workspaces | approvals_guard |
| `assistants` | PS-20 | 12 | domain_accounts, workspaces | assistants_guard |
| `audit_events` | PS-32 | 15 |  | audit_events_no_update |
| `auth_devices` | PS-02 | 8 | domain_accounts |  |
| `auth_factors` | PS-02 | 9 | domain_accounts |  |
| `auth_mfa_logins` | PS-02 | 7 | domain_accounts |  |
| `auth_rate_events` | PS-02 | 4 |  |  |
| `auth_recovery_codes` | PS-02 | 5 | auth_factors, domain_accounts |  |
| `auth_refresh_tokens` | PS-02 | 7 | auth_sessions |  |
| `auth_sessions` | PS-02 | 14 | auth_devices, domain_accounts, workspaces |  |
| `availability_rules` | PS-15 | 9 | domain_accounts, workspaces |  |
| `batch_rows` | PS-30 | 29 | batches, domain_accounts, mandates, portfolios, reports, standing_agreements, workspaces | batch_rows_guard |
| `batches` | PS-30 | 22 | domain_accounts, institution_clients, portfolios, workspaces | batches_guard |
| `benchmark_consents` | PS-31 | 4 | workspaces |  |
| `bid_partners` | PS-27 | 13 | bids, domain_accounts, workspaces | bid_partners_guard |
| `bid_scores` | PS-27 | 8 | bids, tenders | bid_scores_fixed |
| `bid_submissions` | PS-27 | 6 | bids | bid_submissions_fixed |
| `bids` | PS-27 | 20 | domain_accounts, tenders, workspaces | bids_guard |
| `bookings` | PS-15 | 26 | domain_accounts, mandates, service_requests, workspaces | booking_busy, bookings_guard |
| `busy_slots` | PS-15 | 4 | bookings | busy_slot_free |
| `case_entries` | PS-06, PS-07, PS-08, PS-09, PS-10, PS-11, PS-12, PS-13, PS-22, PS-23, PS-24 | 19 | cases, domain_accounts, mandates, workspaces | case_entries_guard, case_entries_history |
| `case_history` | PS-06, PS-07, PS-08, PS-09, PS-10, PS-11, PS-22, PS-23 | 5 |  | case_history_fixed |
| `case_templates` | PS-06, PS-10, PS-13 | 13 | workspaces | case_templates_guard |
| `cases` | PS-06, PS-07, PS-08, PS-09, PS-10, PS-11, PS-12, PS-13, PS-22, PS-23, PS-24 | 16 | case_templates, cases, domain_accounts, mandates, workspaces | cases_guard, cases_history |
| `certificates` | PS-29 | 20 | certificates, domain_accounts, enrolments, signing_keys, workspaces | certificates_guard |
| `certification_requests` | PS-12 | 12 | domain_accounts | certification_requests_guard |
| `challenges` | PS-17 | 13 | workspaces | challenges_guard |
| `charges` | PS-16, PS-28 | 34 | invoices, mandates, payees, workspaces | charges_guard |
| `client_access` | PS-21 | 9 | clients, workspaces |  |
| `client_usage` | PS-30 | 3 | institution_clients |  |
| `clients` | PS-21 | 19 | workspaces | clients_guard |
| `complaints` | PS-17 | 22 | clients, mandates, workspaces | complaints_guard |
| `conflict_checks` | PS-04 | 13 | domain_accounts, service_requests, workspaces |  |
| `conversation_members` | PS-18 | 20 | conversations, workspaces | conversation_members_guard |
| `conversations` | PS-18 | 9 | workspaces | conversations_guard |
| `course_sessions` | PS-29 | 5 | courses |  |
| `courses` | PS-29 | 37 | cpd_rules, domain_accounts, workspaces | courses_fixed, courses_guard |
| `cpd_entries` | PS-29 | 16 | certificates, cpd_rules, domain_accounts | cpd_entries_guard |
| `cpd_plans` | PS-29 | 10 | cpd_rules, domain_accounts | cpd_plans_guard |
| `cpd_rules` | PS-29 | 15 |  | cpd_rules_guard |
| `credential_conflicts` | PS-02 | 8 | credentials |  |
| `credential_proofs` | PS-02 | 14 | credentials, domain_accounts |  |
| `credential_submissions` | PS-02 | 12 | credentials, domain_accounts |  |
| `credentials` | PS-01, PS-02 | 26 | domain_accounts | credentials_guard |
| `credit_notes` | PS-16 | 16 | charges, invoices, workspaces | credit_notes_guard |
| `document_numbers` | PS-16 | 3 | workspaces |  |
| `domain_accounts` | PS-02 | 14 |  | account_status_guard, ownesto_profile_changed, ownesto_profile_opened, personal_workspace |
| `enrolments` | PS-29 | 17 | charges, courses, domain_accounts, mandates, workspaces | enrolments_guard, enrolments_seat |
| `escalations` | PS-10, PS-13 | 18 | case_entries, cases, mandates, workspaces | escalations_guard |
| `evidence_grants` | PS-05 | 11 | domain_accounts, evidence_items, mandates, workspaces |  |
| `evidence_items` | PS-05 | 30 | mandates, workspaces | evidence_items_guard |
| `evidence_versions` | PS-05 | 10 | evidence_items | evidence_versions_fixed |
| `external_payments` | PS-16 | 18 | charges, workspaces | external_payments_guard |
| `feature_gates` | PS-31 | 6 |  |  |
| `findings` | PS-04 | 8 | appointments, domain_accounts | findings_immutable |
| `firm_dossiers` | PS-02 | 14 | domain_accounts, firms |  |
| `firm_invitations` | PS-02 | 14 | domain_accounts, firm_units, workspaces | firm_invitations_guard |
| `firm_people` | PS-02 | 8 | domain_accounts, firms |  |
| `firm_resources` | PS-15 | 8 | workspaces |  |
| `firm_units` | PS-02 | 10 | firm_units, firms |  |
| `firms` | PS-02 | 23 | domain_accounts, professional_contractor_companies | firms_guard |
| `handovers` | PS-17, PS-20 | 8 | mandates | handovers_fixed |
| `idempotency_records` | PS-32 | 16 |  |  |
| `identity_checks` | PS-16 | 8 | domain_accounts |  |
| `institution_clients` | PS-30 | 18 | domain_accounts, workspaces | institution_clients_guard |
| `institutions` | PS-30 | 14 | domain_accounts, workspaces | institutions_guard |
| `integrity_decisions` | PS-14, PS-19 | 9 |  | integrity_decisions_fixed |
| `invoices` | PS-16 | 23 | clients, mandates, workspaces | invoices_fixed, invoices_guard |
| `leads` | PS-21 | 16 | clients, workspaces | leads_guard |
| `learning_records` | PS-29 | 11 | course_sessions, domain_accounts, enrolments | learning_records_fixed |
| `leave_requests` | PS-21 | 15 | bookings, domain_accounts, workspaces | leave_requests_guard |
| `legal_holds` | PS-05, PS-19 | 12 | mandates, workspaces | legal_holds_guard |
| `mandate_changes` | PS-04 | 16 | mandates, workspaces | mandate_changes_guard |
| `mandate_members` | PS-04 | 8 | domain_accounts, mandates |  |
| `mandates` | PS-04, PS-28 | 41 | clients, domain_accounts, quotes, service_requests, workspaces | mandates_guard |
| `media_holds` | PS-05 | 7 | legal_holds |  |
| `mentorship_notes` | PS-29 | 6 | domain_accounts, mentorships | mentorship_notes_fixed |
| `mentorships` | PS-29 | 11 | domain_accounts | mentorships_guard |
| `notices` | PS-18 | 21 | domain_accounts, workspaces |  |
| `offering_versions` | PS-03 | 5 | offerings | offering_versions_fixed |
| `offerings` | PS-03 | 25 | domain_accounts, workspaces | offerings_guard |
| `outbox_events` | PS-32 | 20 |  |  |
| `owner_engagement_updates` | PS-04 | 6 | domain_accounts, owner_engagements | owner_engagement_updates_immutable |
| `owner_engagements` | PS-04 | 14 | domain_accounts | owner_engagements_guard |
| `ownesto_contact_codes` | legacy | 10 | auth_sessions, domain_accounts |  |
| `ownesto_profiles` | legacy | 8 | domain_accounts | ownesto_id_permanent |
| `passport_components` | PS-25 | 25 | domain_accounts, mandates, reports, workspaces | passport_components_guard |
| `payees` | PS-16 | 14 | workspaces |  |
| `payouts` | PS-16 | 18 | charges, domain_accounts, payees, workspaces | payouts_guard |
| `plans` | PS-31 | 24 | workspaces | plan_terms_fixed, plans_guard |
| `portfolio_access` | PS-30 | 5 | domain_accounts, portfolios |  |
| `portfolio_exports` | PS-30 | 16 | domain_accounts, portfolios, signing_keys, workspaces | portfolio_exports_guard |
| `portfolio_items` | PS-29 | 18 | domain_accounts, mandates, workspaces | portfolio_items_guard |
| `portfolio_statements` | PS-30 | 15 | domain_accounts, portfolios, workspaces | portfolio_statements_guard |
| `portfolios` | PS-30 | 13 | domain_accounts, firm_units, workspaces | portfolios_guard |
| `private_notes` | PS-05 | 9 | domain_accounts, mandates, workspaces |  |
| `processed_events` | PS-32 | 4 |  |  |
| `profession_catalogue` | PS-01 | 9 |  | profession_catalogue_fixed |
| `professional_company_evidence` | PS-24 | 3 | professional_contractor_companies | professional_company_evidence_fixed |
| `professional_construction_tenders` | PS-24 | 8 | professional_contractor_companies, professional_profiles | professional_tender_fixed |
| `professional_contractor_companies` | PS-24 | 7 | professional_profiles | contractor_company_firm |
| `professional_profiles` | PS-02 | 17 | domain_accounts | mirror_profile_credential, professional_profiles_guard |
| `professional_progress_history` | PS-24 | 5 | professional_supply_observations | fixed_progress_history |
| `professional_project_defects` | PS-24 | 9 | professional_supply_contracts, professional_supply_handovers | professional_defects_fixed |
| `professional_supply_boq` | PS-11, PS-24 | 5 | professional_supply_contracts | professional_boq_fixed |
| `professional_supply_contracts` | PS-24 | 14 | professional_profiles |  |
| `professional_supply_handovers` | PS-24 | 7 | professional_profiles, professional_supply_contracts | professional_handover_fixed |
| `professional_supply_observations` | PS-24 | 10 | professional_supply_boq |  |
| `professional_supply_reviews` | PS-24 | 6 | professional_profiles, professional_supply_boq | professional_review_fixed |
| `professional_tender_decisions` | PS-24 | 5 | professional_construction_tenders | professional_tender_decision_fixed |
| `protected_messages` | PS-19 | 5 | protected_reports | protected_messages_fixed |
| `protected_reports` | PS-19 | 13 |  | protected_reports_guard |
| `quality_decisions` | PS-17 | 11 |  | quality_decisions_fixed |
| `quotes` | PS-04 | 26 | service_requests, workspaces | quote_terms_fixed, quotes_guard |
| `rates` | PS-21 | 9 | domain_accounts, workspaces | rates_fixed |
| `refunds` | PS-16 | 9 | charges, workspaces |  |
| `report_exports` | PS-14 | 11 | reports | report_exports_fixed |
| `report_reviews` | PS-14 | 8 | reports | report_reviews_fixed |
| `report_signatures` | PS-14 | 13 | domain_accounts, reports, signing_keys | report_signatures_fixed |
| `reports` | PS-14, PS-28 | 32 | cases, domain_accounts, mandates, reports, workspaces | reports_bytes, reports_guard |
| `reputations` | PS-03, PS-17 | 5 | workspaces |  |
| `request_messages` | PS-04 | 6 | service_requests |  |
| `restrictions` | PS-17, PS-19 | 15 |  | restrictions_guard |
| `review_versions` | PS-17 | 5 | reviews | review_versions_fixed |
| `reviews` | PS-17 | 23 | clients, mandates, workspaces | reviews_guard |
| `room_questions` | PS-05 | 14 | evidence_items, mandates, workspaces | room_questions_guard |
| `service_catalogue` | PS-01 | 13 |  | service_catalogue_fixed |
| `service_requests` | PS-04 | 34 | clients, domain_accounts, offerings, workspaces | service_requests_guard |
| `sign_in_codes` | legacy | 14 | auth_sessions |  |
| `signing_keys` | PS-14 | 4 |  | signing_keys_fixed |
| `standing_agreements` | PS-30 | 20 | domain_accounts, workspaces | standing_agreements_guard |
| `subscription_bills` | PS-31 | 23 | domain_accounts, plans, subscriptions, workspaces | subscription_bills_guard |
| `subscriptions` | PS-31 | 14 | domain_accounts, plans, workspaces | subscriptions_guard |
| `sweep_runs` | PS-32 | 8 |  |  |
| `tasks` | PS-21 | 15 | domain_accounts, mandates, workspaces | tasks_guard |
| `tax_rates` | PS-16 | 9 | workspaces | tax_rates_fixed |
| `tender_invitations` | PS-27 | 3 | tenders, workspaces |  |
| `tender_messages` | PS-27 | 9 | tender_messages, tenders, workspaces | tender_messages_fixed |
| `tender_revisions` | PS-27 | 6 | tenders | tender_revisions_fixed |
| `tenders` | PS-27 | 41 | bids, tenders, workspaces | tenders_guard |
| `usage_events` | PS-31 | 6 | workspaces | usage_events_fixed |
| `usage_totals` | PS-31 | 4 | workspaces |  |
| `visit_grants` | PS-15 | 14 | bookings, domain_accounts, workspaces |  |
| `visit_records` | PS-15 | 12 | bookings, visit_grants | visit_records_fixed |
| `webhook_deliveries` | PS-30 | 16 | webhook_deliveries, webhooks, workspaces | webhook_deliveries_guard |
| `webhooks` | PS-30 | 14 | domain_accounts, workspaces | webhooks_guard |
| `work_entries` | PS-21 | 26 | domain_accounts, invoices, mandates, tasks, work_entries, workspaces | work_entries_fixed, work_entries_guard |
| `workspace_exports` | PS-20 | 8 | domain_accounts, workspaces | workspace_exports_fixed |
| `workspace_memberships` | PS-02 | 15 | domain_accounts, firm_units, workspaces | workspace_memberships_guard |
| `workspaces` | PS-02 | 8 | domain_accounts, firms |  |

## Columns

### access_log

`id` uuid, `workspace_id` uuid, `mandate_id` uuid (optional), `subject_type` text, `subject_id` uuid, `actor` text, `action` text, `purpose` text, `watermark` text, `granted` boolean, `created_at` timestamp with time zone

### account_codes

`workspace_id` uuid, `category` text, `code` text, `updated_by` uuid, `updated_at` timestamp with time zone

### account_platform_decisions

`id` uuid, `account_id` uuid, `decision` text, `reason` text, `reference` text, `decided_by` uuid, `decided_at` timestamp with time zone

### account_preferences

`account_id` uuid, `version` bigint, `preferred_name` text, `phone` text, `photo_media_id` uuid (optional), `high_contrast` boolean, `large_text` boolean, `screen_reader` boolean, `captions` boolean, `plain_language` boolean, `muted` text[], `push` boolean, `email` boolean, `sms_consent` boolean, `whatsapp_consent` boolean, `messaging_consent_at` timestamp with time zone (optional), `quiet_from` text, `quiet_to` text, `updated_at` timestamp with time zone

### account_recoveries

`id` uuid, `account_id` uuid (optional), `lost_key` text, `channel` text, `address` text, `code_digest` text, `code_attempts` integer, `code_expires_at` timestamp with time zone, `token_hash` text (optional), `cancel_hash` text (optional), `claimed_name` text (optional), `evidence` jsonb, `uploads` integer, `verification_id` uuid (optional), `state` text, `reason` text (optional), `attempts` integer, `next_attempt_at` timestamp with time zone (optional), `completes_at` timestamp with time zone (optional), `created_at` timestamp with time zone, `updated_at` timestamp with time zone, `expires_at` timestamp with time zone, `closed_at` timestamp with time zone (optional)

### account_security_events

`id` uuid, `account_id` uuid, `kind` text, `session_id` uuid (optional), `device_id` uuid (optional), `ip_hash` text (optional), `metadata` jsonb, `created_at` timestamp with time zone

### accounting_exports

`id` uuid, `version` bigint, `workspace_id` uuid, `period_from` date, `period_to` date, `revision` integer, `content` jsonb, `digest` text, `created_by` uuid, `result` text, `external_ref` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### ai_consents

`id` uuid, `mandate_id` uuid, `given_by` text, `statement` text, `created_at` timestamp with time zone, `revoked_at` timestamp with time zone (optional), `revoked_by` text

### ai_jobs

`id` uuid, `version` bigint, `workspace_id` uuid, `mandate_id` uuid, `account_id` uuid, `purpose` text, `question` text, `prompt_version` text, `language` text, `sources` jsonb, `digest` text, `warnings` jsonb, `output` jsonb (optional), `dropped` integer, `provider` text, `model` text, `units` bigint, `attempts` integer, `next_attempt_at` timestamp with time zone, `sent_at` timestamp with time zone (optional), `ready_at` timestamp with time zone (optional), `failure` text, `reviewed_by` uuid (optional), `reviewed_at` timestamp with time zone (optional), `final_text` text, `review_note` text, `report_id` uuid (optional), `remote_gone` boolean, `expires_at` timestamp with time zone, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### ai_policies

`workspace_id` uuid, `version` bigint, `enabled` boolean, `uses` text[], `retention_days` integer, `updated_by` uuid, `updated_at` timestamp with time zone

### appointments

`id` uuid, `business_appointment_id` uuid, `organisation_id` uuid, `property_id` uuid, `professional_account_id` uuid, `kind` text, `title` text, `purpose` text, `state` text, `business_state` text, `report_reference` uuid (optional), `version` bigint, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### approvals

`id` uuid, `version` bigint, `workspace_id` uuid, `mandate_id` uuid, `subject_type` text, `subject_id` uuid, `title` text, `detail` jsonb, `digest` text, `amount_minor` bigint, `currency` text, `requested_by` uuid, `decided_by` text, `decided_at` timestamp with time zone (optional), `reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### assistants

`id` uuid, `version` bigint, `workspace_id` uuid, `principal_id` uuid, `email` text, `assistant_id` uuid (optional), `purpose` text, `expires_at` timestamp with time zone, `ended_by` uuid (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### audit_events

`audit_id` uuid, `occurred_at` timestamp with time zone, `service` text, `action` text, `actor_type` text, `actor_domain` text (optional), `actor_id` uuid (optional), `calling_service` text (optional), `target_type` text, `target_id` uuid, `request_id` text (optional), `trace_id` text (optional), `result` text, `changes` jsonb (optional), `metadata` jsonb (optional)

### auth_devices

`id` uuid, `account_id` uuid, `device_key_hash` text, `name` text, `platform` text, `first_seen_at` timestamp with time zone, `last_seen_at` timestamp with time zone, `revoked_at` timestamp with time zone (optional)

### auth_factors

`id` uuid, `account_id` uuid, `state` text, `secret_key_id` text, `secret_sealed` bytea, `last_step` bigint, `created_at` timestamp with time zone, `confirmed_at` timestamp with time zone (optional), `removed_at` timestamp with time zone (optional)

### auth_mfa_logins

`id` uuid, `account_id` uuid, `token_hash` text, `attempts` integer, `created_at` timestamp with time zone, `expires_at` timestamp with time zone, `consumed_at` timestamp with time zone (optional)

### auth_rate_events

`id` uuid, `kind` text, `key_hash` text, `created_at` timestamp with time zone

### auth_recovery_codes

`id` uuid, `factor_id` uuid, `account_id` uuid, `code_hash` text, `used_at` timestamp with time zone (optional)

### auth_refresh_tokens

`id` uuid, `session_id` uuid, `token_hash` text, `issued_at` timestamp with time zone, `expires_at` timestamp with time zone, `consumed_at` timestamp with time zone (optional), `replaced_by` uuid (optional)

### auth_sessions

`id` uuid, `account_id` uuid, `created_at` timestamp with time zone, `expires_at` timestamp with time zone, `last_refreshed_at` timestamp with time zone, `revoked_at` timestamp with time zone (optional), `revoke_reason` text (optional), `user_agent` text (optional), `step_up_at` timestamp with time zone (optional), `step_up_method` text (optional), `workspace_id` uuid (optional), `device_id` uuid (optional), `ip_hash` text (optional), `mfa_at` timestamp with time zone (optional)

### availability_rules

`id` uuid, `account_id` uuid, `workspace_id` uuid, `weekday` integer, `starts_minute` integer, `ends_minute` integer, `timezone` text, `kinds` text[], `created_at` timestamp with time zone

### batch_rows

`id` uuid, `version` bigint, `workspace_id` uuid, `portfolio_id` uuid, `batch_id` uuid, `line` integer, `row_key` text, `external_ref` text, `service` text, `region` text, `data` jsonb, `errors` jsonb, `deadline` date (optional), `due_on` date (optional), `agreement_id` uuid (optional), `provider_id` uuid (optional), `lead_id` uuid (optional), `mandate_id` uuid (optional), `price_minor` bigint, `refused` uuid[], `assigned_by` text, `attempts` integer, `next_attempt_at` timestamp with time zone, `reason` text, `report_id` uuid (optional), `done_at` timestamp with time zone (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### batches

`id` uuid, `version` bigint, `workspace_id` uuid, `portfolio_id` uuid, `batch_key` text, `name` text, `digest` text, `rows_total` integer, `rows_valid` integer, `rows_invalid` integer, `held` boolean, `estimate_minor` bigint, `accept_partial` boolean, `created_by` uuid (optional), `client_id` uuid (optional), `approved_by` uuid (optional), `approved_at` timestamp with time zone (optional), `finished_at` timestamp with time zone (optional), `reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### benchmark_consents

`workspace_id` uuid, `given_by` uuid, `statement` text, `created_at` timestamp with time zone

### bid_partners

`id` uuid, `version` bigint, `bid_id` uuid, `workspace_id` uuid, `account_id` uuid (optional), `service` text, `responsibility` text, `share_minor` bigint, `interests` jsonb, `answered_at` timestamp with time zone (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### bid_scores

`id` uuid, `bid_id` uuid, `tender_id` uuid, `evaluator` text, `statement` text, `scores` jsonb, `bid_digest` text, `created_at` timestamp with time zone

### bid_submissions

`bid_id` uuid, `revision` integer, `content` jsonb, `digest` text, `submitted_by` uuid, `submitted_at` timestamp with time zone

### bids

`id` uuid, `version` bigint, `tender_id` uuid, `workspace_id` uuid, `lead_id` uuid, `service` text, `arrangement` text, `tender_revision` integer, `revision` integer, `proposal` jsonb, `amount_minor` bigint, `expense_minor` bigint, `interests` jsonb, `digest` text, `submitted_at` timestamp with time zone (optional), `submitted_by` uuid (optional), `note` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### bookings

`id` uuid, `version` bigint, `workspace_id` uuid, `account_id` uuid, `mandate_id` uuid (optional), `request_id` uuid (optional), `kind` text, `mode` text, `title` text, `starts_at` timestamp with time zone, `ends_at` timestamp with time zone, `timezone` text, `buffer_minutes` integer, `resource_ids` uuid[], `directions` text, `access_requirements` text, `attendee_name` text, `attendee_authority` text, `representative_id` uuid (optional), `context_id` uuid (optional), `reschedules` integer, `reason` text, `reminded_at` timestamp with time zone (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### busy_slots

`booking_id` uuid, `subject_id` uuid, `starts_at` timestamp with time zone, `ends_at` timestamp with time zone

### case_entries

`id` uuid, `version` bigint, `workspace_id` uuid, `case_id` uuid, `mandate_id` uuid, `kind` text, `data` jsonb, `severity` text, `due_on` date (optional), `evidence_ids` uuid[], `author_id` uuid, `resolution` text, `resolved_by` uuid (optional), `resolved_at` timestamp with time zone (optional), `client_ref` uuid (optional), `reminded_at` timestamp with time zone (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### case_history

`subject_id` uuid, `version` bigint, `state` text, `data` jsonb, `changed_at` timestamp with time zone

### case_templates

`id` uuid, `version` bigint, `workspace_id` uuid (optional), `kind` text, `code` text, `revision` integer, `title` text, `method` text, `content` jsonb, `state` text, `created_by` uuid (optional), `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### cases

`id` uuid, `version` bigint, `workspace_id` uuid, `mandate_id` uuid, `kind` text, `service` text, `title` text, `property_ref` uuid (optional), `template_id` uuid (optional), `previous_id` uuid (optional), `data` jsonb, `conclusion` jsonb, `created_by` uuid, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### certificates

`id` uuid, `version` bigint, `workspace_id` uuid, `enrolment_id` uuid, `account_id` uuid, `code` text, `kind` text, `title` text, `credit_tenths` integer, `previous_id` uuid (optional), `statement` text, `algorithm` text, `key_id` text, `signature` text, `issued_by` uuid, `badge` boolean, `reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### certification_requests

`id` uuid, `business_certification_id` uuid, `organisation_id` uuid, `development_id` uuid, `professional_account_id` uuid, `milestone_id` text, `title` text, `state` text, `certificate_reference` text (optional), `version` bigint, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### challenges

`id` uuid, `version` bigint, `workspace_id` uuid, `subject_type` text, `subject_id` uuid, `subject_version` bigint, `side` text, `reason` text, `statement` text, `raised_by` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### charges

`id` uuid, `version` bigint, `workspace_id` uuid, `invoice_id` uuid, `mandate_id` uuid, `sequence` integer, `label` text, `component` text, `amount_minor` bigint, `currency` text, `due_on` date, `digest` text, `approved_by` text, `approved_at` timestamp with time zone (optional), `reason` text, `payee_id` uuid (optional), `authority_until` timestamp with time zone (optional), `intent_id` uuid (optional), `allocation_id` uuid (optional), `line_id` uuid (optional), `net_minor` bigint, `released_minor` bigint, `reserved_minor` bigint, `paid_out_minor` bigint, `refunded_minor` bigint, `line_state` text, `checked_at` timestamp with time zone (optional), `disputed_at` timestamp with time zone (optional), `dispute` text, `reminded_at` timestamp with time zone (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone, `disputed_by_manager` boolean

### client_access

`id` uuid, `workspace_id` uuid, `client_id` uuid, `token_hash` text, `created_by` uuid, `expires_at` timestamp with time zone, `revoked_at` timestamp with time zone (optional), `last_used_at` timestamp with time zone (optional), `created_at` timestamp with time zone

### client_usage

`client_id` uuid, `minute` timestamp with time zone, `calls` integer

### clients

`id` uuid, `version` bigint, `workspace_id` uuid, `kind` text, `name` text, `email` text, `phone` text, `country` text, `party_domain` text, `party_id` uuid (optional), `party_org` uuid (optional), `consent_basis` text, `consent_at` timestamp with time zone, `relationships` jsonb, `tags` text[], `state` text, `created_by` uuid (optional), `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### complaints

`id` uuid, `version` bigint, `workspace_id` uuid, `mandate_id` uuid, `party_domain` text, `party_id` uuid (optional), `party_org` uuid (optional), `client_id` uuid, `kind` text, `statement` text, `wanted` text, `evidence_ids` uuid[], `respond_by` timestamp with time zone, `response` text, `proposal` text, `responded_by` uuid (optional), `responded_at` timestamp with time zone (optional), `resolution` text, `closed_at` timestamp with time zone (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### conflict_checks

`id` uuid, `workspace_id` uuid, `request_id` uuid, `account_id` uuid, `parties` jsonb, `interests` jsonb, `findings` jsonb, `statement` text, `outcome` text, `digest` text, `waived_by` text, `waived_at` timestamp with time zone (optional), `created_at` timestamp with time zone

### conversation_members

`id` uuid, `version` bigint, `workspace_id` uuid, `conversation_id` uuid, `side` text, `domain` text, `member_id` uuid, `party_org` uuid (optional), `principal_id` uuid (optional), `messages` boolean, `voice` boolean, `video` boolean, `consented_at` timestamp with time zone (optional), `expires_at` timestamp with time zone, `next_attempt` timestamp with time zone, `lease_until` timestamp with time zone (optional), `reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### conversations

`id` uuid, `version` bigint, `workspace_id` uuid, `subject_type` text, `subject_id` uuid, `conversation_ref` uuid (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### course_sessions

`id` uuid, `course_id` uuid, `title` text, `starts_at` timestamp with time zone, `ends_at` timestamp with time zone

### courses

`id` uuid, `version` bigint, `workspace_id` uuid, `kind` text, `title` text, `summary` text, `trainer_id` uuid, `service` text, `region` text, `language` text, `mode` text, `place` text, `accessibility` text, `timezone` text, `materials` uuid[], `capacity` integer, `seats_taken` integer, `price_minor` bigint, `currency` text, `refund_days` integer, `min_attendance` integer, `pass_score` integer (optional), `cpd_rule_id` uuid (optional), `credit_tenths` integer, `accreditation_media` uuid (optional), `accreditation` text, `accreditation_by` text, `accreditation_reason` text, `starts_at` timestamp with time zone (optional), `ends_at` timestamp with time zone (optional), `digest` text, `published_by` uuid (optional), `published_at` timestamp with time zone (optional), `reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### cpd_entries

`id` uuid, `version` bigint, `account_id` uuid, `rule_id` uuid, `certificate_id` uuid (optional), `title` text, `provider` text, `credit_tenths` integer, `done_on` date, `media_id` uuid (optional), `media_sha256` text, `decided_by` text, `reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### cpd_plans

`id` uuid, `version` bigint, `account_id` uuid, `rule_id` uuid, `starts_on` date, `ends_on` date, `reminded_at` timestamp with time zone (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### cpd_rules

`id` uuid, `version` bigint, `code` text, `revision` integer, `body` text, `profession` text, `region` text, `required_tenths` integer, `period_months` integer, `reference` text, `effective_on` date, `published_by` uuid, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### credential_conflicts

`id` uuid, `credential_id` uuid, `other_credential_id` uuid, `basis` text, `state` text, `decision_reference` text (optional), `resolved_at` timestamp with time zone (optional), `created_at` timestamp with time zone

### credential_proofs

`id` uuid, `version` bigint, `credential_id` uuid, `account_id` uuid, `kind` text, `issuer` text, `reference` text, `media_id` uuid, `verification_id` uuid, `verification_reference` text, `state` text, `expires_at` timestamp with time zone (optional), `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### credential_submissions

`id` uuid, `credential_id` uuid, `account_id` uuid, `evidence_version` integer, `details` jsonb, `media_ids` uuid[], `digest` text, `verification_id` uuid, `verification_reference` text, `outcome` text, `decided_at` timestamp with time zone (optional), `created_at` timestamp with time zone

### credentials

`id` uuid, `version` bigint, `account_id` uuid, `profession` text, `licence_number` text, `issuing_body` text, `jurisdiction` text, `number_scope` text, `qualifications` text[], `specialisations` text[], `practice_address` text, `years_experience` integer (optional), `professional_references` text[], `issued_on` date (optional), `state` text, `evidence_version` integer, `verification_id` uuid (optional), `verification_subject` uuid (optional), `verification_reference` text (optional), `verified_at` timestamp with time zone (optional), `expires_at` timestamp with time zone (optional), `pending_submission` uuid (optional), `legacy` boolean, `quarantined` boolean, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### credit_notes

`id` uuid, `version` bigint, `workspace_id` uuid, `invoice_id` uuid, `charge_id` uuid, `number` text (optional), `amount_minor` bigint, `currency` text, `reason` text, `refund_needed` boolean, `created_by` uuid, `issued_by` uuid (optional), `issued_at` timestamp with time zone (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### document_numbers

`workspace_id` uuid, `series` text, `last` integer

### domain_accounts

`id` uuid, `email` text, `display_name` text, `roles` text[], `status` text, `version` bigint, `created_at` timestamp with time zone, `updated_at` timestamp with time zone, `email_verified_at` timestamp with time zone (optional), `locale` text, `timezone` text, `phone` text (optional), `phone_verified_at` timestamp with time zone (optional), `held_status` text (optional)

### enrolments

`id` uuid, `version` bigint, `workspace_id` uuid, `course_id` uuid, `account_id` uuid, `learner_name` text, `terms_digest` text, `needs` text, `mandate_id` uuid (optional), `charge_id` uuid (optional), `hold_until` timestamp with time zone (optional), `seated` boolean, `refund_due` boolean, `ended_reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### escalations

`id` uuid, `version` bigint, `workspace_id` uuid, `mandate_id` uuid, `case_id` uuid, `entry_id` uuid, `title` text, `advice` text, `raised_by` uuid, `acknowledged_by` text, `acknowledged_at` timestamp with time zone (optional), `resolution` text, `resolved_at` timestamp with time zone (optional), `reminders` integer, `next_reminder_at` timestamp with time zone, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### evidence_grants

`id` uuid, `workspace_id` uuid, `mandate_id` uuid, `item_id` uuid, `account_id` uuid, `permissions` text[], `purpose` text, `granted_by` uuid, `expires_at` timestamp with time zone, `revoked_at` timestamp with time zone (optional), `created_at` timestamp with time zone

### evidence_items

`id` uuid, `version` bigint, `workspace_id` uuid, `mandate_id` uuid, `category` text, `label` text, `folder` text, `tags` text[], `required` boolean, `requested_from` text, `due_on` date (optional), `confidentiality` text, `disciplines` text[], `source` text, `provenance` text, `property_ref` uuid (optional), `media_id` uuid (optional), `revision` integer, `sha256` text, `size_bytes` bigint, `mime_type` text, `document_date` date (optional), `expires_on` date (optional), `uploaded_by` text, `client_visible` boolean, `reason` text, `state` text, `created_by` uuid (optional), `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### evidence_versions

`item_id` uuid, `revision` integer, `media_id` uuid, `sha256` text, `size_bytes` bigint, `mime_type` text, `source` text, `provenance` text, `uploaded_by` text, `created_at` timestamp with time zone

### external_payments

`id` uuid, `version` bigint, `workspace_id` uuid, `charge_id` uuid, `amount_minor` bigint, `currency` text, `method` text, `reference` text, `paid_on` date, `media_id` uuid, `sha256` text, `recorded_by` uuid, `decided_by` text, `decided_at` timestamp with time zone (optional), `reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### feature_gates

`feature` text, `gated` boolean, `free_limit` integer, `reference` text, `updated_by` uuid, `updated_at` timestamp with time zone

### findings

`id` uuid, `appointment_id` uuid, `business_finding_id` uuid, `kind` text, `title` text, `evidence_refs` uuid[], `created_by` uuid, `created_at` timestamp with time zone

### firm_dossiers

`id` uuid, `firm_id` uuid, `purpose` text, `representative_id` uuid, `registration_media_id` uuid, `signatory_media_id` uuid, `digest` text, `details` jsonb, `verification_id` uuid, `verification_reference` text, `outcome` text, `decided_at` timestamp with time zone (optional), `submitted_by` uuid, `created_at` timestamp with time zone

### firm_invitations

`id` uuid, `version` bigint, `workspace_id` uuid, `email` text, `roles` text[], `unit_id` uuid (optional), `title` text, `state` text, `role_policy_version` integer, `invited_by` uuid, `accepted_by` uuid (optional), `expires_at` timestamp with time zone, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### firm_people

`id` uuid, `firm_id` uuid, `full_name` text, `capacity` text, `ownership_bps` integer (optional), `account_id` uuid (optional), `ended_at` timestamp with time zone (optional), `created_at` timestamp with time zone

### firm_resources

`id` uuid, `version` bigint, `workspace_id` uuid, `name` text, `kind` text, `active` boolean, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### firm_units

`id` uuid, `version` bigint, `firm_id` uuid, `kind` text, `name` text, `region` text, `parent_id` uuid (optional), `active` boolean, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### firms

`id` uuid, `version` bigint, `state` text, `kind` text, `legal_name` text, `trading_name` text, `registration_number` text, `registration_country` text, `registered_address` text, `service_regions` text[], `workforce_size` integer (optional), `representative_id` uuid, `representative_verified_at` timestamp with time zone (optional), `verification_id` uuid (optional), `verification_reference` text (optional), `dossier_digest` text (optional), `verified_at` timestamp with time zone (optional), `expires_at` timestamp with time zone (optional), `denied_permissions` text[], `policy_version` bigint, `contractor_company_id` uuid (optional), `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### handovers

`id` uuid, `from_mandate` uuid, `to_mandate` uuid, `reason` text, `ordered_by` text, `evidence_ids` uuid[], `report_ids` uuid[], `created_at` timestamp with time zone

### idempotency_records

`id` uuid, `scope` text, `caller_type` text, `caller_id` text, `idempotency_key` text, `request_hash` text, `status` text, `response_code` integer (optional), `response_body` bytea (optional), `resource_type` text (optional), `resource_id` text (optional), `attempts` integer, `locked_until` timestamp with time zone (optional), `created_at` timestamp with time zone, `updated_at` timestamp with time zone, `expires_at` timestamp with time zone

### identity_checks

`id` uuid, `account_id` uuid, `media_id` uuid, `reference` text, `state` text, `expires_at` timestamp with time zone (optional), `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### institution_clients

`id` uuid, `version` bigint, `workspace_id` uuid, `name` text, `portfolio_ids` uuid[], `scopes` text[], `secret_hash` text, `previous_hash` text (optional), `previous_until` timestamp with time zone (optional), `per_minute` integer, `per_day` integer, `expires_at` timestamp with time zone, `created_by` uuid, `last_used_at` timestamp with time zone (optional), `reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### institutions

`id` uuid, `version` bigint, `workspace_id` uuid, `kind` text, `purpose` text, `applied_by` uuid, `max_rows` integer, `max_open` integer, `decided_by` text, `decided_at` timestamp with time zone (optional), `reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### integrity_decisions

`id` uuid, `subject_type` text, `subject_id` uuid, `action` text, `reason` text, `authority` text, `decision_reference` text, `decision_version` integer, `created_at` timestamp with time zone

### invoices

`id` uuid, `version` bigint, `workspace_id` uuid, `mandate_id` uuid, `client_id` uuid, `number` text (optional), `currency` text, `lines` jsonb, `instalments` jsonb, `fee_minor` bigint, `expense_minor` bigint, `tax_minor` bigint, `total_minor` bigint, `credited_minor` bigint, `notes` text, `digest` text, `created_by` uuid, `issued_by` uuid (optional), `issued_at` timestamp with time zone (optional), `reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### leads

`id` uuid, `version` bigint, `workspace_id` uuid, `client_id` uuid (optional), `title` text, `service` text, `source` text, `value_minor` bigint (optional), `currency` text (optional), `owner_id` uuid, `follow_up_at` timestamp with time zone (optional), `lost_reason` text, `request_id` uuid (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### learning_records

`id` uuid, `enrolment_id` uuid, `session_id` uuid (optional), `kind` text, `present` boolean (optional), `score` integer (optional), `media_id` uuid (optional), `media_sha256` text, `note` text, `recorded_by` uuid, `created_at` timestamp with time zone

### leave_requests

`id` uuid, `version` bigint, `workspace_id` uuid, `account_id` uuid, `kind` text, `starts_on` date, `ends_on` date, `note` text, `booking_id` uuid (optional), `decided_by` uuid (optional), `decided_at` timestamp with time zone (optional), `reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### legal_holds

`id` uuid, `version` bigint, `workspace_id` uuid, `mandate_id` uuid, `reason` text, `reference` text, `placed_by` text, `released_by` text, `released_at` timestamp with time zone (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### mandate_changes

`id` uuid, `version` bigint, `workspace_id` uuid, `mandate_id` uuid, `kind` text, `description` text, `amount_minor` bigint, `ends_on` date (optional), `booking_id` uuid (optional), `digest` text, `proposed_by` text, `answered_by` text, `answered_at` timestamp with time zone (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### mandate_members

`mandate_id` uuid, `account_id` uuid, `role` text, `discipline` text, `active` boolean, `added_by` uuid, `added_at` timestamp with time zone, `ended_at` timestamp with time zone (optional)

### mandates

`id` uuid, `version` bigint, `workspace_id` uuid, `request_id` uuid (optional), `quote_id` uuid (optional), `client_id` uuid, `service` text, `jurisdiction` text, `independent` boolean, `lead_id` uuid, `party_domain` text, `party_id` uuid (optional), `party_org` uuid (optional), `origin_type` text, `origin_id` uuid, `source_fee` boolean, `property_ref` uuid (optional), `property_label` text, `project_ref` uuid (optional), `sale_ref` uuid (optional), `title` text, `terms` jsonb, `terms_digest` text, `currency` text, `fee_minor` bigint, `expense_cap_minor` bigint, `client_accepted_by` text, `client_accepted_at` timestamp with time zone (optional), `provider_accepted_by` uuid (optional), `provider_accepted_at` timestamp with time zone (optional), `provider_credential_id` uuid (optional), `provider_credential_version` bigint (optional), `starts_on` date (optional), `ends_on` date (optional), `joint_group` uuid (optional), `end_reason` text, `ended_by` text, `completed_at` timestamp with time zone (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### media_holds

`hold_id` uuid, `media_id` uuid, `action` text, `attempts` integer, `next_at` timestamp with time zone, `done_at` timestamp with time zone (optional), `error` text

### mentorship_notes

`id` uuid, `mentorship_id` uuid, `account_id` uuid, `met_on` date, `note` text, `created_at` timestamp with time zone

### mentorships

`id` uuid, `version` bigint, `mentor_id` uuid, `learner_id` uuid, `discipline` text, `goals` text, `ends_on` date, `reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### notices

`id` uuid, `account_id` uuid (optional), `workspace_id` uuid (optional), `recipient_domain` text, `recipient_id` uuid, `email` text, `kind` text, `urgent` boolean, `title` text, `message` text, `link_type` text, `link_id` uuid (optional), `dedupe_key` text, `state` text, `attempts` integer, `next_attempt_at` timestamp with time zone, `notification_id` uuid (optional), `read_at` timestamp with time zone (optional), `created_at` timestamp with time zone, `delivery` text, `delivery_checked_at` timestamp with time zone (optional)

### offering_versions

`offering_id` uuid, `published_version` integer, `content` jsonb, `published_by` uuid, `published_at` timestamp with time zone

### offerings

`id` uuid, `version` bigint, `workspace_id` uuid, `created_by` uuid, `service` text, `title` text, `description` text, `practitioner_ids` uuid[], `jurisdictions` text[], `focus` text[], `languages` text[], `consultation_modes` text[], `accessibility` text[], `logo_media_id` uuid (optional), `fee_basis` text, `fee_from_minor` bigint (optional), `fee_to_minor` bigint (optional), `currency` text (optional), `turnaround_days` integer (optional), `accepting` boolean, `state` text, `published_version` integer, `published_at` timestamp with time zone (optional), `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### outbox_events

`event_id` uuid, `event_type` text, `producer` text, `aggregate_type` text, `aggregate_id` uuid, `subject` text, `trace_id` text (optional), `actor_domain` text (optional), `actor_id` uuid (optional), `metadata` jsonb (optional), `payload` jsonb, `occurred_at` timestamp with time zone, `attempts` integer, `next_attempt_at` timestamp with time zone, `lease_owner` text (optional), `lease_expires_at` timestamp with time zone (optional), `published_at` timestamp with time zone (optional), `dead_at` timestamp with time zone (optional), `last_error` text (optional), `created_at` timestamp with time zone

### owner_engagement_updates

`id` uuid, `engagement_id` uuid, `update_type` text, `body` jsonb, `created_by` uuid, `created_at` timestamp with time zone

### owner_engagements

`id` uuid, `owner_appointment_id` uuid, `professional_account_id` uuid, `professional_ref` uuid, `property_id` uuid (optional), `sale_id` uuid (optional), `purpose` text, `scope` text, `status` text, `data_room_grant_id` uuid (optional), `due_by` date (optional), `owner_version` bigint, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### ownesto_contact_codes

`id` uuid, `account_id` uuid, `session_id` uuid, `contact_digest` text, `code_digest` text, `attempts` integer, `created_at` timestamp with time zone, `expires_at` timestamp with time zone, `proved_at` timestamp with time zone (optional), `used_at` timestamp with time zone (optional)

### ownesto_profiles

`account_id` uuid, `ownesto_id` text (optional), `revision` bigint, `synced_revision` bigint, `attempts` integer, `next_attempt_at` timestamp with time zone (optional), `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### passport_components

`id` uuid, `version` bigint, `workspace_id` uuid, `report_id` uuid, `series_id` uuid, `mandate_id` uuid, `source` text, `property_ref` uuid, `kind` text, `title` text, `public_summary` text, `visibility` text, `manifest_digest` text, `standing` text, `contributed_by` uuid, `consented_by` text, `consented_at` timestamp with time zone (optional), `decided_by` text, `decided_at` timestamp with time zone (optional), `holder_id` uuid (optional), `holder_org` uuid (optional), `end_reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### payees

`id` uuid, `version` bigint, `workspace_id` uuid, `holder_id` uuid, `currency` text, `wallet_id` uuid, `identity_id` uuid, `legal_entity` text, `verification_id` uuid (optional), `payout_account_id` uuid (optional), `verified_until` timestamp with time zone (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### payouts

`id` uuid, `version` bigint, `workspace_id` uuid, `charge_id` uuid, `payee_id` uuid, `amount_minor` bigint, `currency` text, `requested_by` uuid, `approved_by` uuid (optional), `approved_at` timestamp with time zone (optional), `approval_id` uuid (optional), `payout_id` uuid (optional), `provider_state` text, `reason` text, `checked_at` timestamp with time zone (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### plans

`id` uuid, `version` bigint, `code` text, `revision` integer, `name` text, `description` text, `audience` text, `workspace_id` uuid (optional), `country` text, `currency` text, `price_minor` bigint, `tax_note` text, `months` integer, `trial_days` integer, `grace_days` integer, `limits` jsonb, `reference` text, `effective_on` date, `moves_existing_on` date (optional), `enabled` boolean, `published_by` uuid, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### portfolio_access

`portfolio_id` uuid, `account_id` uuid, `role` text, `granted_by` uuid, `created_at` timestamp with time zone

### portfolio_exports

`id` uuid, `version` bigint, `workspace_id` uuid, `portfolio_id` uuid, `content` text, `statement` text, `algorithm` text, `key_id` text, `signature` text, `rows` integer, `created_by` uuid, `expires_at` timestamp with time zone, `reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### portfolio_items

`id` uuid, `version` bigint, `workspace_id` uuid, `account_id` uuid, `mandate_id` uuid, `service` text, `role` text, `region` text, `completed_on` date, `title` text, `summary` text, `published` boolean, `answered_by` text, `answered_at` timestamp with time zone (optional), `reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### portfolio_statements

`id` uuid, `version` bigint, `workspace_id` uuid, `portfolio_id` uuid, `number` text, `currency` text, `lines` jsonb, `total_minor` bigint, `digest` text, `created_by` uuid, `approved_by` uuid (optional), `approved_at` timestamp with time zone (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### portfolios

`id` uuid, `version` bigint, `workspace_id` uuid, `unit_id` uuid (optional), `name` text, `currency` text, `budget_minor` bigint, `committed_minor` bigint, `sla_days` integer, `created_by` uuid, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### private_notes

`id` uuid, `version` bigint, `workspace_id` uuid, `mandate_id` uuid, `account_id` uuid, `privileged` boolean, `body` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### processed_events

`consumer` text, `event_id` uuid, `event_type` text, `processed_at` timestamp with time zone

### profession_catalogue

`code` text, `version` integer, `name` text, `regulated` boolean, `legacy_code` text (optional), `active` boolean, `effective_from` timestamp with time zone, `changed_by` text, `reason` text

### professional_company_evidence

`media_id` uuid, `company_id` uuid, `purpose` text

### professional_construction_tenders

`id` uuid, `source_domain` text, `grant_id` uuid, `contractor` uuid, `company_id` uuid (optional), `grant_digest` text, `expires_at` timestamp with time zone, `created_at` timestamp with time zone

### professional_contractor_companies

`id` uuid, `principal` uuid, `registered_name` text, `dossier_digest` text, `verification_id` uuid (optional), `created_at` timestamp with time zone, `submitted_at` timestamp with time zone (optional)

### professional_profiles

`account_id` uuid, `id` uuid, `profession` text, `license_number` text, `state` text, `verification_id` uuid (optional), `verified_at` timestamp with time zone (optional), `expires_at` timestamp with time zone (optional), `version` bigint, `created_at` timestamp with time zone, `updated_at` timestamp with time zone, `display_name` text (optional), `regions` text[], `languages` text[], `fee_from_minor` bigint (optional), `fee_currency` text (optional), `listed` boolean

### professional_progress_history

`observation_id` uuid, `version` bigint, `state` text, `progress` jsonb (optional), `observed_at` timestamp with time zone

### professional_project_defects

`contract_id` uuid, `reference` uuid, `acceptance_id` uuid, `handover_digest` text, `version` bigint, `actor_id` uuid, `state` text, `item` jsonb, `created_at` timestamp with time zone

### professional_supply_boq

`contract_id` uuid, `revision` bigint, `schedule` jsonb, `digest` text, `proposed_at` timestamp with time zone

### professional_supply_contracts

`id` uuid, `source_domain` text, `grant_id` uuid, `project_id` uuid, `property_id` uuid, `contractor` uuid, `inspector` uuid, `grant_terms` jsonb, `grant_digest` text, `expires_at` timestamp with time zone, `state` text, `version` bigint, `boq_version` bigint, `accepted_at` timestamp with time zone

### professional_supply_handovers

`contract_id` uuid, `version` bigint, `actor_id` uuid, `state` text, `digest` text, `report` jsonb, `created_at` timestamp with time zone

### professional_supply_observations

`id` uuid, `contract_id` uuid, `revision` bigint, `state` text, `progress` jsonb (optional), `version` bigint, `observed_at` timestamp with time zone (optional), `failures` integer, `next_at` timestamp with time zone, `lease_id` uuid (optional)

### professional_supply_reviews

`contract_id` uuid, `revision` bigint, `reviewer` uuid, `decision` text, `reason` text, `reviewed_at` timestamp with time zone

### professional_tender_decisions

`tender_id` uuid, `decision` text, `verified_principal` uuid, `verified_company` uuid (optional), `decided_at` timestamp with time zone

### protected_messages

`id` uuid, `report_id` uuid, `side` text, `body` text, `created_at` timestamp with time zone

### protected_reports

`id` uuid, `version` bigint, `kind` text, `subject` text, `workspace_id` uuid (optional), `report_id` uuid (optional), `statement` text, `contact` text, `receipt_hash` text, `outcome` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### quality_decisions

`id` uuid, `subject_type` text, `subject_id` uuid, `subject_version` bigint, `outcome` text, `reason` text, `decided_by` uuid, `decision_reference` text, `regulator` text, `regulator_reference` text, `created_at` timestamp with time zone

### quotes

`id` uuid, `version` bigint, `workspace_id` uuid, `request_id` uuid, `revision` integer, `basis` text, `currency` text, `amount_minor` bigint, `lines` jsonb, `deliverables` text[], `assumptions` text, `reliance` text, `exclusions` text, `expense_policy` text, `expense_cap_minor` bigint, `cancellation_terms` text, `no_show_fee_minor` bigint, `starts_on` date (optional), `ends_on` date, `valid_until` timestamp with time zone, `digest` text, `issued_by` uuid (optional), `issued_at` timestamp with time zone (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### rates

`id` uuid, `workspace_id` uuid, `account_id` uuid (optional), `service` text, `rate_minor` bigint, `currency` text, `effective_on` date, `created_by` uuid, `created_at` timestamp with time zone

### refunds

`id` uuid, `workspace_id` uuid, `charge_id` uuid, `amount_minor` bigint, `currency` text, `state` text, `checked_at` timestamp with time zone, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### report_exports

`id` uuid, `report_id` uuid, `workspace_id` uuid, `kind` text, `redactions` text[], `reason` text, `original_digest` text, `digest` text, `document` text, `created_by` uuid, `created_at` timestamp with time zone

### report_reviews

`id` uuid, `report_id` uuid, `side` text, `author` text, `outcome` text, `notes` text, `manifest_digest` text, `created_at` timestamp with time zone

### report_signatures

`id` uuid, `report_id` uuid, `account_id` uuid, `discipline` text, `kind` text, `manifest_digest` text, `statement` text, `algorithm` text, `key_id` text, `signature` text, `credential_id` uuid (optional), `credential_version` bigint, `created_at` timestamp with time zone

### reports

`id` uuid, `version` bigint, `workspace_id` uuid, `mandate_id` uuid, `series_id` uuid, `revision` integer, `previous_id` uuid (optional), `change_reason` text, `case_id` uuid (optional), `kind` text, `title` text, `language` text, `body` jsonb, `signers` jsonb, `valid_until` date (optional), `property_ref` uuid (optional), `content` text, `manifest` text, `manifest_digest` text, `frozen_at` timestamp with time zone (optional), `signed_at` timestamp with time zone (optional), `delivered_at` timestamp with time zone (optional), `acknowledged_at` timestamp with time zone (optional), `acknowledged_by` text, `end_reason` text, `author_id` uuid, `expiry_notified` boolean, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone, `outcome` text, `blocking` boolean

### reputations

`workspace_id` uuid, `completed` integer, `rating_sum` bigint, `rating_count` integer, `upheld_complaints` integer

### request_messages

`id` uuid, `request_id` uuid, `side` text, `author` text, `body` text, `created_at` timestamp with time zone

### restrictions

`id` uuid, `version` bigint, `scope` text, `target_id` uuid, `effect` text, `reason_code` text, `reason` text, `authority` text, `decision_reference` text, `decision_version` integer, `expires_at` timestamp with time zone (optional), `state` text, `lifted_reference` text (optional), `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### review_versions

`review_id` uuid, `revision` integer, `content` jsonb, `author` text, `created_at` timestamp with time zone

### reviews

`id` uuid, `version` bigint, `workspace_id` uuid, `mandate_id` uuid, `party_domain` text, `party_id` uuid (optional), `party_org` uuid (optional), `client_id` uuid, `service` text, `revision` integer, `communication` integer, `timeliness` integer, `clarity` integer, `professionalism` integer, `quality` integer, `comment` text, `show_comment` boolean, `reply` text, `replied_by` uuid (optional), `replied_at` timestamp with time zone (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### room_questions

`id` uuid, `version` bigint, `workspace_id` uuid, `mandate_id` uuid, `item_id` uuid (optional), `side` text, `asked_by` text, `question` text, `answer` text, `answered_by` text, `answered_at` timestamp with time zone (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### service_catalogue

`code` text, `version` integer, `name` text, `professions` text[], `regulated` boolean, `independent` boolean, `requires_insurance` boolean, `case_kind` text (optional), `active` boolean, `jurisdictions` text[], `effective_from` timestamp with time zone, `changed_by` text, `reason` text

### service_requests

`id` uuid, `version` bigint, `workspace_id` uuid, `client_id` uuid, `offering_id` uuid (optional), `service` text, `jurisdiction` text, `assignee_id` uuid (optional), `party_domain` text, `party_id` uuid (optional), `party_org` uuid (optional), `party_role` text, `authority_reference` text, `origin_type` text, `origin_id` uuid, `property_ref` uuid (optional), `property_label` text, `project_ref` uuid (optional), `sale_ref` uuid (optional), `purpose` text, `scope` text, `deliverables` text[], `deadline` date (optional), `currency` text, `confidential` boolean, `joint_group` uuid (optional), `joint_lead` boolean, `answer_reason` text, `expires_at` timestamp with time zone, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone, `agreed_minor` bigint (optional), `agreed_expense_minor` bigint (optional)

### sign_in_codes

`id` uuid, `purpose` text, `channel` text, `destination` text, `recipient_id` uuid (optional), `session_id` uuid (optional), `phone` text (optional), `display_name` text (optional), `details` jsonb, `code_digest` text, `attempts` integer, `created_at` timestamp with time zone, `expires_at` timestamp with time zone, `closed_at` timestamp with time zone (optional)

### signing_keys

`id` text, `algorithm` text, `public_key` text, `created_at` timestamp with time zone

### standing_agreements

`id` uuid, `version` bigint, `workspace_id` uuid, `provider_id` uuid, `title` text, `currency` text, `prices` jsonb, `reliance` text, `terms` text, `max_open` integer, `starts_on` date, `ends_on` date, `digest` text, `proposed_by` uuid, `signed_by` uuid (optional), `signed_at` timestamp with time zone (optional), `reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### subscription_bills

`id` uuid, `version` bigint, `workspace_id` uuid, `subscription_id` uuid, `plan_id` uuid, `amount_minor` bigint, `currency` text, `country` text, `digest` text, `due_at` timestamp with time zone, `approved_by` uuid (optional), `approved_at` timestamp with time zone (optional), `expires_at` timestamp with time zone (optional), `payer_email` text, `intent_id` uuid (optional), `allocation_id` uuid (optional), `paid_at` timestamp with time zone (optional), `period_start` timestamp with time zone (optional), `period_end` timestamp with time zone (optional), `checked_at` timestamp with time zone (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### subscriptions

`id` uuid, `version` bigint, `workspace_id` uuid, `plan_id` uuid, `code` text, `period_start` timestamp with time zone (optional), `period_end` timestamp with time zone (optional), `trialled` boolean, `cancel_at_end` boolean, `started_by` uuid, `reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### sweep_runs

`task` text, `attempts` bigint, `failures` bigint, `consecutive_failures` bigint, `elapsed_ms` bigint, `observed_at` timestamp with time zone, `last_success_at` timestamp with time zone (optional), `last_failure_at` timestamp with time zone (optional)

### tasks

`id` uuid, `version` bigint, `workspace_id` uuid, `mandate_id` uuid (optional), `title` text, `detail` text, `assignee_id` uuid (optional), `due_on` date (optional), `priority` text, `created_by` uuid, `completed_at` timestamp with time zone (optional), `client_ref` uuid (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### tax_rates

`id` uuid, `workspace_id` uuid, `code` text, `label` text, `registration_number` text, `rate_bps` integer, `effective_on` date, `created_by` uuid, `created_at` timestamp with time zone

### tender_invitations

`tender_id` uuid, `workspace_id` uuid, `invited_at` timestamp with time zone

### tender_messages

`id` uuid, `tender_id` uuid, `workspace_id` uuid (optional), `kind` text, `reply_to` uuid (optional), `body` text, `author` text, `public` boolean, `created_at` timestamp with time zone

### tender_revisions

`tender_id` uuid, `revision` integer, `terms` jsonb, `digest` text, `note` text, `created_at` timestamp with time zone

### tenders

`id` uuid, `version` bigint, `workspace_id` uuid (optional), `party_domain` text, `party_id` uuid, `party_org` uuid (optional), `issuer_name` text, `previous_id` uuid (optional), `revision` integer, `title` text, `services` text[], `jurisdiction` text, `scope` text, `deliverables` text[], `requirements` text, `confidentiality` text, `conflict_policy` text, `visibility` text, `party_role` text, `authority_reference` text, `currency` text, `budget_minor` bigint (optional), `show_budget` boolean, `two_envelope` boolean, `minimum_score` integer, `subcontracting` boolean, `criteria` jsonb, `documents` jsonb, `property_ref` uuid (optional), `property_label` text, `project_ref` uuid (optional), `closes_at` timestamp with time zone, `published_at` timestamp with time zone (optional), `opened_at` timestamp with time zone (optional), `priced_at` timestamp with time zone (optional), `awarded_bid` uuid (optional), `awarded_by` text, `end_reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### usage_events

`workspace_id` uuid, `feature` text, `event_key` text, `amount` integer, `month` date, `created_at` timestamp with time zone

### usage_totals

`workspace_id` uuid, `feature` text, `month` date, `used` bigint

### visit_grants

`id` uuid, `version` bigint, `booking_id` uuid, `workspace_id` uuid, `holder_id` uuid, `scope` text, `granted_by` text, `valid_from` timestamp with time zone, `valid_to` timestamp with time zone, `used_at` timestamp with time zone (optional), `left_at` timestamp with time zone (optional), `revoked_at` timestamp with time zone (optional), `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### visit_records

`id` uuid, `booking_id` uuid, `grant_id` uuid (optional), `account_id` uuid, `kind` text, `note` text, `consent` boolean, `latitude` numeric(6,3) (optional), `longitude` numeric(7,3) (optional), `evidence_ids` uuid[], `recorded_at` timestamp with time zone, `created_at` timestamp with time zone

### webhook_deliveries

`id` uuid, `version` bigint, `workspace_id` uuid, `webhook_id` uuid, `event_id` uuid, `kind` text, `payload` text, `attempts` integer, `next_attempt_at` timestamp with time zone, `last_status` integer, `last_error` text, `delivered_at` timestamp with time zone (optional), `replay_of` uuid (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### webhooks

`id` uuid, `version` bigint, `workspace_id` uuid, `url` text, `portfolio_ids` uuid[], `kinds` text[], `secret_revision` integer, `previous_until` timestamp with time zone (optional), `verified_at` timestamp with time zone (optional), `created_by` uuid, `reason` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### work_entries

`id` uuid, `version` bigint, `workspace_id` uuid, `account_id` uuid, `mandate_id` uuid (optional), `task_id` uuid (optional), `kind` text, `done_on` date, `description` text, `category` text, `minutes` integer, `billable` boolean, `rate_minor` bigint, `amount_minor` bigint, `currency` text, `media_id` uuid (optional), `sha256` text, `corrects_id` uuid (optional), `invoice_id` uuid (optional), `decided_by` uuid (optional), `decided_at` timestamp with time zone (optional), `reason` text, `client_ref` uuid (optional), `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### workspace_exports

`id` uuid, `workspace_id` uuid, `account_id` uuid, `purpose` text, `sections` text[], `counts` jsonb, `expires_at` timestamp with time zone, `created_at` timestamp with time zone

### workspace_memberships

`id` uuid, `version` bigint, `workspace_id` uuid, `account_id` uuid, `state` text, `roles` text[], `unit_id` uuid (optional), `title` text, `weekly_capacity_hours` integer, `approval_limit_minor` bigint (optional), `approval_currency` text (optional), `expires_at` timestamp with time zone (optional), `ended_reason` text (optional), `created_at` timestamp with time zone, `updated_at` timestamp with time zone

### workspaces

`id` uuid, `kind` text, `account_id` uuid (optional), `firm_id` uuid (optional), `name` text, `state` text, `created_at` timestamp with time zone, `updated_at` timestamp with time zone
