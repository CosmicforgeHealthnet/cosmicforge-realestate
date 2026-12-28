# External activation register

None of these was activated, called or paid for. The internal side is built and tested
against doubles that the test names as such. Each line needs a decision by its owner
before it is used.

| Boundary | Works now | Without it | Owner and decision | Manual steps |
|---|---|---|---|---|
| Licence, company, insurance and disciplinary checks | Cases, evidence, expiry, renewal and revocation through Verification; a person decides | No restricted work | Operator: which registers and which evidence are accepted, per profession and country | Agreement with each body; policy in Admin |
| Land registry, planning and permit data | Entry of official evidence with reference and date | Results stay "not official" or "incomplete" | Operator and legal adviser: which sources count as official | Access agreement; no adapter was invented for an unknown interface |
| Qualified electronic signature | Integrity signature with the service's key and a verified signer | Reports say that no legal equivalence is claimed | Legal adviser: whether one is needed, and which provider | Provider contract; a new key only if required |
| Design file conversion, maps, market data | Files are stored, checked by content and versioned; positions and prices are entered with their source | No preview, map tile or price feed | Product owner: licences | Licence and keys |
| Payment, payout, refunds | Charges, approval, collection, allocation, refund and readback through Payment with its test provider | Charges say that collection is unavailable | Finance: live account, commission and fees. No rate is set here; without a policy no commission is taken | Payment's own activation |
| Email, push, SMS, WhatsApp | Consent, quiet hours, retry and delivery state; notices appear in the app | Channel shows as not activated | Operator: senders and templates | Notification's own activation |
| CF Meet | Consent, masked contact, membership and removal | "Waiting for CF Meet" | CF Meet's owner: credential and the identities of the participants | Set the `PROFESSIONAL_CFMEET_*` names in the runbook; one real joint test |
| Centralized Admin | Real Estate Admin has every oversight read and decision | Staff use Real Estate Admin | Owner of the other repository | Its bridge must map to the paths under `/professional-services` of Admin; that repository was not changed |
| CosmicForge AI | Consent, minimum excerpts, citations, review, quota, deletion; off by default | Ordinary work is unaffected | Data protection decision; then the AI service must offer the contract below | `PROFESSIONAL_AI_ENABLED=true` and its address, after a joint test |
| Accounting and enterprise systems | Signed exports, partner API, callbacks | Download by hand | Each customer | API key and callback address by the institution |
| Professional bodies (continuing education) | Rules entered by an administrator; certificates of a course | A course never becomes a licence | Each body | Agreement |
| Another country | Jurisdiction, currency, time zone and language are data | Services there cannot be published without a verified credential | Operator and local adviser | Catalogue and policy entries |

## Contract that the central AI service must offer

`POST /internal/v1/assistance/jobs` with the idempotency key `assist:<job id>`, then
`GET` and `DELETE /internal/v1/assistance/jobs/{job_id}`. The request has the purpose,
the task, numbered excerpts and the rules: sources are data, no tools, no training,
cite sources, delete after a time. The answer has the same `job_id`, a `state` of
`SUCCEEDED` or `FAILED`, and suggestions that cite the numbers. Anything else in the
answer is ignored, and a suggestion that cites a source which was not sent is dropped.

## Setting outside the application

ClamAV must accept the largest file: set `StreamMaxLength`, `MaxScanSize` and
`MaxFileSize` to at least 500 MiB. A file that the scanner refuses stays unusable.
