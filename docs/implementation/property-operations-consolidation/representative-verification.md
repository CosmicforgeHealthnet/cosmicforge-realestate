# Verified representative changes

The retained Business API uses the existing Verification service and the company's existing `REPRESENTATIVE_CHANGE` policy. A verification decision alone grants no appointment or role. No Admin review, additional reviewer role or new credentials participate.

## Direct company handover

1. An active staff successor with organisation read scope and recent MFA uploads their own private Business identity file. Submit its `media_id` and an Idempotency-Key to [the successor endpoint](../../../contracts/schemas/property-operations-representative-verification.schema.json). The original signed Business caller supplies the actor and organisation. The caller cannot nominate another applicant.
2. Business confirms the current company KYB with Verification and requests an `IDENTITY` check with a Business `USER` subject, the exact company and the exact KYB generation. Verification checks the signed applicant, original actor, company, domain and private document ownership on attachment and submission. A retry in another company cannot replay that evidence. The response exposes only the case ID and status. An undecided case cannot authorize a change.
3. The current primary representative obtains the organisation version from `GET /api/v1/business/organisation` and uses the ordinary company approval operation with `account_id`, `verification_id`, `version` and `reason`. The current representative submits those exact values with `approval_id` to `POST /api/v1/business/organisation/representative`. The existing independent approval mechanism checks the requester, scope, operation digest, deadline and non-consumption.
4. Business reads both decisions again through the authenticated Verification client. A different domain, generic staff identity, unrelated company, replaced KYB, unverified status, missing expiry or expired decision fails closed. Under the company lock the service rechecks MFA and staff authority, locks the active successor account, membership, role and KYB link, consumes the approval and records the representative, organisation and authorization version changes, audit, event and notice in one transaction. Explicit role grants stay unchanged.

The independent Annex D apply path lacks equivalent direct appointment approval binding. Its separate representative-authority adapter stays unavailable. The standalone Business contract and original registered routes remain unchanged.

## Local verification

The following checks ran with one Go worker, a 350 MiB runtime memory budget, mandatory integration and isolated, randomly named PG18 databases. The Business suite uses the retained authenticated HTTP harness and an in-process Verification double. The Verification suite uses signed caller requests with a disposable media adapter. Neither run used a live identity provider.

| Module and selector | Observed result | Local JSONL SHA-256 |
|---|---|---|
| `services/property-operations-service` · `go test -count=1 -json -timeout=180s -run '^(TestBusinessRepresentativeHandover\|TestBusinessVoluntaryCompanyReview\|TestBusinessRegisteredRoutesMatchOpenAPIAndOfficialPostman)$' ./origins/business/tests/integration` | Three passed in 19.070s. Handover took 6.34s. | `919f8008d201243b08e020a541d52ee468790cae97977607fa8baf044711e2e6` |
| `services/verification-service` · `go test -count=1 -json -timeout=180s -run '^(TestBusinessRepresentativeEvidenceScope\|TestCompanyEvidenceScopeAndReplay\|TestBusinessPropertyEvidenceKeepsOriginalAuthority)$' ./tests/integration` | Three passed in 3.192s plus both nested company cases. | `de4bae95e36ebe4765f56d5c91c4a14972e771aaa421bd9bcbf09589124c5918` |

The consolidated Windows process test `TestBusinessRepresentativeHandoverRealProcess` passed in 27.12s on a local working copy based on `2cc51d16`. The process fixture ran on a disposable PG18 cluster. It used the real gateway, retained Business, Media, Verification and Notification binaries with local capture and synthetic provider adapters. The test registered three distinct actors, verified the company, submitted the prospective successor's private identity document, checked the signed result against the account, company and KYB generation, and used the existing company approval. It rejected a missing approval, a changed reason, a nonrepresentative caller and a second appointment. Only one authorised representative change advanced the company version. The non-race package took 253.717s including service builds. The local raw log SHA-256 was `0769bdf42f79e34a6d722855fffb48842f042ae9a0aa238792688c39b6f01701`.

Use an isolated, disposable PostgreSQL cluster with no existing `property_operations_db` or `business_operations_db`. The process fixture recreates fixed-name databases. In `tests/e2e`, set `CF_TEST_POSTGRES_URL` to that fixture admin URL, `CF_REQUIRE_INTEGRATION=1`, `CF_E2E_NO_RACE=1`, `CF_E2E_PROPERTY_OPERATIONS=1`, `GOWORK=off`, `CGO_ENABLED=1`, `GOMAXPROCS=1`, `GOMEMLIMIT=350MiB` and `GOFLAGS=-p=1`. Run `go test -count=1 -timeout 35m -v -run '^TestBusinessRepresentativeHandoverRealProcess$'`.

The exact source adaptation check `python -X utf8 services/property-operations-service/origins/business/verify_port.py` passed. Final certification still requires the matching hosted tests and artifact on the reviewed staging commit.

The complete Verification module passed 37 top-level tests on disposable PostgreSQL, with no failures or test skips. Raw JSONL SHA-256 `209b438a28295af9574869262b092fbe823384a3be4d600e10008976a1008829`.
