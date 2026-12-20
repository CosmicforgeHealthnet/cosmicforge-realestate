# Marketplace personal shortlets

These four [Marketplace API routes](../../../contracts/public/openapi/marketplace.yaml) use the base path `/api/v1/marketplace/personal/shortlets`. Sign in with an active Marketplace `CUSTOMER` account. Send the bearer token through Gateway and a distinct `Idempotency-Key` for each new POST command. The source is always `OWNER`. Requests specifying `source=BUSINESS` are rejected.

| Operation | Request | Result |
| --- | --- | --- |
| `POST /quote` | `{"listing_id":"<UUIDv7>","check_in":"2031-02-01","check_out":"2031-02-03","guests":2}` | `201` with `quote_id`, dates, party size, `expected_price` and `expires_at` |
| `POST /bookings` | `{"quote_id":"<UUIDv7>"}` | `201` with the Owner booking `id`, terms, `payment_collection`, `status` and `version` |
| `GET /bookings/{id}` | No body | `200` with the guest’s current Owner receipt |
| `POST /bookings/{id}/cancel` | `{}` | `200` with `CANCELLED` and `cancelled_by` set to `GUEST` on successful cancellation |

The ten-minute quote covers each occupied night up to checkout. It holds no inventory. The guest accepts the quoted dates, party size and complete upfront amount by submitting the quote ID. Owner rechecks availability, any stay limits and the exact `pricing_version_id`, `currency` and `total_minor` before booking. A changed price, expiry or unavailable date requires a fresh quote. The authenticated guest’s account supplies the primary guest reference and display name. Marketplace sends no verification claim.

Retry an uncertain result with the same key and unchanged body. Each quote uses one stable source reference, even if a different outer key arrives concurrently. A completed key replays the original response. Use GET for current state. A new key for an already booked quote returns `409`. A different guest cannot use the quote or read or cancel the booking.

Owner determines whether a booking awaits approval, awaits payment or is confirmed. A `PLATFORM` booking in `PENDING_PAYMENT` is unpaid. Marketplace cannot initiate collections, confirm funding or authorize refunds through these routes. Owner and Payment retain those decisions. An `OFF_PLATFORM` confirmation follows Owner policy.

Enable the [signed Property Operations binding](../../../services/marketplace-service/internal/customer/property_operations.go) through `PROPERTY_OPERATIONS_SERVICE_URL`. The four routes return `503` if the canonical binding is absent. This prevents a legacy Owner connection from bypassing the price check. See the [focused signed-source tests](../../../services/marketplace-service/tests/integration/personal_stays_test.go) and [process compatibility record](process-compatibility-rehearsal.md).
