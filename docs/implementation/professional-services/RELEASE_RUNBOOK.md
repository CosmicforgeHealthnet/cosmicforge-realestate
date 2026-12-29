# Release runbook

Nothing here was run against a live environment. A staging deployment, a cutover, a
provider and production each need their own approval. Production uses the image
digests that staging certified; it does not rebuild them.

## 1. Before

1. All required workflows are green on one commit of `staging`. Record the run ids
   and the image digests from the `images` workflow.
2. A backup of `professional_services_db` and `property_operations_db` was restored
   somewhere else and opened there.
3. The settings below exist in the secret store. Names only; never put values in the
   repository.
4. The broker has the permissions of `infrastructure/docker/staging/broker.conf`. New
   since the original version: Property Operations consumes
   `REALESTATE_PROFESSIONAL` as `property-operations-service--professional-passport`.
5. The runtime role of Property Operations may select, insert, update and delete in
   `property_operations.passport_policies`, `passport_components`, `passport_syncs`,
   `passport_grants` and `sign_in_setups`. The migration role owns them; the runtime role gets nothing by
   itself.

| Setting | Process | Without it |
|---|---|---|
| `PROFESSIONAL_MFA_ENCRYPTION_KEY`, `PROFESSIONAL_MFA_ENCRYPTION_KEY_ID` | API | Second factors, signatures and approvals that need one are off |
| `PROFESSIONAL_REPORT_SIGNING_KEY`, `PROFESSIONAL_REPORT_SIGNING_KEY_ID` | API | Reports, certificates and exports cannot be signed |
| `PROFESSIONAL_WEBHOOK_SECRET_KEY` | API | Callbacks of institutions are off |
| `VERIFICATION_SERVICE_URL`, `PAYMENT_SERVICE_URL`, `NOTIFICATION_SERVICE_URL`, `MARKETPLACE_SERVICE_URL`, `PROPERTY_MANAGER_SERVICE_URL`, `VENDOR_ARTISAN_SERVICE_URL` | API, worker | That connection answers 503; nothing is assumed |
| `PROFESSIONAL_CFMEET_API_BASE_URL`, `PROFESSIONAL_CFMEET_API_CREDENTIAL`, `PROFESSIONAL_CFMEET_ACTING_PRINCIPAL_ID`, `PROFESSIONAL_CFMEET_PRINCIPALS` | worker | Conversations wait and say so |
| `PROFESSIONAL_AI_ENABLED`, `COSMICFORGE_AI_SERVICE_URL` | API, worker | Assistance is off, which is the default |
| `PROFESSIONAL_SERVICES_SERVICE_URL` | Marketplace, Property Manager, Admin, Property Operations | Their professional pages answer 503 |

Losing the signing key does not invalidate old reports: the public key stays in
`signing_keys`. Losing the second-factor key locks every enrolled account; back it up.

## 2. Release

1. Media, Notification and Payment first: they accept the new file class, notice
   callers and payers.
2. Stop the Professional Services worker, then the API. Take the backup.
3. Run `professional-services-migrate`. Expect version 26. Repeating it is safe.
4. Start the API, then the worker. Wait for `/ready`.
5. Property Operations: stop the API, run its migrations (up to version 10), grant the tables named above, start
   the API and the worker.
6. Marketplace, Property Manager, Admin, and the gateway last.

## 3. After

- `GET /ready` answers 200 on every service.
- `GET /professional-services/operations` through Admin shows migration 26, no
  missing connection that you expect, and no failing task.
- Compare the digests of the original tables with the queries in
  `MIGRATION_RECONCILIATION.md`.
- Sign in with an original account, read its appointment, refresh, sign out.
- Search the public directory; open one card.
- `ps_operational_observation_available` is 1 and the alert rules in
  `infrastructure/observability/professional-services.rules.yml` are loaded.

## 4. Going back

| Situation | Action |
|---|---|
| A migration failed | The version before it is intact. Repair and run it again |
| The new version misbehaves and no new record exists | `migrate down-to 9`, start the old image |
| New records exist | The down migration refuses. Repair forward, or restore the backup and accept the loss of everything since; that is an owner's decision |
| The listing gate stops good listings | An administrator adds a policy without requirements. No release needed |
| Assistance misbehaves | Set `PROFESSIONAL_AI_ENABLED=false` and restart. Ordinary work goes on |

## 5. Alerts

### ProfessionalServicesOperationalDataUnavailable
The worker cannot read its database or is not running. Check the database connection
and the worker log.

### ProfessionalServicesEventsDead
An event was refused too often. `GET /professional-services/operations/stuck` through
Admin names it; repair the cause, then retry it there with a reason. Never edit the
row.

### ProfessionalServicesEventsLate
The broker is unreachable or the worker is behind. Events are safe in the outbox and
go out in order when it returns.

### ProfessionalServicesNoticesFailed
Notification refused a notice. The error class is on the notice; retry after repair.

### ProfessionalServicesNoticesLate
Notification is slow or down. Notices keep their key, so a retry is not a second one.

### ProfessionalServicesWebhooksDead
An institution's address failed every attempt. Tell the institution; it can replay
the callback itself.

### ProfessionalServicesBatchesLate
Not enough workers, or no eligible professional. The portfolio shows the rows that
could not be assigned.

### ProfessionalServicesPaymentOutcomeUnknown
Payment did not answer or gave no final state. Do not collect again. Look the charge
up in Payment by its reference; the service reads it back until it is final.

### ProfessionalServicesPaymentReadbackLate
The finance task or Payment is slow. No charge changes until Payment answers.

### ProfessionalServicesExpiredCredentialStillVerified
The credential task is behind. Use of the licence is already refused by its date;
repair the task so that the public card follows.

### ProfessionalServicesEvidenceRefusals
Many refused reads. Look at `GET /access-history` of the workspace and at the source
addresses; restrict an account through Admin if it is abuse.

### ProfessionalServicesTaskFailing
`GET /professional-services/operations` names the task and its last error. Other
tasks go on.

### ProfessionalServicesTaskStopped
The worker is stopped or cannot take its lease. Restart one worker; the lease ends by
itself.

### ProfessionalServicesDatabaseLocks
Find the blocking session in `pg_stat_activity`. A long export or a manual session is
the usual cause.
