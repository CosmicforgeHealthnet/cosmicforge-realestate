# Cross-service matrix

Every call carries a signed service token with one audience, the acting person, a
request id and a trace id. Commands carry a stable idempotency key. A client tries at
most twice; after ten silent calls the connection rests for ten seconds and callers
get 503. No service reads another's database, and no unknown answer is turned into a
state.

## Calls this service makes

| Service | Paths | Timeout | Key and readback | Refusals that are tested |
|---|---|---|---|---|
| Verification | `/internal/v1/verifications`, `/internal/v1/financial-attestations` | 8 s | Subject and submission; the case is read back and must match case, type, subject, reference and version | Wrong subject, wrong case, expired, rejected, silent |
| Media and Document | `/internal/v1/media/…` | 8 s | Media id and checksum; read again before every signature and download | Wrong owner, not scanned, changed bytes, legal hold |
| Payment | `/internal/v1/locked-quotes`, payment intents, allocations and refunds through `shared/go/domainkit/professionalpay` | 15 s | Charge id; the receipt is read back until final | Wrong payer, wrong beneficiary, repeated webhook, unknown outcome |
| Notification | `/internal/v1/notifications` | 8 s | One key per notice; delivery state is read back | Other caller, address of another domain, muted, quiet hours |
| Vendor and Artisan | `/internal/v1/vendor-artisan/project-supply/…`, `/artisan/work-packages/requests` | 25 s | Contract, revision and grant digest | Other contract, stale revision, replay |
| Property Operations | `/internal/v1/property-operations/…`, retained `/internal/v1/business-supply/…` and `/internal/v1/owner/…` | 8 s | Grant and version; authority is read again before a decision | Other property, ended grant, stale version |
| Marketplace | customer standing of an institution's staff | 8 s | Read at use | Unknown or closed customer |
| CF Meet | conversation create, member add, member remove | 8 s | Conversation and member; repeated until confirmed | No consent, ended matter, foreign member |
| CosmicForge AI | `/internal/v1/assistance/jobs` | 15 s | Job id; deleted after its retention | No consent, ended access, invented citation, wrong job |

## Calls this service answers

| Caller | Operations | What the caller proves | Counterpart code and test |
|---|---|---|---|
| Property Operations, Owner issuer | Client side of professional work; passport components | The person's capability on the property, and that the sale or project belongs to it | `origins/owner/internal/usecases/professional_client.go`; `TestOwnerWorksWithProfessionals`, `TestPS25PublicationProofAndPassportAccess` |
| Property Operations, one canonical sign-in | Both of the lines around this one, under `/api/v1/property-operations/personal/…` and `/business/…` | The selected workspace, a live origin session of exactly that person or membership, and every named property, appointment, project and sale; then the origin's own rules | `internal/app/professional_work.go`, `internal/authority/work_scope.go`; `TestPSJ11CanonicalSignInAndProfessionalWork`, `TestProfessionalUnifiedIdentityRealProcess` |
| Property Operations, Business issuer | The same, for a company | Membership, permission, property scope, company approval of a charge | `origins/business/internal/http/professional_client.go`; `TestCompanyWorksWithProfessionals`, `TestPS25CompanyPublicationProof` |
| Property Manager | Client side under one mandate | A current mandate with the permission; a payment also needs the owner's authority | `internal/providers/professional_client.go`; `TestManagerWorksWithProfessionalsUnderMandate` |
| Marketplace | Discovery and the customer's side; shared passports | The signed-in customer; never an owner's role or a project | `internal/customer/professionals.go`, `passports.go`; `TestCustomersReachProfessionals`, `TestCustomersReadPassports` |
| Admin | Oversight and decisions | A named administrator with the permission | `internal/usecases/professional_services.go`; `TestProfessionalServicesOversight` |
| Verification | Restrictions | Service identity | `TestPS17ReputationComplaintsAndRestriction` |
| Payment | Refund requests on a charge | Service identity and case | `TestPS16FinancialLifecycleAndIsolation` |

The lists of callers are in the contract (`callers` on each internal operation), and
`TestPSSECActorAndServiceBoundary` tries wrong callers, audiences and actors.

## Events

| Direction | Subject | Consumer | Handling |
|---|---|---|---|
| in | Business appointments and development progress | `professional-services-service-business-practice` | Deduplicated by event id; unchanged from the original |
| in | `owner.professional_appointment.updated.v1` | `professional-services-service-owner-engagements` | An older version that arrives later changes nothing |
| out | `professional.report.changed.v1`, `professional.passport.component_changed.v1` and others | Property Operations `property-operations-service--professional-passport` | Marks the property for a fresh read; the read decides, not the event |
| out | `professional.engagement.updated.v1`, `professional.qualification.updated.v1`, supply events | the original consumers | Schemas unchanged |

An event is written in the transaction that changes the state and is sent by the
worker. Events carry ids and states only. After repeated refusals it stops as dead;
an administrator retries it with a reason, and the retry has the same event id.

## Where a field is decided

| Fact | Owner | Kept here |
|---|---|---|
| Property, sale, project, appointment by the source | Property Operations | Id, origin and version |
| Mandate of a manager | Property Manager | Domain and mandate id of the party |
| Customer account, listing | Marketplace | Domain and person id |
| Money, beneficiary, settlement | Payment | Charge, its last confirmed state and references |
| Licence, firm and identity outcome | Verification | Case id, outcome, expiry |
| Files | Media and Document | Media id, checksum, provenance |
| Stock, crew, rental, delivery | Vendor and Artisan | Contract and outcome references |
| Accounts, credentials, mandates, reports, cases, reviews | This service | Everything |
