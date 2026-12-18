# Provider discovery through Marketplace

VA09, VA24, VA47 and J11 use Provider's existing canonical taxonomy, publication rules, verified category grants and reviewed profiles. These changes require no additional database migration. Apply the catalogue seed before publishing policies. The existing public Marketplace paths read Provider with a signed service call on every request.

## Search and pagination

| Public path under `/api/v1/marketplace` | Additional filters |
| --- | --- |
| `/catalogue/products` | `category_type_id`, `brand`, `condition`, `mode`, `in_stock=true` |
| `/catalogue/services` | `service_type_id`, `mode`, `available=true` |
| `/catalogue/storefronts` | `role`, `category_type_id` |

All three accept `q`, `category_key`, `collection`, `region`, `cursor` and `limit` from 1 to 50. Pass a returned `next_cursor` on the next request. The default page size is 20 for products and profiles and 25 for services.

- Search uses literal, case-insensitive text in names, taxonomy paths, reviewed aliases and the applicable title, brand or service scope. A category key may identify a department, category, subcategory, leaf or browse cross-link. The type filter accepts a catalogue UUIDv5. A cross-link resolves to its canonical type.
- Collections are exact, case-insensitive labels in the effective Admin policy. Room, property and construction stage groupings are available when that policy supplies them. A collection or alias cannot publish a listing by itself.
- `category_facets` gives the canonical role, category key, label and matching count across all pages after filters. The result and counts come from the same SQL statement. Alternative browse paths do not inflate counts. Pages reflect live eligibility and stock at their time of request.
- In-stock search checks unexpired Vendor-owned inventory after active reservations. Available service search checks an open appointment in the requested region and the verified worker's eligibility through its end time. The ordinary service search also includes quote-only work. A result reserves no stock or appointment.
- A public profile binds a single reviewed listing, version, role, category verification and effective policy. The signed Marketplace client returns typed fields only. Pausing the grant or replacing the approved listing or policy hides the old profile even after the listing returns with a new version. The current version must undergo its own review. The purchase or booking command independently checks authority and availability.

## Verification

Provider's `TestReviewedStorefront` exercises independent moderation, case-insensitive alias and collection filters, canonical cross-link navigation, pagination and stale quote denial. `TestServiceAppointments` verifies that an open appointment disappears from availability search when held. Marketplace's `TestMarketplaceProviderDiscovery` checks signed requests, filter forwarding, typed responses and removal of private fields in rows, variants, profile details and facets. The assertions in `TestVendorArtisanPublicRouteCompatibility` use real Admin approvals for both roles. Verify process execution on the intended revision before recording J11 certification.

The approved taxonomy and current publication data drive these filters. No customer data, stock cost, payment policy, invoice, order snapshot or financial statement is copied into a search index.
