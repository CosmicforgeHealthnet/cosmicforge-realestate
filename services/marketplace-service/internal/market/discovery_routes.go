package market

import "slices"

// Routes are all operations of this package.
func (s *Service) Routes() []Route {
	return append(append(s.discoveryRoutes(), s.customerRoutes()...), append(append(s.acquisitionRoutes(), s.projectRoutes()...), append(append(s.stayRoutes(), s.statementRoutes()...), slices.Concat(s.relationRoutes(), s.partnerRoutes(), s.entryRoutes(), s.settingRoutes(), s.rewardRoutes(), s.dealRoutes(), s.occupancyRoutes())...)...)...)
}

func (s *Service) discoveryRoutes() []Route {
	const find, lists, side, area = "Property search", "Saved places", "Comparisons", "Areas"
	filters := []option{everyone, q("journey", "RENT, BUY, SHORT_LET, HOTELS_AND_RESORTS, COMMERCIAL, LAND or NEW_DEVELOPMENTS"), q("q", "Words of the title, area or company; the last word may be incomplete"),
		q("sort", "relevance, newest, confirmed, price, price_desc, total, price_per_sqm, distance, verification or rating"), q("facets", "true adds counts per filter value"), q("view", "compact leaves out what a slow connection does not need"),
		q("country", "Two letters"), q("state", "State or region"), q("city", "City"), q("area", "Neighbourhood"), q("bounds", "west,south,east,north in degrees"), q("near", "latitude,longitude"), q("radius_km", "Distance from near"),
		q("currency", "Three letters; required with every amount"), q("price_min", "Minor units"), q("price_max", "Minor units"), q("total_max", "All that is due before the start, in minor units"), q("check_in", "First night of a stay"), q("check_out", "Day of departure")}
	return []Route{
		route("GET", "/properties/search", find, "Find places that can be rented, leased, bought or booked. A filter that does not fit the journey is refused; GET /properties/categories lists the filters of each journey", nil, typeOf[SearchResult](), s.search, append(filters, page...)...),
		route("GET", "/properties/categories", find, "The journeys, their property types, filters and orders", nil, typeOf[CategoryList](), s.categories, everyone),
		route("GET", "/properties/{id}", find, "One place, read again at its source. A place that is no longer offered is not found", nil, typeOf[PropertyPage](), s.property, everyone),
		route("GET", "/properties/{id}/cost", find, "Every charge of a place: what is due, refundable, recurring and not stated", nil, typeOf[CostPage](), s.cost, everyone),
		route("GET", "/properties/{id}/similar", find, "Places like this one", nil, typeOf[SimilarPlaces](), s.similar, everyone),
		route("GET", "/properties/{id}/price-history", find, "The prices that were public, newest first", nil, typeOf[PriceHistory](), s.priceHistory, everyone),
		route("GET", "/properties/{id}/area", area, "The surroundings of a place, with sources, and straight-line distances to up to five points", nil, typeOf[AreaPage](), s.area, everyone, q("to", "latitude,longitude; may be repeated")),
		route("GET", "/properties/{id}/passport", find, "The verified public records of the property. A record is no guarantee of title", nil, typeOf[anything](), s.propertyPassport, everyone),
		route("POST", "/properties/{id}/media/{media_id}/link", find, "A short-lived link to a picture or plan of a live place. A small copy saves data; other files than pictures stay ORIGINAL", nil, typeOf[FileLink](), s.media, everyone, keyless, q("size", "THUMBNAIL (320 pixels), SMALL (960) or LARGE (2048); without it the original")),
		route("GET", "/areas/indicators", area, "Sourced facts and asking prices of an area. An indicator without a source says UNKNOWN", nil, typeOf[AreaPage](), s.areaIndicators, everyone, q("country", "Two letters, default NG"), q("state", "State or region"), q("city", "City"), q("area", "Neighbourhood")),
		route("POST", "/property-comparisons/shared", side, "Open a comparison that somebody shared", typeOf[TokenInput](), typeOf[ComparisonPage](), s.sharedComparison, everyone, keyless),

		route("GET", "/properties/recommended", find, "Places that fit my preferences and recent views, by fixed rules that are named", nil, typeOf[Recommended](), s.recommended),
		route("GET", "/properties/recent", lists, "The places I looked at and my last searches", nil, typeOf[Recent](), s.recent),
		route("DELETE", "/properties/recent", lists, "Forget what I looked at", nil, typeOf[anything](), s.forgetRecent),
		route("GET", "/property-preferences", lists, "What I look for and whether it may be used for suggestions", nil, typeOf[Preferences](), s.preferences),
		route("PUT", "/property-preferences", lists, "Change what I look for. Switching personalisation off also forgets my recent views", typeOf[Preferences](), typeOf[Preferences](), s.setPreferences),
		route("GET", "/saved-properties", lists, "The places I keep, as they are offered now", nil, typeOf[List[SavedPlace]](), s.savedProperties),
		route("PUT", "/saved-properties/{id}", lists, "Keep a place, with a note and the alerts I want", typeOf[SaveInput](), typeOf[anything](), s.saveProperty),
		route("DELETE", "/saved-properties/{id}", lists, "Stop keeping a place", nil, typeOf[anything](), s.unsaveProperty),
		route("GET", "/saved-searches", lists, "The searches I keep", nil, typeOf[List[SavedSearch]](), s.savedSearches),
		route("POST", "/saved-searches", lists, "Keep a search and choose its alerts", typeOf[SearchInput](), typeOf[SavedSearch](), s.saveSearch, created),
		route("PATCH", "/saved-searches/{id}", lists, "Change a saved search. No alerts means that it stays silent", typeOf[SearchInput](), typeOf[SavedSearch](), s.changeSearch),
		route("DELETE", "/saved-searches/{id}", lists, "Delete a saved search", nil, typeOf[anything](), s.deleteSearch),
		route("GET", "/alerts", lists, "What changed for me: places, viewings, applications, payments and deadlines", nil, typeOf[AlertPage](), s.alerts, append(page, q("unread", "true for unread alerts only"))...),
		route("POST", "/alerts/read", lists, "Mark alerts as read", typeOf[ReadInput](), typeOf[anything](), s.readAlerts),
		route("GET", "/property-comparisons", side, "My comparisons", nil, typeOf[List[Comparison]](), s.comparisons),
		route("POST", "/property-comparisons", side, "Compare one to six places", typeOf[ComparisonInput](), typeOf[Comparison](), s.createComparison, created),
		route("GET", "/property-comparisons/{id}", side, "The places side by side on one basis, with what is not stated", nil, typeOf[ComparisonPage](), s.comparison),
		route("PATCH", "/property-comparisons/{id}", side, "Change the title or the places", typeOf[ComparisonInput](), typeOf[Comparison](), s.changeComparison),
		route("DELETE", "/property-comparisons/{id}", side, "Delete a comparison with its notes and links", nil, typeOf[anything](), s.deleteComparison),
		route("POST", "/property-comparisons/{id}/notes", side, "Add a note", typeOf[NoteInput](), typeOf[Note](), s.addNote, created),
		route("POST", "/property-comparisons/{id}/shares", side, "Make a link that ends and can be withdrawn", typeOf[ShareInput](), typeOf[NewShare](), s.shareComparison, created),
		route("DELETE", "/property-comparisons/{id}/shares/{share_id}", side, "Withdraw a link", nil, typeOf[anything](), s.revokeShare),
		route("POST", "/property-comparisons/shared/notes", side, "Add a note to a comparison that somebody shared with me", typeOf[SharedNoteInput](), typeOf[Note](), s.addSharedNote, created),

		route("GET", "/marketplace/area-indicators", area, "The recorded facts, withdrawn ones too", nil, typeOf[Page[anything]](), s.listIndicators, internal, q("city", "City")),
		route("POST", "/marketplace/area-indicators", area, "Record a sourced fact about an area", typeOf[IndicatorInput](), typeOf[anything](), s.recordIndicator, internal, created),
		route("POST", "/marketplace/area-indicators/{id}/withdraw", area, "Withdraw a fact", typeOf[ReasonInput](), typeOf[anything](), s.withdrawIndicator, internal),
	}
}
