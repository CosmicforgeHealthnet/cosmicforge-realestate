# Staging readiness

The [commit-specific report](final-backend-certification.md) determines whether CI has passed. These checks cover source configuration and disposable tests. No host rollout, live activation or production promotion is authorized.

The [replacement build](checkpoint-cff365a.json) verified the updated image and all 46 process tests. The [original V5.0 review](legacy-v5.md) now links every feature to named checks. Recheck all results and digests for the exact release commit. The manual promotion gate requires the strict report and operator approvals.

## Candidate checks

Use the [staging operator guide](../vendor-artisan-staging.md) to validate Compose and collect evidence. Compare all eleven [migration histories](../vendor-artisan-inventory.json), then use the [recovery procedure](migration-and-rollback.md). A candidate needs the [five push workflows](../../../.github/workflows), matching manifest header, exactly twelve digests, the journey report and operator review of outstanding delivery and financial exceptions.

| Boundary | Configuration and verification |
| --- | --- |
| Provider | [Provider template](../../../infrastructure/docker/service-env/vendor-artisan-service.env.example) supplies DATABASE_URL_FILE, SERVICE_AUTH_KEY_ID, SERVICE_AUTH_PRIVATE_KEY_FILE, SERVICE_AUTH_TRUSTED_KEYS_FILE, USER_TOKEN_KEY_ID, USER_TOKEN_PRIVATE_KEY_FILE, VENDOR_ARTISAN_OTP_KEY_FILE and NATS_URL_FILE. Supply references only. Verify API and worker use the same OTP material. Review ARTISAN_LEGACY_SELF_REGISTRATION before changing new account entry. |
| Gateway | [Gateway template](../../../infrastructure/docker/service-env/api-gateway.env.example) and [Compose](../../../infrastructure/docker/staging/docker-compose.yml) route both upstream aliases to artisan-api. Check the trusted issuer, public signing key, audience and session binding. Reject spoofed actor headers and public requests to internal endpoints. |
| Workers | Inspect [broker ACLs](../../../infrastructure/docker/staging/broker.conf) against [consumer names](api-event-worker-inventory.md). Check each consumer's pending acknowledgements, dead events and oldest retry. Correlate by event ID. A successful publish alone cannot prove application. |
| Readiness | The gateway is the only public ingress. Validate each private API and worker, both route prefixes, issuer rotation, cancellation, refund readback and replay. Verify that migrations and the catalogue task completed before starting the Provider. Disabled channels cannot deliver interactive OTPs. |

## Activation register

Every row below remains **EXTERNAL_PENDING**. The second column names the authority responsible for the decision. A test double exercises a contract only. The acceptance check in the last column requires separate approval before execution.

| Capability | Owner and missing input | Internal evidence and failure behavior | Activation check |
| --- | --- | --- | --- |
| Paystack or other approved rails | Payment and Finance need merchant, licence, custody and settlement approval | [Payment tests](../../../services/payment-service/tests) and [mixed checkout](../combined.md) use controlled responses. Indeterminate charges retain their reference until readback. | Reconcile a sandbox collection, reversal, partial refund and payout to signed statements before live approval. |
| KYB and registry | Verification needs authorized business registry access and consent | [Role tests](../../../tests/e2e/vendor_role_grants_test.go) cover duplicate company data and adverse evidence. Missing approval leaves a pending application. | Rehearse a match, mismatch, expiry and appeal with approved identities. |
| Insurance, permits and licences | Risk, Compliance and Verification need binding rules and issuers | [Coverage](../insurance-governance.md) uses internal decisions. A missing required proof blocks the affected scope. | Validate current coverage, exclusions, claim and revocation. |
| CF Meet | Communications needs approved service identity, endpoint and participant mapping | [Field access](../field-access.md) uses a signed adapter. No mapping grants no room access. Failed revocations require retry. | Confirm mapped participants, removed staff, expired grants and outage handling. |
| Karryam, maps and routing | Logistics needs a carrier contract, fee rules and address handling approval | [Transport](../transport.md) exercises the carrier boundary. Unavailable booking cannot be recorded as delivered. | Confirm quote, retry with one reference, tracking, failed delivery, proof and cancellation. |
| Email, SMS, push and WhatsApp | Notification needs sender identities, consent, credentials and templates | [Notices](../provider-notifications.md) use capture and delivery checks. Disabled channels cannot assert successful delivery. | Verify approved destinations, opt-out, duplicate suppression and bounce handling. |
| AI, e-signatures and physical access devices | Product and Security need a defined adapter, consent and device or signature verification policy | No live authorization. Manual review, versioned consent and assignment checks remain authoritative. There is no certified external adapter for these optional capabilities. | Approve the exact integration, verify audit history and failure denial, and rehearse revocation. |
| Taxes, commissions and commercial plans | Finance, Legal and Admin need approved rates and effective dates | [Policy controls](financial-policies.md) use versioned test terms. Unsupported conversion and unapproved fees are refused. | Reconcile an independently approved example, effective-date change and refund. |
| Staging host and production | Release owner needs separate authorization per environment | [Offline check](../../../scripts/ci/check-provider-staging.py) validates templates. A missing gate keeps certification open. | Review digest, restore evidence and smoke results at each separately approved step. |

The historical PM S15-04, J08 and J10 deferrals do not cover the current internal J10 Payment and Vendor refund checks. Keep live PM rent activation separate.
