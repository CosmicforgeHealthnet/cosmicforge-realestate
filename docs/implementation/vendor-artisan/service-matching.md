# Finding an available service

Use `GET /api/v1/marketplace/catalogue/services` with `ranked=true` and an approved region for a short list of current options. The result has no paid placements or continuation cursor. Default browsing retains its stable ID cursor. Recheck availability before selecting a service. A result cannot authorize access, a charge or a crew assignment.

## Selection

- Filter by category, service type, skill, property type, region, minimum capacity, verified rating and price range. A paired `starts_after` and `starts_before` limits appointment starts to a window of up to 90 days. The opening bound is inclusive.
- Use `preferred_service_id` for a known listing. A paused or unavailable listing cannot win by preference. Use `exclude_service_id` for an alternative after a decline or timeout. Selecting the replacement requires a fresh request and spending approval. The previous request supplies no authority for a second dispatch.
- The service prioritizes eligible preferences, exact skill labels, verified ratings and review counts, estimated distance, capacity and finally listing ID. Active requests consume emergency capacity in the ranking. The booking calendar separately checks overlaps and transfer time. Capacity and licence checks remain mandatory at the point of commitment.

## Area limits

A Provider may add a centre and radius to an emergency availability revision. Submit both fields together on `PUT /api/v1/vendor-artisan/artisan/emergency/availability`. The radius can be 1 through 500 km. Both `lat_e1` and `lon_e1` are integer tenths of a degree. For example, 65 and 34 denote a coarse point at 6.5 degrees north and 3.4 degrees east. Avoid precise property coordinates.

Use the same two coarse fields on the search request. Include them in `urgent.area` on a service request if the listing requires coverage verification. The system compares the approximate great-circle distance between the two grid points with the declared radius and checks the region independently. It checks the current dispatch revision again at submission, quotation and acceptance. The public listing can show the approximate distance rounded up to kilometres. It omits the dispatch centre.

Straight-line distance is a screening estimate. It cannot provide road travel time, make an incident safe or replace public emergency services. An ETA is shown only when the provider supplies an estimate. No map provider or AI service is required.

## Verification

`TestUrgentRepairs` checks mismatched incidents, stale windows, out-of-area requests, nearby visibility, excluded listings, time bounds, cap checks, a stopped dispatch and one follow-up under concurrent retries. `TestMarketplaceProviderDiscovery` checks signed forwarding, rejection of duplicate filters and removal of private fields.
