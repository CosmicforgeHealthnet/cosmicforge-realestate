# External activation and credentials

Each open item is one of four kinds; the [requirements register](REQUIREMENTS_REGISTER.md) uses the same names.

| Kind | Meaning | Items |
|---|---|---|
| `CREDENTIALS_PENDING` | Finished and tested here; an account, key or registration is missing | Resend and its sender domain, Termii, CosmicForge Pay sandbox merchant, CF Meet, Firebase, file store |
| `EXTERNAL_CAPABILITY_UNAVAILABLE` | Another project or a partner does not offer it yet, or is not chosen | Live money and [eight abilities of CosmicForge Pay](../../deployment/cosmicforge-pay.md#what-cosmicforge-pay-still-has-to-offer), verification provider, official registers, travel channels, locks, signatures, lenders, insurers, market data, WhatsApp |
| `DEPLOYMENT_PENDING` | Finished here; a server and the permission are missing | Staging, monitoring, malware scanner beside it, production |
| `DEFERRED_SCOPE` | An assignment of its own | CosmicForge AI, Centralized Admin, Customer backend, web and mobile clients |

Everything here waits for an account, a contract or a decision outside this
repository. The code is there and tested against labelled doubles, and for CosmicForge
Pay also against the product's own sandbox code. Keys belong in the secret
store as `${SECRETS_DIR}/<service>.env`, or as a file named by `…_FILE`; never here.

## Needed for the first real users

| What | Contract and sign-in to it | Settings | Permission or approval | Callback and check | When it fails | Tests | Remaining |
|---|---|---|---|---|---|---|---|
| **SMS: Termii** | Messaging API, key in the body, fixed in `internal/channels` | notification: `NOTIFY_SMS_PROVIDER=termii`, `TERMII_BASE_URL`, `TERMII_API_KEY`, `TERMII_SENDER_ID`, `TERMII_ROUTE=dnd` | Sender ID approved, DND route active, balance | none used | Retry with growing pauses; a definite refusal is final | `TestTermii`, `TestTermiiSettings` | Account, key, sender ID. A Twilio adapter exists if this changes |
| **Email: Resend** | HTTPS API with a sending-only key; the sender follows CF Meet and Karryam | notification: `RESEND_API_KEY`, `RESEND_FROM`, `RESEND_WEBHOOK_SECRET`, with `infrastructure/docker/activation/email-resend.yml` ([guide](../../deployment/email-resend.md)) | Verified sender domain with SPF, DKIM and DMARC | `/webhooks/v1/resend/events`, signed; gateway `GATEWAY_WEBHOOK_ROUTES=resend=notification-service` | as above; a bounced address is blocked | `TestResend…`, `TestEmailReceipts` | Account, key and the **name of the Real Estate domain**. Any SMTP provider also works. **Without email or SMS nobody can sign in** |
| **Identity and company checks** | Staff decide with `manual-review`; `sandbox-kyc` is a test adapter that production refuses | verification: `VERIFICATION_PROVIDERS=manual-review` ([guide](../../deployment/verification-provider.md)) | Data agreement with the provider | `/webhooks/v1/<provider>/callbacks`, signed | The case waits for a person | `TestStaffDecideWhileNoProviderIsChosen`, `TestDecisionsSayWhatTheyRestOn`, Verification suites | Nothing for the work of staff. For automatic checks: choose the provider; its adapter is written from its documentation |
| **File store** | S3-compatible | media: `STORAGE_*` | Private bucket, versioning, encryption, browser upload rule (CORS) for the client's address | none | Files unavailable; nothing opens without them | Media suites with an S3-compatible store | Bucket and keys |
| **Malware scanner** | ClamAV in the stack | `CLAMAV_ADDR`; limits are set in the stack | Outgoing access to its signature mirror | none | File stays unusable | `TestClamAVProtocol` | None; check one 500 MB model in staging |
| **Money: CosmicForge Pay** | Checkout, refunds, payouts, settlements, disputes; secret key | payment: `PAYMENT_PROVIDER_CONFIG`, `COSMICFORGE_PAY_BASE_URL`, `COSMICFORGE_PAY_RETURN_URL`, `COSMICFORGE_PAY_TOKEN`, `COSMICFORGE_PAY_WEBHOOK_SECRET` ([guide](../../deployment/cosmicforge-pay.md)) | Merchant there, people there who approve refunds and payouts, category approvals here | `/webhooks/v1/cosmicforge-pay/{account_id}/callbacks`, HMAC-SHA256 with a time; gateway `GATEWAY_WEBHOOK_ROUTES=cosmicforge-pay=payment-service` | "Unknown", read back | `TestCosmicForgePay…`, Payment suites, lifecycle and journey tests | Merchant and secret key in its sandbox. It is **sandbox only**: live money waits for the [capabilities it still has to offer](../../deployment/cosmicforge-pay.md#what-cosmicforge-pay-still-has-to-offer). Here `PAYMENT_LIVE_*_ENABLED=true` stops the start until finance certifies it |

## Useful later

| What | Settings | Remaining |
|---|---|---|
| Money: Paystack, optional | payment: provider `paystack`, `PAYSTACK_BASE_URL`, key named by `credentials_ref`; gateway `paystack=payment-service` | Nothing requires it. Kept for an installation that already has an account; test keys only |
| Push: Firebase | `NOTIFY_PUSH_PROVIDER=fcm`, `FCM_PROJECT_ID`, `FCM_CREDENTIALS_JSON` | Project, service account, app identifiers |
| WhatsApp | `NOTIFY_WHATSAPP_PROVIDER` | Provider not chosen; no adapter. Consent and templates are ready |
| Meetings: CF Meet | `PROPERTY_OPERATIONS_BUSINESS_CFMEET_API_BASE_URL`, `…_CFMEET_API_CREDENTIAL`, `…_CFMEET_ACTING_PRINCIPAL_ID` (company); `PROFESSIONAL_CFMEET_*` (professional) | Credential and the principals of participants from CF Meet's owner |
| Travel channels | Company channel connections; `business-channels` in `GATEWAY_WEBHOOK_ROUTES` | Contract and certification with each channel |
| Door locks | `SMART_ACCESS_SERVICE_URL` | Vendor and its bridge |
| Electronic signature | `ESIGN_SERVICE_URL` | Legal need and provider. The own integrity signature claims no legal equivalence |
| Land registry, licences, planning data | none | Access agreements. Staff enter official evidence with its source |
| Maps, exchange rates, market prices | none active | Licences; amounts stay in the currency of the deal |
| Insurance, financing partners | none active | Partners; requests and decisions are recorded by hand |
| Monitoring | `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_INSECURE`, `infrastructure/monitoring` ([guide](../../deployment/monitoring.md)) | A server, and the address that receives the alerts |

## Future integration, by instruction no blocker

Centralized Admin and CosmicForge AI: [ECOSYSTEM_INTEGRATION.md](ECOSYSTEM_INTEGRATION.md).

## Work that needs an environment

| What | Why it is open |
|---|---|
| Deployment to a staging server | Needs a server, addresses, certificates and an authorization |
| Rehearsal of the import with a copy of real data | Only where the two former property databases hold real data. With made-up data it passes on PostgreSQL 18 in the pipeline; see [DATA_AND_RECOVERY.md](DATA_AND_RECOVERY.md) |
| Opening the promotion workflow for the eleven images | A release decision of the owner; see [DEPLOYMENT_RUNBOOK.md](DEPLOYMENT_RUNBOOK.md), section 6. The production settings are finished and tested |
| Penetration test, load test on the real machines | Before production |
| Legal texts: terms, privacy, recording, escrow and custody | Legal adviser. No bank function is claimed |

## Order that works

1. File store, email, SMS; then sign-in works.
2. Staff accounts, second factors, category rules and financial policies in Admin.
3. CosmicForge Pay sandbox: one payment, one refund, one lost callback.
4. Verification provider.
5. Meetings, push, channels as wanted.
6. Live money last, with its own approval.
