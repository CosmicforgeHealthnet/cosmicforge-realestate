# Vendor & Artisan compatibility decision

Vendor and Artisan use one provider runtime, one account authority, and one service-owned database. The approved target component is `vendor-artisan-service`. The additive migration starts from the existing Artisan component at staging commit `ca288446a4edaacb7d19b73d7130635f25cc4bb2`.

| Surface | Compatibility contract |
| --- | --- |
| Gateway | `/api/v1/vendor-artisan` and `/api/v1/artisan` use one upstream. `GATEWAY_UPSTREAM_VENDOR_ARTISAN_SERVICE_URL` and `GATEWAY_UPSTREAM_ARTISAN_SERVICE_URL` must match when both are set. Both prefixes share the auth-sensitive rate limit and the same idempotency fingerprints. |
| Identity | `artisan-service` remains the user token issuer, service JWT audience, and legacy service-token identity. `artisan` remains the trusted actor domain. The gateway signs the Provider session ID and the provider checks it against its local session. |
| Data | The provider remains the exclusive owner of `artisan_db`. Version 4 account, session, work, quote, evidence, and warranty identifiers remain in place. Existing records without proof of a legal entity enter review. |
| Events | Existing `artisan.*` event types, producer identity, Owner maintenance stream and Business subscriptions remain compatible. The additive identity migration creates no events. |
| Public directory | Marketplace reads a signed public-safe provider view with stable profile IDs. Business, Owner, and PM keep their existing signed directory contract. |
| Payment | Core remains the only financial authority. The provider reads an assigned Owner job's signed receipt and observed refund facts. It has no Provider-side wallet journal. |

## Migration and rollback

Deploy the gateway support for signed session IDs before the Provider API that consumes them. Upgrade `artisan_db` with the current migration binary and deploy the API and worker together. Use the same signed Notification endpoint and OTP key on both processes. Switch off legacy password registration when the email flow is configured for new sign-ups.

Use the existing service and database identities for rollback of the binaries. The populated-database test exercises schema rollback to version 4 before the new schema holds live onboarding and legal records. Later migrations refuse a schema downgrade that would erase confirmed email access, recorded onboarding, or legal evidence. Keep the additive schema during a binary rollback once those records exist.

## Cutover evidence

The legacy and canonical routes, signed session revocation, populated identity upgrade, retry parity, and retained work history have local coverage. J39 requires restore and replay evidence for the entire target, applicable service and broker ACL checks, independent image builds, and downstream acceptance. The repository and image rename follows that gate. Update `go.work`, Go imports, CI module paths, Docker build context, and deployment metadata together at that point. Keep domain names, service audiences and producer contracts during the documented compatibility window.
