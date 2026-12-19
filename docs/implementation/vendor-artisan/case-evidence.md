# Case evidence in Media

The media service remains the storage authority. No case command accepts a URL or copies a stored file. The legacy Owner job sharing path remains available.

## Time-limited reads

When replacing an access policy, a managing caller can add `case_id` and `expires_at` to a grant. Supply both fields together on ready, restricted evidence. Existing grants without these fields retain their existing meaning. The access policy operation replaces the grant list, so callers must include all intended continuing grants.

The grantee requests a download with the exact purpose `CASE:<case UUID>`. A case grant cannot authorize a different purpose. Media enforces the expiry at request time, including during a worker outage. A signed URL receives the shorter of the standard lifetime and the remaining grant lifetime, with a second allowed for signing. A grant with too little time left is denied.

Replacing the policy invalidates removed grants for new downloads immediately. A URL issued before removal can remain usable until its signed expiry. Access to these URLs must stay restricted. The purge worker records expirations in batches of at most 100. Never persist URLs, signatures or object keys in source receipts or notifications.

## Preservation

Use `POST /internal/v1/media/{media_id}/case-holds` with the case ID and `PLACE` or `RELEASE`. Include the idempotency key and a signed service identity with management authority. The response echoes the exact media ID, case ID and action. The service that placed a hold can release that case only. A second case independently blocks deletion. Releasing a hold does not shorten class retention or grant access to evidence.

## Product recalls

A safety report immediately blocks sales in Provider. Its transaction records the exact referenced photos, safety documents and certifications owned by that workspace for the reported product revision. A leased worker separately requests preservation from Media and verifies each response before acknowledging it. An unavailable or inconsistent response leaves the request open for retry. An independent clearance triggers release. A confirmed recall keeps its evidence on hold. Inspect `vendor_recall_evidence` for pending placement or release and investigate unresolved retries before allowing destructive cleanup.

A confirmed customer notice uses the original event ID even after relay history is purged. Only Marketplace can read the confirmation. It contains the product, version, recall and event identifiers and the decision state. It excludes case text, actor details, evidence references and Admin metadata.

## Visit and inspection downloads

For each successful visit link, match the receipt ID in Media's purpose to the row in `artisan_visit_downloads`. The booking, file index, evidence version, actor, caller and grant identify the authorized read. A project completion also binds the report digest. The access scopes distinguish the buyer, triage staff, the managed buyer, the project source and an independent inspector. Check current authority before issuing another link. A prior receipt cannot authorize a download.

Inspection documents for listing moderation require an assigned, open review. The reviewer must request the exact referenced certificate. Provider checks the assignment and revision again after the Media response. Only the time-limited response contains the URL. Keep that response out of logs, ticket exports and support messages.

A successful link records authorization to read. It does not prove that the recipient downloaded a file. The Media object, checksum, expiration and hold remain authoritative.
