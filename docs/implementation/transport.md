# Delivery and collection

Provider migrations 73 and 74 add delivery requests, transport jobs and history. A signed Marketplace buyer selects a paid shipment with a valid window, the intended delivery method, region and an opaque destination reference. The vendor supplies weight in grams, dimensions in millimetres, vehicle, handling and an explicit restriction declaration. Restricted freight is refused. The vendor bears the fee. The buyer's locked order price remains unchanged.

Vendor dispatch requires a booked job against a current quote, an unchanged fee and a safe shipment. Delivery requires a unique proof reference. Failed and cancelled jobs retain history. Provider records each transition with a version and an outbox event. A carrier delivery alone has no authority over stock, payment, custody or acceptance. The buyer still needs the original confirmation procedure and can report a shortage or damage.

## Carrier boundary

The injected CarrierPort supports QUOTE, BOOK, STATUS and CANCEL using stable operation keys. The local adapter tests authenticate the returned status with HMAC over the serialized response. Job ID, terms digest, increasing remote version, immutable fee and external references must agree before the update commits. A leased worker can retry after outages. Stale, conflicting or unauthenticated responses cannot advance the job. Cancellation requests can race a genuine dispatch or delivery.

The regular worker has no carrier port. No Karryam credentials, protocol agreement or live traffic are assumed. A request can wait for an adapter or be cancelled before booking. Never represent a queued request as a carrier confirmation. Address resolution, live tracking and ETA, carrier settlement and post-window delivery exceptions remain unverified.

## Evidence

TestMultiSellerCommitments exercises vendor proof and buyer inspection, an unavailable carrier, a bad signature, a stale reply, booking and delivery with a controlled carrier. TestProviderUpgradePreservesLegacyArtisanIdentity exercises additive migrations on an existing account. Preserve operational rows during binary rollback. Schema rollback of migration 73 refuses to remove buyer authorizations.
