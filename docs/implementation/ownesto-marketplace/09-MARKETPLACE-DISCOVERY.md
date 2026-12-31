# Discovery

Seven journeys: rent, buy, short let, hotels and resorts, commercial, land, new developments.
`GET /properties/categories` gives the property types, filters and orders of each; the keys
never change.

- Search works without an account: words, place, map area, radius, price, total due before the
  start, features, nights for stays. A filter that does not fit the journey is refused, not
  ignored. Amounts need a currency and are never compared across currencies.
- `GET /properties/{id}` reads the source again. `/cost` separates what is due, refundable,
  recurring and *not stated*. `/price-history`, `/similar`, `/area` and `/passport` follow.
- A place leaves the search when its owner pauses it, its proof ends, the platform holds the
  property or the source no longer offers it.
- Saved places, saved searches with alerts, comparisons of up to six places with notes and
  links that end, recommendations by named rules (`why_shown`), and a switch that turns
  personalisation off and forgets the views.
- Area facts need a source and a date; without them the answer is `UNKNOWN`. Distances are
  straight lines with an estimate that says so.
- Pictures of an offer belong to its owner or company and were scanned; Marketplace may read them
  once the offer goes out.
- `facets=true` adds counts, `view=compact` and small pictures save data.

Orders: `relevance` (words, otherwise the freshest and most complete statement), `newest`,
`confirmed`, `price`, `price_desc`, `total`, `price_per_sqm`, `distance`, `verification`,
`rating`. Payment never changes the order.
