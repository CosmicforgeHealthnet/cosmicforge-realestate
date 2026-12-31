# Monitoring

One set of files watches every service. It is ready for staging and is not running
anywhere yet: it needs the server, and an address that receives the alerts.

| File in `infrastructure/monitoring` | What it does |
|---|---|
| `docker-compose.yml` | Collector, Prometheus, Alertmanager, Grafana and the probes, beside the stack |
| `otel-collector.yml` | Takes the measurements of the services |
| `prometheus.yml`, `blackbox.yml` | What is asked, and how often. Each API and each worker is probed at `/ready` |
| `rules/platform.yml` | Alerts for all services. Professional Services keeps [its own rules](../../infrastructure/observability/professional-services.rules.yml) in addition |
| `tests/platform.yml` | Tests of the alerts |
| `alertmanager.yml` | Who hears about them |
| `grafana/platform.json` | One page with everything |

`python3 scripts/monitoring/check.py` proves that each alert watches something that
exists and is explained below, and that each service of the stack is probed. CI runs it
with Prometheus' own tools.

## What is measured

Each service exports the same names through `shared/go/vitals`, so a new service needs
no new rule: `cf_observation` with `database`, `family`, `kind` and `state`; `cf_observation_available`,
which is 0 when a database cannot be read; connections, memory and start time. Its own
counts are in its `measures.go`. Requests, queries and events are counted beside them.
No label ever holds a person, an account, an amount or a text.

| Asked for | Where it comes from |
|---|---|
| Services available | `/ready` of each process, twice a minute |
| Databases | Read by the service itself: locks, long transactions, connections, errors, size |
| Money | Payments, refunds, payouts without a certain outcome; differences; callbacks |
| Messages | Attempts, refusals, bounces, waiting time |
| Events | Outbox of each service, and each consumer at the broker |
| Verification | Calls to the provider, stuck cases, waiting reviews, expiry |
| Files | Waiting for the scan, refused, not deleted |
| Sign-in | Refused attempts, codes entered wrongly five times, limits |
| Resources | Containers and the machine |

The database servers and the file store are outside the stack. Their disk, backups and
replication must be watched where they run.

## Switch it on in staging

1. Put into `${SECRETS_DIR}/alertmanager`: `critical-url` and `warnings-url`, one address each
   (a chat or on-call service that takes Alertmanager's webhook).
2. Put a new password into `${SECRETS_DIR}/grafana/admin-password`. Both folders must be readable
   for the containers' users (65534 and 472) and for nobody else.
3. In `.env` of the stack: `OTEL_EXPORTER_OTLP_ENDPOINT=otel-collector:4318` and
   `OTEL_EXPORTER_OTLP_INSECURE=true`. The connection stays inside the stack's network.
4. Start:
   ```bash
   cd infrastructure/docker/staging
   docker compose -f docker-compose.yml -f ../../monitoring/docker-compose.yml up -d
   ```
5. Prove it: stop one worker. After two minutes `ServiceDown` must arrive at `critical-url`.
   Start it again and wait for the message that it is solved.

The pages listen only on the machine itself: Grafana 3000, Prometheus 9090, Alertmanager 9093.
Traces are received and dropped until a trace store is chosen. Limits are first guesses;
review them after two weeks of real use.

## What to do

### Services

#### ServiceDown

Critical after 2m. Open `/ready` of the service: it names the part that fails (database, broker, cache, schema). Read its log. If a release just went out, go back to the version before.

#### ServiceSilent

Critical after 5m. Look at the collector (`otel-collector:13133`) and at `OTEL_EXPORTER_OTLP_ENDPOINT` and `OTEL_EXPORTER_OTLP_INSECURE` of the stack. Until this is solved only the probes watch.

#### ServiceRestarts

Warning. Read the last lines of its log before each start. Usual reasons: a missing setting, a memory limit, a dependency that is down.

#### ServerErrors

Critical after 5m. The dashboard shows which address. Follow one `request_id` through the logs; the trace names the service that failed first.

#### SlowAnswers

Warning after 10m. Compare with the query times and lock waits of its database on the dashboard.

#### DependencyDown

Critical after 2m. Redis: the gateway refuses sign-in when it cannot count attempts. ClamAV: files stay unusable until it is back; nothing is lost.


### Database

#### DatabaseUnreadable

Critical after 3m. Check that the server runs, the password is valid and the disk is not full. Then look for a migration that did not finish.

#### DatabaseUnwatched

Warning after 10m. A worker does not run, or it does not reach the collector. The dashboard shows which database is missing.

#### DatabaseConnectionsLow

Warning after 5m. Find who holds them in `pg_stat_activity`. Lower `DB_MAX_CONNS` of the services or raise the server's limit; a restart of one service only hides it.

#### DatabasePoolExhausted

Warning after 5m. Requests wait. Look for long transactions and lock waits first, then raise `DB_MAX_CONNS`.

#### DatabaseLocks

Warning after 5m. Find the blocking session with `pg_blocking_pids`. End it only when you know what it does.

#### DatabaseLongTransaction

Warning after 5m. It keeps old rows alive and may hold locks. A backup or a migration is expected; anything else is a fault.

#### DatabaseErrors

Warning after 5m. 08 connection, 53 memory, disk or connections used up, 57P server stops, 58 and XX damage or input and output. For the last two, stop writing and check the server.


### Payments

#### PaymentOutcomeUnknown

Critical after 15m. Never send the order again. Payment reads the outcome back from CosmicForge Pay; if it cannot, compare with the merchant page there and decide the case in Admin.

#### PaymentUnanswered

Warning after 5m. See whether CosmicForge Pay answers at all: `payment_provider_requests_total` by outcome.

#### PaymentReconciliationOpen

Critical after 15m. Finance decides each one in Admin. The books are never corrected by hand.

#### PaymentUnmatchedCredit

Warning after 30m. Finance assigns or returns it in Admin.

#### PaymentCallbacksDead

Critical after 5m. Read the error of the entry in Admin, solve its cause, then have it tried again. The payment itself is safe.

#### PaymentCallbacksLate

Warning after 5m. The payment worker does not keep up or fails. See its log.

#### CustomerPaymentStuck

Warning after 15m. A customer paid, or started to pay, and the money has not become the owner's or the company's. The state says why:

- `OWNER_LATE` or `COMPANY_LATE`: the Property Operations worker has not looked for 30 minutes. Check the worker.
- `OWNER_NOT_DIVIDED`: dividing the money among the owners failed eight times. The log line "customer payment not divided yet" names the cause, often a policy or a Payment identity that lapsed.
- `OWNER_MUST_DIVIDE`: a manager's fee is part of the payment, and the owner has not divided it for two days. Ask the owner.
- `COMPANY_NOT_SETTLED`: Payment has not confirmed the settlement for five days. Check the settlement in Payment.

The payments are listed in Admin under "Payments that customers started for owners" and "for companies". The customer never has to pay again.

#### PaymentOpenedPagesUnchecked

Critical after 15m. Payment asks the provider about pages that customers opened, because a notice can get lost. That has stopped. Check the payment worker and its log for OPENED_PAGE_CHECK_FAILURE. In Admin, "Opened payment pages" shows the last error. Nothing is charged twice; a payment is only noticed late.

#### PaymentProviderFailing

Warning after 10m. Check its status and our key. Open payments stay open and are read back later.

#### PaymentMismatch

Critical after 5m. Compare both records in Admin. Payment is right.

#### PaymentWaitingElsewhere

Warning after 10m. If Payment is healthy, the service missed an event or its worker stands still.

#### MoneyOrderWaiting

Warning after 10m. Ask a second member of staff to decide it, or let it lapse.


### Notifications

#### MessagesFailing

Critical after 10m. Sign-in codes travel this way, so people cannot sign in. Look at the attempts by provider and error in Admin.

#### MessageSettingRefused

Critical after 5m. Email: key and domain in Resend. SMS: key and sender ID in Termii. Messages wait and go out after the correction.

#### MessagesGivenUp

Warning after 15m. See the error codes. One destination is a person's typing mistake, many are ours.

#### MessagesLate

Critical after 5m. The worker stands still or the provider slows us down. A sign-in code is dead after that time.

#### MessagesBounced

Warning after 30m. Many bounces harm the sender domain. Look for an import of bad addresses or somebody who enters invented ones.


### Events

#### EventsDead

Critical after 1m. Read `last_error` in Admin, event deliveries. Solve the cause and release them again. Other services lack this change until then.

#### EventsLate

Warning after 5m. Is the broker up and its disk free? Is the worker of the service up?

#### ConsumerBehind

Warning after 10m. Its worker is down, slow, or repeats one event. See its log.

#### ConsumerRepeats

Warning after 15m. It fails on them. After the last attempt they are kept for review.

#### ConsumerFailures

Warning after 5m. They are kept with their reason. Decide each in the review list of the service.

#### BrokerDown

Critical after 2m. Services keep working and keep their events. Start the broker with its volume; never with an empty one.

#### WebhookStopped

Warning after 15m. Tell the company; it repairs its address and asks for a new delivery.

#### ChannelFailures

Warning after 15m. Check the connection of the company. Its calendar may differ from the channel's until then.

#### TaskFailing

Critical after 5m. Deadlines and expiries wait. The worker's log names the task.


### Verification

#### VerificationProviderFailing

Warning after 10m. Cases wait and are read back. If it lasts, set `VERIFICATION_DEFAULT_PROVIDER=manual-review`.

#### VerificationUnresolved

Warning after 30m. The service reads them back by itself and hands them to staff in the end. Look if the number grows.

#### VerificationStuck

Warning after 10m. Is the worker up? Does the provider still owe an answer?

#### VerificationReviewsLate

Warning after 1h. Assign it in Admin, or take it over from the colleague who holds it.

#### VerificationPastExpiry

Critical after 15m. The expiry task or the message to Payment does not get through. Use is refused by date in any case.


### Ownesto IDs and linked accounts

#### AccountReportsLate

Critical after 10m. New accounts have no Ownesto ID and a suspended account may still share with its links. Is verification-service up, and does the worker of the named application run? Its log says "not reported to the registry". It catches up by itself.

#### LinkMessagesLate

Critical after 10m. People are not told that an account was linked. The worker of the recipient's own application sends it: is it up, and is notification-service?

#### LinkMessagesFailing

Warning after 15m. List them in Admin under `ownesto-alerts`, put the cause right (often an email or SMS provider) and send them again with "Send a message about a linked account again".

#### LinkReviewsLate

Warning after 1h. Nothing is shared meanwhile. Look at it in Admin under `ownesto-links` and clear or end it.

#### LinkReportsMany

Warning after 15m. Somebody may be asking strangers to link. Look for the same requester under `ownesto-link-requests` and suspend that account.


### Files

#### FilesWaiting

Warning after 5m. Is ClamAV up and are its signatures loaded? Is the media worker up?

#### FilesScanFailed

Warning after 15m. Usually too large or damaged. If all fail, look at ClamAV's limits.

#### FilesInfected

Warning. They were never available. See in Admin whether one account sends them.

#### FilesNotDeleted

Warning after 1h. The file store refuses it or the worker stands still. Privacy requests depend on it.


### Sign-in

#### SignInRefused

Warning after 10m. Either codes do not arrive (see Notifications) or somebody tries accounts. The gateway shows the addresses.

#### SignInGuessing

Critical after 5m. Somebody is guessing. Each code is dead after five attempts. Block the source at the gateway or the reverse proxy.

#### SignInLimited

Warning after 10m. One source: block it. Many: a client repeats too fast, or the limits are too low.

#### ServiceIdentityRefused

Critical after 5m. A key was changed on one side only, or a clock is wrong. Compare `SERVICE_AUTH_TRUSTED_KEYS`.


### Marketplace customers

#### CustomerCasesOverdue

Warning after 30m. Open the customer cases in administration, oldest first. Answer, or ask the customer for what is missing; the date is a promise to them.

#### UrgentCaseUntaken

Critical after 5m. Somebody reported danger. Take the case now, then see why nobody was on duty.

#### CustomerRecordsStale

Warning after 30m. Marketplace cannot read Property Operations for them. Customers see their last state with the time it was read. Look for refused service identities first, then at `last_error` in `market_record_sync`.

#### ClosureOverdue

Warning after 1h. The Marketplace worker closes accounts after the waiting time. Look at its log. An obligation that began meanwhile holds the closure and is shown to the customer.

#### PartnerNotRead

Warning after 30m. `NOT_READ`: the state of a finance or insurance request could not be read from the partner. Check that the partner is in `MARKET_PARTNER_CONNECTIONS` of the Marketplace and that its host answers. The customer sees when the state was read last. `HOLDER_NOT_TOLD`: a customer took their consent back and Property Operations still shows the old status.

#### RewardUseWaiting

Warning after 1h. Decide the benefit in the staff module under rewards. Refusing returns the points.

### Property reviews and claims

#### PropertyReviewsLate

Warning after 1h. LEGAL_REVIEW holds a publication, PURCHASE a buyer's documents, CLAIM a buyer's property, CASE a doubt. Nothing is approved by waiting; assign a reviewer.

#### PropertyClaimStuck

Warning after 30m. CONFLICT names in `reason_code` what stops the move, for example an open tenancy at the seller. Settle that and decide again; a refused move leaves nothing half done. APPROVED for longer than minutes means the decision was interrupted: decide it again.

#### PropertyNoticesLate

Warning after 10m. The canonical worker of Property Operations sends them. Look at its log and at Notification.


#### PlaceAccessUnresolved

Warning after 15m. `RESET_DUE`: a visit, stay or lease ended and the lock may still accept the old code or key; the owner or the company's operations staff must reset it and record `RESET_DONE`. `DEVICE_FAILED`: a lock lets nobody in; use the manual access and record `DEVICE_WORKS`. `NOT_ENDED`: the Property Operations worker does not end access; look at its log. See the staff view `access-passes`.

#### DealRemedyLate

Warning after 1h. `ASKED`: a customer asked for a remedy (delay, change, unmet condition, cancellation) and the owner or company did not answer in 14 days; the customer can now turn to the platform. `ACCEPTED`: a remedy was agreed and is past its date. Read the staff view `deal-remedies`, remind the holder, and open or follow the customer's case. The platform moves no money for a remedy: a refund runs in Payment and its reference is recorded with `DONE`.

#### BuiltUnitsNotRecorded

A customer finished a building project, holds the place in Property Operations,
and the finished buildings or units are not in the property record. Find the
project in the staff view `customer-projects` (`units_not_recorded` above 0) and
read the API log for "finished buildings were not entered": it names the
purchase and the reason, usually a building or unit code that the owner used
meanwhile. Correct that record, then ask the customer to use "Try again" in the
project (`POST /projects/{id}/units/record`). Never insert units by hand: the
project keeps the number of every unit it creates.

### Resources

#### MemoryNearLimit

Warning after 10m. It will be ended when it reaches the limit. Find what grew; raise the limit only if the use is right.

#### ContainerKilled

Critical. See above. Work in progress is taken up again after the start.

#### GoroutinesGrow

Warning after 30m. A connection or a call never ends. Restart it, keep the log, and look for the cause.

#### DiskFilling

Warning after 15m. Old images and logs first. Never delete the volumes of the broker or the database.

#### DiskFull

Critical after 5m. Databases and the broker stop when nothing is left. Make room now.

#### HostMemoryLow

Warning after 10m. See which container grew.

#### ProcessorBusy

Warning after 30m. See which container uses it. A backup or a report may explain it.
