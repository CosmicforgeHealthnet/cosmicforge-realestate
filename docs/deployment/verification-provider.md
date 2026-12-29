# Verification: what works now and what a provider adds

The Verification Service is the only authority for verification results. It keeps
the cases, evidence references, decisions, history and expiry. Other services ask it
and act on its events.

## Works without a provider

| Part | State |
|---|---|
| All eight types: identity, business, property authority, professional credential, operating capacity, insurance, provider category, account recovery | Staff decide each case with `VERIFICATION_PROVIDERS=manual-review` |
| Evidence | Checked with the Media Service: owner, purpose, scan finished, checksum |
| Administrator workflow | Queue, take a case, take it over with a reason, decide with a reason code; one administrator per case, every step in the audit trail |
| Official record looked up by hand | `source_consulted`: name, reference, day. Stays a document review |
| Expiry, renewal, withdrawal of financial confirmations | Automatic |
| Adapter interface | Idempotent submission, reading back after a lost answer, signed callbacks, duplicates ignored, transfer to staff after a failure |

Results never mix up the kinds of decision; the table is in the
[service's README](../../services/verification-service/README.md#what-a-decision-rests-on).

## Depends on the choice of a provider

Nothing below can be written before there is a provider, because its addresses, fields
and signatures come from its own documentation. No such call exists here.

1. **Choose** the provider for each type and country. One provider need not serve all types.
2. **Sign** the agreement on personal data: purpose, storage place, deletion, sub-processors.
3. **Write the adapter** in `services/verification-service/internal/integrations/providers`:
   - `Submit` with `ClientReference` as the provider's own key against duplicates
   - `ReadStatus` by that reference, or by the provider's reference if it offers no other
   - `VerifyCallback` with its signature method, `FetchResult` if its callback carries no result
   - `Supports` with only the types that it really checks
   - `Basis`: `AUTHORITATIVE_SOURCE` only for a type where it reads the official register itself, otherwise `PROVIDER_CHECK`
   - its answers mapped to verified, rejected, inconclusive, pending
4. **Settings**: address, key, callback secret in `internal/config`; name in
   `VERIFICATION_PROVIDERS`, order by `VERIFICATION_DEFAULT_PROVIDER`; its host in the outgoing rules.
5. **Callback**: `GATEWAY_WEBHOOK_ROUTES=<name>=verification-service`, address
   `/webhooks/v1/<name>/callbacks`.
6. **Consent text** for the person whose data goes there, approved by the legal adviser.
7. **Prove it** in the provider's sandbox: accepted, refused, unclear, late callback, repeated callback, forged callback, no answer.

Adding the adapter changes no table, no contract of another service and no client.

## Official registers

There is no connection to a company register, land register, professional register or
licensing authority. Each needs its own access agreement. Until then staff look the record
up themselves and note it as described above.
