<!-- Written by scripts/professional_services/documents.py. Do not edit. -->

# Migration and reconciliation

The nine original migrations are unchanged; `baseline-inventory.json` holds their
SHA-256. Migrations 00010 to 00023 add to them.

| Original record | Becomes | Rule |
|---|---|---|
| `domain_accounts` | The same row, plus one personal workspace and a proprietor membership | Id, email and status unchanged; the password hash is removed (00024) and the account signs in with a code to its email address |
| `auth_sessions`, `auth_refresh_tokens` | The same rows | Sessions work until they expire; new columns are empty |
| `professional_profiles` | The same row, plus one credential with the same id | `UNVERIFIED` becomes `DRAFT`, `PENDING` becomes `UNDER_REVIEW`; other states keep their name. A trigger keeps both in step |
| Two accounts with one licence | A row in `credential_conflicts` | The newer credential is quarantined. Nothing is merged |
| `professional_contractor_companies` | The same row, plus one firm | Never verified by assumption; registration number and address are marked as not stated |
| `appointments`, `findings`, `certification_requests`, `owner_engagements` and their updates | The same rows | Served by the original operations |
| `professional_supply_*`, `professional_project_defects`, tenders and history | The same rows | Served by the original operations |
| `outbox_events`, `processed_events` | The same rows | Waiting events are still sent once |
| Payment references | None existed | The original service never called Payment |

## Running it

- **Order:** backup, stop writers, `migrate up`, start the worker, start the API.
  The upgrade runs in transactions; a failed migration leaves the version before it.
- **Repeat:** running `migrate up` again changes nothing. A backfill that was
  interrupted continues from the last finished migration.
- **Two versions at once.** Original routes and columns stay. A process of the
  version before can still write accounts and profiles; the new tables follow
  through triggers. It does not know firms, restrictions or step-up, so stop it
  before staff are invited or a restriction is recorded.
- **Going back:** the down migrations refuse as soon as new records exist, so no
  data is lost silently. Restore the backup, or repair forward.

`TestPSMigrationPopulatedUpgrade` runs the upgrade on a populated version 9
database with every profile state, a duplicate licence and two contractor
companies, goes back, and repeats. `TestPSMigrationInterruptionAndRestore` adds old
appointments, findings, engagements, a construction contract, a suspended account
and a waiting event. It stops half way, continues, compares a digest of every
original row, writes the way the old version did, and then restores a `pg_dump` and
compares every table. No production data was used.

## Listing gate: existing records

The publication gate is in Property Operations (migration 00008). It ships without
a policy, so no existing listing changes. An administrator adds a policy with two
dates: when new publications need proof, and when listings that are already live
need it. An existing record is never marked verified: until a professional's
signed report is accepted, the listing answers what is missing. To roll back, the
administrator adds a policy without requirements; the history stays. A category
without a policy is excluded.

## Every original table and column

Migration 00024 removes the password hash. The version 9 comparison schema comes from a downgrade and contains its empty rollback default. All other columns retain their types, defaults and nullability.

### appointments

| Column | Type | NULL | Default |
|---|---|---|---|
| `id` | uuid | no |  |
| `business_appointment_id` | uuid | no |  |
| `organisation_id` | uuid | no |  |
| `property_id` | uuid | no |  |
| `professional_account_id` | uuid | no |  |
| `kind` | text | no |  |
| `title` | text | no |  |
| `purpose` | text | no | ''::text |
| `state` | text | no |  |
| `business_state` | text | no |  |
| `report_reference` | uuid | yes |  |
| `version` | bigint | no | 1 |
| `created_at` | timestamp with time zone | no | now() |
| `updated_at` | timestamp with time zone | no | now() |

Added columns: none.
Uniqueness and references: `FOREIGN KEY (professional_account_id) REFERENCES domain_accounts(id)`; `PRIMARY KEY (id)`; `UNIQUE (business_appointment_id)`.
Unique index: `CREATE UNIQUE INDEX appointments_business_appointment_id_key ON public.appointments USING btree (business_appointment_id)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY id)) FROM (SELECT id,business_appointment_id,organisation_id,property_id,professional_account_id,kind,title,purpose,state,business_state,report_reference,version,created_at,updated_at FROM appointments) x` gives the same answer before and after.

### audit_events

| Column | Type | NULL | Default |
|---|---|---|---|
| `audit_id` | uuid | no |  |
| `occurred_at` | timestamp with time zone | no |  |
| `service` | text | no |  |
| `action` | text | no |  |
| `actor_type` | text | no |  |
| `actor_domain` | text | yes |  |
| `actor_id` | uuid | yes |  |
| `calling_service` | text | yes |  |
| `target_type` | text | no |  |
| `target_id` | uuid | no |  |
| `request_id` | text | yes |  |
| `trace_id` | text | yes |  |
| `result` | text | no |  |
| `changes` | jsonb | yes |  |
| `metadata` | jsonb | yes |  |

Added columns: none.
Uniqueness and references: `PRIMARY KEY (audit_id)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY audit_id)) FROM (SELECT audit_id,occurred_at,service,action,actor_type,actor_domain,actor_id,calling_service,target_type,target_id,request_id,trace_id,result,changes,metadata FROM audit_events) x` gives the same answer before and after.

### auth_refresh_tokens

| Column | Type | NULL | Default |
|---|---|---|---|
| `id` | uuid | no |  |
| `session_id` | uuid | no |  |
| `token_hash` | text | no |  |
| `issued_at` | timestamp with time zone | no |  |
| `expires_at` | timestamp with time zone | no |  |
| `consumed_at` | timestamp with time zone | yes |  |
| `replaced_by` | uuid | yes |  |

Added columns: none.
Uniqueness and references: `FOREIGN KEY (session_id) REFERENCES auth_sessions(id)`; `PRIMARY KEY (id)`; `UNIQUE (token_hash)`.
Unique index: `CREATE UNIQUE INDEX auth_refresh_tokens_token_hash_key ON public.auth_refresh_tokens USING btree (token_hash)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY id)) FROM (SELECT id,session_id,token_hash,issued_at,expires_at,consumed_at,replaced_by FROM auth_refresh_tokens) x` gives the same answer before and after.

### auth_sessions

| Column | Type | NULL | Default |
|---|---|---|---|
| `id` | uuid | no |  |
| `account_id` | uuid | no |  |
| `created_at` | timestamp with time zone | no |  |
| `expires_at` | timestamp with time zone | no |  |
| `last_refreshed_at` | timestamp with time zone | no |  |
| `revoked_at` | timestamp with time zone | yes |  |
| `revoke_reason` | text | yes |  |
| `user_agent` | text | yes |  |

Added columns: `step_up_at`, `step_up_method`, `workspace_id`, `device_id`, `ip_hash`, `mfa_at`.
Uniqueness and references: `FOREIGN KEY (account_id) REFERENCES domain_accounts(id)`; `PRIMARY KEY (id)`.
Changed rules: added `CHECK ((step_up_method = ANY (ARRAY['PASSWORD'::text, 'EMAIL_CODE'::text, 'TOTP'::text, 'RECOVERY_CODE'::text])))`; added `FOREIGN KEY (device_id) REFERENCES auth_devices(id)`; added `FOREIGN KEY (workspace_id) REFERENCES workspaces(id)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY id)) FROM (SELECT id,account_id,created_at,expires_at,last_refreshed_at,revoked_at,revoke_reason,user_agent FROM auth_sessions) x` gives the same answer before and after.

### certification_requests

| Column | Type | NULL | Default |
|---|---|---|---|
| `id` | uuid | no |  |
| `business_certification_id` | uuid | no |  |
| `organisation_id` | uuid | no |  |
| `development_id` | uuid | no |  |
| `professional_account_id` | uuid | no |  |
| `milestone_id` | text | no | ''::text |
| `title` | text | no |  |
| `state` | text | no |  |
| `certificate_reference` | text | yes |  |
| `version` | bigint | no | 1 |
| `created_at` | timestamp with time zone | no | now() |
| `updated_at` | timestamp with time zone | no | now() |

Added columns: none.
Uniqueness and references: `FOREIGN KEY (professional_account_id) REFERENCES domain_accounts(id)`; `PRIMARY KEY (id)`; `UNIQUE (business_certification_id)`.
Unique index: `CREATE UNIQUE INDEX certification_requests_business_certification_id_key ON public.certification_requests USING btree (business_certification_id)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY id)) FROM (SELECT id,business_certification_id,organisation_id,development_id,professional_account_id,milestone_id,title,state,certificate_reference,version,created_at,updated_at FROM certification_requests) x` gives the same answer before and after.

### domain_accounts

| Column | Type | NULL | Default |
|---|---|---|---|
| `id` | uuid | no |  |
| `email` | text | no |  |
| `display_name` | text | no |  |
| `roles` | text[] | no | '{}'::text[] |
| `status` | text | no | 'ACTIVE'::text |
| `version` | bigint | no | 1 |
| `created_at` | timestamp with time zone | no | now() |
| `updated_at` | timestamp with time zone | no | now() |
| `password_hash` | text | no | ''::text |

Added columns: `email_verified_at`, `locale`, `timezone`, `phone`, `phone_verified_at`, `held_status`.
Uniqueness and references: `PRIMARY KEY (id)`; `UNIQUE (email)`.
Unique index: `CREATE UNIQUE INDEX domain_accounts_email_key ON public.domain_accounts USING btree (email)`.
Changed rules: removed `CHECK ((status = ANY (ARRAY['ACTIVE'::text, 'SUSPENDED'::text])))`; added `CHECK (((held_status IS NULL) OR (status <> 'ACTIVE'::text)))`; added `CHECK ((locale ~ '^[a-z]{2}(-[A-Z]{2})?$'::text))`; added `CHECK ((phone ~ '^\+[1-9][0-9]{7,14}$'::text))`; added `CHECK (((phone_verified_at IS NULL) OR (phone IS NOT NULL)))`; added `CHECK ((status = ANY (ARRAY['PENDING_VERIFICATION'::text, 'ACTIVE'::text, 'SUSPENDED'::text, 'CLOSED'::text])))`; added `CHECK (((length(timezone) >= 1) AND (length(timezone) <= 64)))`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY id)) FROM (SELECT id,email,display_name,roles,status,version,created_at,updated_at FROM domain_accounts) x` gives the same answer before and after.

### findings

| Column | Type | NULL | Default |
|---|---|---|---|
| `id` | uuid | no |  |
| `appointment_id` | uuid | no |  |
| `business_finding_id` | uuid | no |  |
| `kind` | text | no |  |
| `title` | text | no |  |
| `evidence_refs` | uuid[] | no |  |
| `created_by` | uuid | no |  |
| `created_at` | timestamp with time zone | no | now() |

Added columns: none.
Uniqueness and references: `FOREIGN KEY (appointment_id) REFERENCES appointments(id)`; `FOREIGN KEY (created_by) REFERENCES domain_accounts(id)`; `PRIMARY KEY (id)`; `UNIQUE (business_finding_id)`.
Unique index: `CREATE UNIQUE INDEX findings_business_finding_id_key ON public.findings USING btree (business_finding_id)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY id)) FROM (SELECT id,appointment_id,business_finding_id,kind,title,evidence_refs,created_by,created_at FROM findings) x` gives the same answer before and after.

### idempotency_records

| Column | Type | NULL | Default |
|---|---|---|---|
| `id` | uuid | no |  |
| `scope` | text | no |  |
| `caller_type` | text | no |  |
| `caller_id` | text | no |  |
| `idempotency_key` | text | no |  |
| `request_hash` | text | no |  |
| `status` | text | no |  |
| `response_code` | integer | yes |  |
| `response_body` | bytea | yes |  |
| `resource_type` | text | yes |  |
| `resource_id` | text | yes |  |
| `attempts` | integer | no | 1 |
| `locked_until` | timestamp with time zone | yes |  |
| `created_at` | timestamp with time zone | no | now() |
| `updated_at` | timestamp with time zone | no | now() |
| `expires_at` | timestamp with time zone | no |  |

Added columns: none.
Uniqueness and references: `PRIMARY KEY (id)`; `UNIQUE (scope, caller_type, caller_id, idempotency_key)`.
Unique index: `CREATE UNIQUE INDEX idempotency_records_key_uniq ON public.idempotency_records USING btree (scope, caller_type, caller_id, idempotency_key)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY id)) FROM (SELECT id,scope,caller_type,caller_id,idempotency_key,request_hash,status,response_code,response_body,resource_type,resource_id,attempts,locked_until,created_at,updated_at,expires_at FROM idempotency_records) x` gives the same answer before and after.

### outbox_events

| Column | Type | NULL | Default |
|---|---|---|---|
| `event_id` | uuid | no |  |
| `event_type` | text | no |  |
| `producer` | text | no |  |
| `aggregate_type` | text | no |  |
| `aggregate_id` | uuid | no |  |
| `subject` | text | no |  |
| `trace_id` | text | yes |  |
| `actor_domain` | text | yes |  |
| `actor_id` | uuid | yes |  |
| `metadata` | jsonb | yes |  |
| `payload` | jsonb | no |  |
| `occurred_at` | timestamp with time zone | no |  |
| `attempts` | integer | no | 0 |
| `next_attempt_at` | timestamp with time zone | no | now() |
| `lease_owner` | text | yes |  |
| `lease_expires_at` | timestamp with time zone | yes |  |
| `published_at` | timestamp with time zone | yes |  |
| `dead_at` | timestamp with time zone | yes |  |
| `last_error` | text | yes |  |
| `created_at` | timestamp with time zone | no | now() |

Added columns: none.
Uniqueness and references: `PRIMARY KEY (event_id)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY event_id)) FROM (SELECT event_id,event_type,producer,aggregate_type,aggregate_id,subject,trace_id,actor_domain,actor_id,metadata,payload,occurred_at,attempts,next_attempt_at,lease_owner,lease_expires_at,published_at,dead_at,last_error,created_at FROM outbox_events) x` gives the same answer before and after.

### owner_engagement_updates

| Column | Type | NULL | Default |
|---|---|---|---|
| `id` | uuid | no |  |
| `engagement_id` | uuid | no |  |
| `update_type` | text | no |  |
| `body` | jsonb | no |  |
| `created_by` | uuid | no |  |
| `created_at` | timestamp with time zone | no | now() |

Added columns: none.
Uniqueness and references: `FOREIGN KEY (created_by) REFERENCES domain_accounts(id)`; `FOREIGN KEY (engagement_id) REFERENCES owner_engagements(id)`; `PRIMARY KEY (id)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY id)) FROM (SELECT id,engagement_id,update_type,body,created_by,created_at FROM owner_engagement_updates) x` gives the same answer before and after.

### owner_engagements

| Column | Type | NULL | Default |
|---|---|---|---|
| `id` | uuid | no |  |
| `owner_appointment_id` | uuid | no |  |
| `professional_account_id` | uuid | no |  |
| `professional_ref` | uuid | no |  |
| `property_id` | uuid | yes |  |
| `sale_id` | uuid | yes |  |
| `purpose` | text | no |  |
| `scope` | text | no | ''::text |
| `status` | text | no |  |
| `data_room_grant_id` | uuid | yes |  |
| `due_by` | date | yes |  |
| `owner_version` | bigint | no |  |
| `created_at` | timestamp with time zone | no | now() |
| `updated_at` | timestamp with time zone | no | now() |

Added columns: none.
Uniqueness and references: `FOREIGN KEY (professional_account_id) REFERENCES domain_accounts(id)`; `PRIMARY KEY (id)`; `UNIQUE (owner_appointment_id)`.
Unique index: `CREATE UNIQUE INDEX owner_engagements_owner_appointment_id_key ON public.owner_engagements USING btree (owner_appointment_id)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY id)) FROM (SELECT id,owner_appointment_id,professional_account_id,professional_ref,property_id,sale_id,purpose,scope,status,data_room_grant_id,due_by,owner_version,created_at,updated_at FROM owner_engagements) x` gives the same answer before and after.

### processed_events

| Column | Type | NULL | Default |
|---|---|---|---|
| `consumer` | text | no |  |
| `event_id` | uuid | no |  |
| `event_type` | text | no |  |
| `processed_at` | timestamp with time zone | no | now() |

Added columns: none.
Uniqueness and references: `PRIMARY KEY (consumer, event_id)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY consumer, event_id)) FROM (SELECT consumer,event_id,event_type,processed_at FROM processed_events) x` gives the same answer before and after.

### professional_company_evidence

| Column | Type | NULL | Default |
|---|---|---|---|
| `media_id` | uuid | no |  |
| `company_id` | uuid | no |  |
| `purpose` | text | no |  |

Added columns: none.
Uniqueness and references: `FOREIGN KEY (company_id) REFERENCES professional_contractor_companies(id)`; `PRIMARY KEY (media_id)`; `UNIQUE (company_id, purpose)`.
Unique index: `CREATE UNIQUE INDEX professional_company_evidence_company_id_purpose_key ON public.professional_company_evidence USING btree (company_id, purpose)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY media_id)) FROM (SELECT media_id,company_id,purpose FROM professional_company_evidence) x` gives the same answer before and after.

### professional_construction_tenders

| Column | Type | NULL | Default |
|---|---|---|---|
| `id` | uuid | no |  |
| `source_domain` | text | no |  |
| `grant_id` | uuid | no |  |
| `contractor` | uuid | no |  |
| `company_id` | uuid | yes |  |
| `grant_digest` | text | no |  |
| `expires_at` | timestamp with time zone | no |  |
| `created_at` | timestamp with time zone | no | clock_timestamp() |

Added columns: none.
Uniqueness and references: `FOREIGN KEY (company_id) REFERENCES professional_contractor_companies(id)`; `FOREIGN KEY (contractor) REFERENCES professional_profiles(account_id)`; `PRIMARY KEY (id)`; `UNIQUE (source_domain, grant_id)`.
Unique index: `CREATE UNIQUE INDEX professional_construction_tenders_source_domain_grant_id_key ON public.professional_construction_tenders USING btree (source_domain, grant_id)`.
Changed rules: removed `CHECK ((source_domain = ANY (ARRAY['individual-owner'::text, 'business-operations'::text])))`; added `CHECK ((source_domain = ANY (ARRAY['individual-owner'::text, 'business-operations'::text, 'marketplace'::text])))`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY id)) FROM (SELECT id,source_domain,grant_id,contractor,company_id,grant_digest,expires_at,created_at FROM professional_construction_tenders) x` gives the same answer before and after.

### professional_contractor_companies

| Column | Type | NULL | Default |
|---|---|---|---|
| `id` | uuid | no |  |
| `principal` | uuid | no |  |
| `registered_name` | text | no |  |
| `dossier_digest` | text | no |  |
| `verification_id` | uuid | yes |  |
| `created_at` | timestamp with time zone | no | clock_timestamp() |
| `submitted_at` | timestamp with time zone | yes |  |

Added columns: none.
Uniqueness and references: `FOREIGN KEY (principal) REFERENCES professional_profiles(account_id)`; `PRIMARY KEY (id)`; `UNIQUE (dossier_digest)`; `UNIQUE (verification_id)`.
Unique index: `CREATE UNIQUE INDEX professional_contractor_companies_dossier_digest_key ON public.professional_contractor_companies USING btree (dossier_digest)`.
Unique index: `CREATE UNIQUE INDEX professional_contractor_companies_verification_id_key ON public.professional_contractor_companies USING btree (verification_id)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY id)) FROM (SELECT id,principal,registered_name,dossier_digest,verification_id,created_at,submitted_at FROM professional_contractor_companies) x` gives the same answer before and after.

### professional_profiles

| Column | Type | NULL | Default |
|---|---|---|---|
| `account_id` | uuid | no |  |
| `id` | uuid | no |  |
| `profession` | text | no |  |
| `license_number` | text | no |  |
| `state` | text | no |  |
| `verification_id` | uuid | yes |  |
| `verified_at` | timestamp with time zone | yes |  |
| `expires_at` | timestamp with time zone | yes |  |
| `version` | bigint | no | 1 |
| `created_at` | timestamp with time zone | no | now() |
| `updated_at` | timestamp with time zone | no | now() |
| `display_name` | text | yes |  |
| `regions` | text[] | no | '{}'::text[] |
| `languages` | text[] | no | '{}'::text[] |
| `fee_from_minor` | bigint | yes |  |
| `fee_currency` | text | yes |  |
| `listed` | boolean | no | false |

Added columns: none.
Uniqueness and references: `FOREIGN KEY (account_id) REFERENCES domain_accounts(id)`; `PRIMARY KEY (account_id)`; `UNIQUE (id)`.
Unique index: `CREATE UNIQUE INDEX professional_profiles_id_key ON public.professional_profiles USING btree (id)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY account_id)) FROM (SELECT account_id,id,profession,license_number,state,verification_id,verified_at,expires_at,version,created_at,updated_at,display_name,regions,languages,fee_from_minor,fee_currency,listed FROM professional_profiles) x` gives the same answer before and after.

### professional_progress_history

| Column | Type | NULL | Default |
|---|---|---|---|
| `observation_id` | uuid | no |  |
| `version` | bigint | no |  |
| `state` | text | no |  |
| `progress` | jsonb | yes |  |
| `observed_at` | timestamp with time zone | no |  |

Added columns: none.
Uniqueness and references: `FOREIGN KEY (observation_id) REFERENCES professional_supply_observations(id)`; `PRIMARY KEY (observation_id, version)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY observation_id, version)) FROM (SELECT observation_id,version,state,progress,observed_at FROM professional_progress_history) x` gives the same answer before and after.

### professional_project_defects

| Column | Type | NULL | Default |
|---|---|---|---|
| `contract_id` | uuid | no |  |
| `reference` | uuid | no |  |
| `acceptance_id` | uuid | no |  |
| `handover_digest` | text | no |  |
| `version` | bigint | no |  |
| `actor_id` | uuid | no |  |
| `state` | text | no |  |
| `item` | jsonb | no |  |
| `created_at` | timestamp with time zone | no | clock_timestamp() |

Added columns: none.
Uniqueness and references: `FOREIGN KEY (contract_id) REFERENCES professional_supply_contracts(id)`; `FOREIGN KEY (handover_digest) REFERENCES professional_supply_handovers(digest)`; `PRIMARY KEY (contract_id, reference, version)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY contract_id, reference, version)) FROM (SELECT contract_id,reference,acceptance_id,handover_digest,version,actor_id,state,item,created_at FROM professional_project_defects) x` gives the same answer before and after.

### professional_supply_boq

| Column | Type | NULL | Default |
|---|---|---|---|
| `contract_id` | uuid | no |  |
| `revision` | bigint | no |  |
| `schedule` | jsonb | no |  |
| `digest` | text | no |  |
| `proposed_at` | timestamp with time zone | no | clock_timestamp() |

Added columns: none.
Uniqueness and references: `FOREIGN KEY (contract_id) REFERENCES professional_supply_contracts(id)`; `PRIMARY KEY (contract_id, revision)`; `UNIQUE (digest)`.
Unique index: `CREATE UNIQUE INDEX professional_supply_boq_digest_key ON public.professional_supply_boq USING btree (digest)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY contract_id, revision)) FROM (SELECT contract_id,revision,schedule,digest,proposed_at FROM professional_supply_boq) x` gives the same answer before and after.

### professional_supply_contracts

| Column | Type | NULL | Default |
|---|---|---|---|
| `id` | uuid | no |  |
| `source_domain` | text | no |  |
| `grant_id` | uuid | no |  |
| `project_id` | uuid | no |  |
| `property_id` | uuid | no |  |
| `contractor` | uuid | no |  |
| `inspector` | uuid | no |  |
| `grant_terms` | jsonb | no |  |
| `grant_digest` | text | no |  |
| `expires_at` | timestamp with time zone | no |  |
| `state` | text | no |  |
| `version` | bigint | no | 1 |
| `boq_version` | bigint | no | 0 |
| `accepted_at` | timestamp with time zone | no | clock_timestamp() |

Added columns: none.
Uniqueness and references: `FOREIGN KEY (contractor) REFERENCES professional_profiles(account_id)`; `FOREIGN KEY (inspector) REFERENCES professional_profiles(account_id)`; `PRIMARY KEY (id)`; `UNIQUE (source_domain, grant_id)`.
Unique index: `CREATE UNIQUE INDEX professional_supply_contracts_source_domain_grant_id_key ON public.professional_supply_contracts USING btree (source_domain, grant_id)`.
Changed rules: removed `CHECK ((source_domain = ANY (ARRAY['individual-owner'::text, 'business-operations'::text])))`; added `CHECK ((source_domain = ANY (ARRAY['individual-owner'::text, 'business-operations'::text, 'marketplace'::text])))`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY id)) FROM (SELECT id,source_domain,grant_id,project_id,property_id,contractor,inspector,grant_terms,grant_digest,expires_at,state,version,boq_version,accepted_at FROM professional_supply_contracts) x` gives the same answer before and after.

### professional_supply_handovers

| Column | Type | NULL | Default |
|---|---|---|---|
| `contract_id` | uuid | no |  |
| `version` | bigint | no |  |
| `actor_id` | uuid | no |  |
| `state` | text | no |  |
| `digest` | text | no |  |
| `report` | jsonb | no |  |
| `created_at` | timestamp with time zone | no | clock_timestamp() |

Added columns: none.
Uniqueness and references: `FOREIGN KEY (actor_id) REFERENCES professional_profiles(account_id)`; `FOREIGN KEY (contract_id) REFERENCES professional_supply_contracts(id)`; `PRIMARY KEY (contract_id, version)`; `UNIQUE (digest)`.
Unique index: `CREATE UNIQUE INDEX professional_final_handover ON public.professional_supply_handovers USING btree (contract_id) WHERE (state = 'APPROVED'::text)`.
Unique index: `CREATE UNIQUE INDEX professional_supply_handovers_digest_key ON public.professional_supply_handovers USING btree (digest)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY contract_id, version)) FROM (SELECT contract_id,version,actor_id,state,digest,report,created_at FROM professional_supply_handovers) x` gives the same answer before and after.

### professional_supply_observations

| Column | Type | NULL | Default |
|---|---|---|---|
| `id` | uuid | no |  |
| `contract_id` | uuid | no |  |
| `revision` | bigint | no |  |
| `state` | text | no | 'PENDING'::text |
| `progress` | jsonb | yes |  |
| `version` | bigint | no | 0 |
| `observed_at` | timestamp with time zone | yes |  |
| `failures` | integer | no | 0 |
| `next_at` | timestamp with time zone | no | clock_timestamp() |
| `lease_id` | uuid | yes |  |

Added columns: none.
Uniqueness and references: `FOREIGN KEY (contract_id, revision) REFERENCES professional_supply_boq(contract_id, revision)`; `PRIMARY KEY (id)`; `UNIQUE (contract_id, revision)`.
Unique index: `CREATE UNIQUE INDEX professional_supply_observations_contract_id_revision_key ON public.professional_supply_observations USING btree (contract_id, revision)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY id)) FROM (SELECT id,contract_id,revision,state,progress,version,observed_at,failures,next_at,lease_id FROM professional_supply_observations) x` gives the same answer before and after.

### professional_supply_reviews

| Column | Type | NULL | Default |
|---|---|---|---|
| `contract_id` | uuid | no |  |
| `revision` | bigint | no |  |
| `reviewer` | uuid | no |  |
| `decision` | text | no |  |
| `reason` | text | no |  |
| `reviewed_at` | timestamp with time zone | no | clock_timestamp() |

Added columns: none.
Uniqueness and references: `FOREIGN KEY (contract_id, revision) REFERENCES professional_supply_boq(contract_id, revision)`; `FOREIGN KEY (reviewer) REFERENCES professional_profiles(account_id)`; `PRIMARY KEY (contract_id, revision)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY contract_id, revision)) FROM (SELECT contract_id,revision,reviewer,decision,reason,reviewed_at FROM professional_supply_reviews) x` gives the same answer before and after.

### professional_tender_decisions

| Column | Type | NULL | Default |
|---|---|---|---|
| `tender_id` | uuid | no |  |
| `decision` | text | no |  |
| `verified_principal` | uuid | no |  |
| `verified_company` | uuid | yes |  |
| `decided_at` | timestamp with time zone | no | clock_timestamp() |

Added columns: none.
Uniqueness and references: `FOREIGN KEY (tender_id) REFERENCES professional_construction_tenders(id)`; `PRIMARY KEY (tender_id)`.
Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY tender_id)) FROM (SELECT tender_id,decision,verified_principal,verified_company,decided_at FROM professional_tender_decisions) x` gives the same answer before and after.
