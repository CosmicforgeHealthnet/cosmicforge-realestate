# Future goods purchases

Provider migration 154 and Marketplace migration 16 link a customer's demand schedule to individual checkouts. Apply both migrations before routing schedule traffic. Keep schedules, terms and checkout references when reverting application binaries.

## Request and approval

Marketplace accepts `POST /goods-schedules` from the purchaser. Use an idempotency key and supply `model`, `starts_at`, `occurrences`, `interval_days` and `line`. The line specifies a published `product_id`, `product_version`, `variant_id` and an exact `quantity` string in the published `unit`. The requested start is at most a year away.

- `PREORDER` requires a published preorder mode and respects the product lead time.
- `BACKORDER` requires an actual shortage, RFQ availability, `REQUEST_QUOTE` and the stated lead time. A product that denies backorders is ineligible.
- `RECURRING` uses a ready-stock product with two to 52 occurrences on fixed UTC intervals. The first and last starts can be at most 365 days apart.
- A single request uses one occurrence and zero interval days.

Read the purchaser list at `GET /goods-schedules`. The owning seller sees demand through `GET /vendor/goods-schedules?workspace_id=…`. A detailed read adds `/{id}` to either list path. The seller's view omits customer identity and checkout identifiers.

The owner sends `POST /vendor/goods-schedules/{id}/offer` with `line`, `goods_ceiling_minor` and `expires_at`. An alternative must be from the same seller, in the same category, for the same unit and quantity. The buyer receives the original line and the proposed one, an explicit substitution indicator, timing and an exact terms digest. The ceiling applies to merchandise before coupons, fees and taxes. The fresh quote and acceptance screens still disclose actual prices and charges.

The buyer sends `POST /goods-schedules/{id}/actions` with `action` set to `ACCEPT` and `terms_digest` from that read. A changed product or rejected offer cannot silently substitute a paid line. Use `CANCEL` with the current digest to stop future occurrences. Before the first offer omit the digest. Request a new schedule to change terms.

## Individual releases

Each occurrence has a 24-hour checkout window. During it the buyer requests `RELEASE` with the digest and one-based `occurrence`. Provider issues a stable checkout identifier. Marketplace uses this to create one draft for the approved item, even if a timeout calls the operation twice. The original slot and draft remain linked across subsequent cancellation. Schedule acceptance does not reserve stock, authorize recurring deductions or generate platform earnings.

Use the ordinary quote, hold, delivery, confirmation and payment commands for the draft. The quote must expire within the release window. Provider verifies the buyer, SKU, product version, unit, quantity and subtotal ceiling. A shortage stops the quote. Holds require available stock and active seller verification. Payment still needs its own fresh authorization and allocation. An expired or rejected checkout does not silently open another occurrence. A paid order retains its original line, cancellation, delivery, warranty and return obligations.

`TestFutureGoodsSchedules` covers lead time, backorder eligibility, a proposed substitute, a declined early release, timing, seller scope, duplicate releases, line integrity and an actual stock hold and cancellation. `TestGoodsScheduleCheckout` checks Marketplace ownership, signed Provider calls and a single draft checkout for the substituted item.
