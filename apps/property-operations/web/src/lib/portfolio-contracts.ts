import { z } from "zod";
import { id } from "./contracts";

const count = z.number().int().nonnegative();
const counts = z.record(z.string(), count);
const money = z.record(z.string().regex(/^[A-Z]{3}$/), z.number().int());
export const dashboardWidget = z.enum(["PORTFOLIO", "ACTION_ITEMS", "CALENDAR", "RENT", "SHORTLET", "MAINTENANCE", "LEADS", "INSIGHTS"]);
export const dashboardPrefs = z.object({
  widgets: z.array(dashboardWidget).max(20),
  default_property_id: id.nullish(),
});
export type DashboardPrefs = z.infer<typeof dashboardPrefs>;
export type DashboardWidget = z.infer<typeof dashboardWidget>;

export const personalDashboard = z.object({
  properties: count,
  active_tenancies: count,
  listings_by_status: counts,
  action_items: counts,
  portfolio: z.object({
    properties_by_status: counts, identity_verification: z.string(), property_verification: counts,
    pipeline: counts, operations: counts,
  }),
  preferences: dashboardPrefs,
  shortlet_revenue_30d: money,
  rent_collected_30d: money,
  obligations_due_next_30d: money,
  arrears: money,
  deposits_held: money,
  money_basis: z.string(),
  upcoming: z.array(z.object({ date: z.string(), kind: z.string(), title: z.string(), ref_id: id })),
});

export const businessDashboard = z.object({
  property_id: id,
  date_from: z.iso.date(),
  date_to: z.iso.date(),
  available_room_nights: count.nullable(),
  sold_room_nights: count.nullable(),
  occupancy_bps: count.nullable(),
  cancellation_rate_bps: count.nullable(),
  no_show_rate_bps: count.nullable(),
});

export const personalProperty = z.object({
  id, status: z.string(), title: z.string(), category: z.string(), property_type: z.string(), version: count,
});
export const unitKind = z.enum(["BUILDING", "BLOCK", "FLOOR", "UNIT", "ROOM", "SHOP", "OFFICE", "WAREHOUSE", "OTHER"]);
export const propertyDetail = personalProperty.extend({
  bedrooms: count.nullish(), bathrooms: count.nullish(), floor_area_sqm: count.nullish(), year_built: count.nullish(),
  timezone: z.string(),
  description: z.string().nullish(),
  address: z.object({
    line1: z.string().optional(), city: z.string().optional(), state_region: z.string().optional(),
  }).nullish(),
});
export const category = z.enum(["RESIDENTIAL", "COMMERCIAL", "LAND", "MIXED_USE"]);
export const propertyStatus = z.enum(["DRAFT", "ACTIVE", "RESTRICTED", "TRANSFER_PENDING", "ARCHIVED"]);
export const listingStatus = z.enum([
  "DRAFT", "READY_FOR_REVIEW", "PUBLISHED", "PAUSED", "WITHDRAWN", "ARCHIVED",
]);
export const propertyDraft = z.strictObject({
  category,
  property_type: z.string().trim().regex(/^[A-Z][A-Z0-9_]{1,39}$/),
  title: z.string().trim().min(3).max(160),
  address: z.strictObject({
    line1: z.string().trim().min(1).max(200),
    city: z.string().trim().min(1).max(100),
    state_region: z.string().trim().min(1).max(100),
    country_code: z.string().regex(/^[A-Z]{2}$/),
  }),
});
export const listing = z.object({
  id, status: z.string(), property_id: id, title: z.string().optional(),
  purpose: z.string().optional(), transaction_type: z.string().optional(),
});
export const offsetPage = z.object({ items: z.array(z.unknown()), next_cursor: z.string().nullable() });
export type PersonalDashboard = z.infer<typeof personalDashboard>;
export type BusinessDashboard = z.infer<typeof businessDashboard>;
export type PersonalProperty = z.infer<typeof personalProperty>;
export type PropertyDetail = z.infer<typeof propertyDetail>;
export type PropertyDraft = z.infer<typeof propertyDraft>;
export type Listing = z.infer<typeof listing>;
