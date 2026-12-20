# Professional Services property source binding

`cmd/api` and `cmd/worker` retain the original Owner and Business URLs and signed audiences unless `PROPERTY_OPERATIONS_SERVICE_URL` is set. The optional value must be one HTTP(S) origin. Both `INDIVIDUAL_OWNER_SERVICE_URL` and `BUSINESS_OPERATIONS_SERVICE_URL` must be absent or equal to that origin, allowing a single trailing slash. Startup rejects conflicting, credential-bearing and path-bearing origins. There is no fallback to another host or authority.

The caller remains `professional-services-service`. The signed target becomes `property-operations-service`. Source IDs, original action keys, verification references, project versions and approval digests are unchanged. Professional Services retains independent inspection, report, tender and certification decisions. The source remains responsible for authorization, grant lifetime, corporate property and budget.

## Signed internal operations

| Call site under `internal/usecases` | Origin and suffix | Scope |
| --- | --- | --- |
| `project_authority.go`, used for tenders, contracts and worker reconciliation | Both `GET /project-authorizations/{id}` | Professional or service actor. Validate the returned grant ID, source and current validity. |
| `project_authority.go` and `project_handover.go` | Both `GET /project-authorizations/{id}/schedule?digest={digest}` | Preserve the original caller context and digest, verify the approved schedule and professional roles. |
| `project_defects.go` | Both `GET /project-authorizations/{id}/defect-authority` | Service-only read after source, contractor or inspector checks. Validate accepted handover and approval references. |
| `practice.go` | Business `POST /partner-records/professional_appointment/{id}/transitions` | Signed organization and designated professional account in the request body. |
| `practice.go` | Business `POST /partner-records/progress_certification/{id}/transitions` | Signed organization, professional, development and credential. |
| `practice.go` | Business `POST /professional-appointments/{id}/findings` | Signed organization, appointed account, finding key, credential and evidence. |
| `practice.go` | Business `GET /data-room-grants/{id}/authorization` | Exact appointment, grant and account, as specified below. |

The personal origin prefix changes from `/internal/v1/owner` to `/internal/v1/property-operations/personal`. The corporate origin prefix changes from `/internal/v1/business-supply` to `/internal/v1/property-operations/business`. A canonical writing client accepts matching source receipts before recording a local result. Unknown results can be retried against the same source with the original idempotency key. Unrelated receipts cannot certify a milestone or attach someone else's evidence.

## Business data-room authorization

Use `GET /internal/v1/property-operations/business/data-room-grants/{id}/authorization`. The path `id` identifies the source grant. The query requires exactly one `account_id` (the Professional account) and one `appointment_id` (the Business appointment ID). Both and the grant ID are canonical UUIDv7 values. Organization authority is signed in `organization_id`. The authenticated Professional service supplies no delegated actor claim.

A synthetic request and successful data envelope follow.

```http
GET /internal/v1/property-operations/business/data-room-grants/01945e73-6920-7021-8992-d5f8ee681001/authorization?account_id=01945e73-6920-7021-8992-d5f8ee681002&appointment_id=01945e73-6920-7021-8992-d5f8ee681003 HTTP/1.1
```

```json
{
  "data": {
    "grant_id": "01945e73-6920-7021-8992-d5f8ee681001",
    "appointment_id": "01945e73-6920-7021-8992-d5f8ee681003",
    "allowed": true,
    "purpose": "Structural survey",
    "expires_at": "2030-01-15T12:00:00Z",
    "download_policy": "VIEW_ONLY",
    "watermark": false
  }
}
```

`allowed` and `watermark` are booleans. `purpose` is the grant's reported purpose or null. `expires_at` is an RFC 3339 instant. `download_policy` is `VIEW_ONLY` or `WATERMARKED_DOWNLOAD`. The public Professional response uses the local appointment ID after checking both source IDs, expiry and cancellation. This read does not issue a download token or alter a room.

The Business origin reads `po_business.data_room_grants`, joining `parent_id` to `professional_appointments.id` and `subject_id` to `data_rooms.id`, matching `organisation_id` and `property_id` throughout. The original source tables are defined in Business migration `00036_property_operations.sql`. An unrelated appointment returns 404 even when the account and property match. Missing or repeated identity parameters return 400. Revoked or inactive grants, a closed room, cancellation, a future start or expiration cannot yield a positive decision. The original Business route and Media caller retain their existing contract.

## Compatibility and proof

The original `professional-services-service-owner-engagements` and `professional-services-service-business-practice` consumers keep their origin producers. Personal appointment updates remain transactional `professional.engagement.updated.v1` events. The optional endpoint changes no incoming sender permissions.

`TestBusinessOriginDatabaseFixture` in the consolidated Business origin checks the stored relation, two same-account appointments, caller and organization mismatch, revocation and duplicate parameters. `TestProfessionalPropertyOperations` in this service exercises a signed loopback receiver. The two fixtures verify opposite sides independently. Full cross-process certification remains a separate step.
