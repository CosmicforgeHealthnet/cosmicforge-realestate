# Personal Professional report evidence

The personal appointment source remains Individual Owner inside Property Operations. Professional accepts a `REPORT` only from the appointed account while work is in progress. It checks the current credential, the signed-report declaration and the metadata of each distinct file through Media. The declaration records the surveyor’s statement. The verification checks the submitting professional and the original evidence.

The report must be a document. Finding attachments can be documents or images. Every file must belong to the same Professional account, carry `PRIVATE` or `DOMAIN_RESTRICTED` access, and be `READY` with a `CLEAN` scan. A professional profile identifier can name the appointment, but only its corresponding account can own the upload.

## Source verification

New `professional.engagement.updated.v1` reports carry `report_proof_version` equal to `1`. The Owner worker uses its retained service identity to request `GET /internal/v1/professionals/owner-engagements/{id}/updates/{update_id}/evidence`. The caller supplies the event aggregate and update identifiers. Professional selects the original appointment, uploader, report and findings from the immutable update and rechecks every attachment at Media. The uncached response is limited to identifiers, the update digest and restricted file metadata.

Owner binds the digest and the ordered distinct file list to the exact event. Its existing appointment authorization and versioned acceptance flow remain in force. Missing configuration, unknown proof versions, missing files, switched identities and stale checks deny the report. Unmarked historical events use the original Owner-to-Media checks. Private uploads stay within their existing access policy.

## Configuration before rollout

- The [Property Operations API example](../../../infrastructure/docker/service-env/property-operations-api.env.example) and [worker example](../../../infrastructure/docker/service-env/property-operations-worker.env.example) both provide `PROPERTY_OPERATIONS_OWNER_PROFESSIONAL_SERVICES_SERVICE_URL`. The [origin loader](../../../services/property-operations-service/internal/app/origins.go) strips the Owner prefix. The Owner service signs its request for `professional-services-service`.
- Professional requires `MEDIA_SERVICE_URL` pointing to the authenticated Media API. The [staging Compose definition](../../../infrastructure/docker/staging/docker-compose.yml) supplies this for the API and worker. The [standalone example](../../../infrastructure/docker/service-env/professional-services-service.env.example) uses the same internal Media host. Without it, the shared [runtime](../../../shared/go/domainkit/runtime.go) creates no Media client, and [metadata validation](../../../shared/go/domainkit/media.go) returns an unavailable error.
- Verify trust for `individual-owner-service` at Professional and `professional-services-service` at Media. Confirm the receiving worker understands proof version 1 before enabling the new producer. A legacy worker cannot validate these private uploads through direct Media access.

## Local checks

- [TestOwnerReportEvidenceScope](../../../services/professional-services-service/tests/integration/owner_report_test.go) uses real signed requests and PostgreSQL with an isolated Media double. It checks profile aliases, class, visibility, caller and attachment mismatches, updated scan results and cancellation.
- [TestOwnerReportEvidenceTrust](../../../services/property-operations-service/origins/owner/internal/usecases/owner_report_test.go) exercises the signed Owner client, altered metadata and findings, unavailable readback and historical evidence validation.
- [TestPMJ11LandFitOutProfessionalRealProcess](../../../tests/e2e/pm_land_professional_journey_test.go) includes `personal_survey_report_and_owner_acceptance` in consolidated mode. It checks the private upload through the real Media scan worker, report submission, the finding and its preservation through source approval. Direct Owner-service metadata reads and download requests must stay denied. The fee remains off-platform.

The full consolidated process subtest passed in 0.64 seconds without a fixture Media grant. The full command SHA-256 is `9ce362f78dfc10ef682a8df1ccaeeac34787993dee261ca234773d00c305943b`. The focused Professional package SHA-256 is `282f6b0a66a24a36a65b4a57e00b6eb10697720b2c57ad67d925d2ef000155dd`. The Owner trust subtest log SHA-256 is `0f0ac38b96fc53f23716f83bdc07af9bedac11ece7fb8d3ab6dd28237275907f`.

The full Professional module passed 12 top-level tests across two test-bearing packages with zero failures or skips. Raw JSONL SHA-256 `05fdb1ddcda230cd591605d6a3d6330066eb920562b66e119fb51aeaca4b1266`.
