import { z } from "zod";
import { id } from "./contracts";
import { listing } from "./portfolio-contracts";

export const transactionType = z.enum(["RENT_LONG_TERM", "SALE", "SHORT_LET", "COMMERCIAL_LEASE", "LAND_LEASE"]);
export const terms = z.strictObject({
  furnishing: z.enum(["UNFURNISHED", "SEMI_FURNISHED", "FURNISHED"]).optional(),
  min_term_months: z.number().int().min(1).max(600).optional(),
  max_occupants: z.number().int().min(1).max(200).optional(),
  pets_allowed: z.boolean().optional(), smoking_allowed: z.boolean().optional(),
  parking_spaces: z.number().int().min(0).max(1000).optional(),
  title_document_type: z.string().regex(/^[A-Z][A-Z0-9_]{1,39}$/).optional(),
  max_guests: z.number().int().min(1).max(100).optional(),
  min_nights: z.number().int().min(1).max(365).optional(),
  check_in_time: z.iso.time({ precision: -1 }).optional(),
  check_out_time: z.iso.time({ precision: -1 }).optional(),
  house_rules: z.string().max(4000).optional(), instant_book: z.boolean().optional(),
  permitted_use: z.string().max(200).optional(),
  fit_out: z.enum(["SHELL", "SEMI_FINISHED", "FINISHED"]).optional(), fenced: z.boolean().optional(),
  highlights: z.array(z.string()).max(10).optional(),
});
export const listingCopy = z.strictObject({
  title: z.string().trim().min(5).max(160), description: z.string().trim().max(10_000).optional(),
});
export const listingEdit = listingCopy.extend({ details: terms.optional() });
export const listingDraft = listingCopy.extend({ property_id: id, transaction_type: transactionType });
export const listingDetail = listing.extend({
  details: terms.optional(),
  media: z.array(z.object({ media_id: id, position: z.number().int(), is_cover: z.boolean() })).optional(),
  title: z.string(), description: z.string().nullish(),
  pause_source: z.string().nullish(),
  allowed_next_statuses: z.array(z.string()), version: z.number().int().positive(),
});
export const pricePeriod = z.enum(["MONTH", "YEAR", "NIGHT", "TOTAL"]);
export const paymentCycle = z.enum(["MONTHLY", "QUARTERLY", "BIANNUAL", "ANNUAL", "PER_STAY", "ONE_TIME"]);
export const basePrice = z.strictObject({
  currency: z.string().regex(/^[A-Z]{3}$/), base_amount_minor: z.number().int().min(1).max(100_000_000_000_000),
  base_period: pricePeriod, payment_cycle: paymentCycle,
});
export const pricingSchedule = z.object({
  listing_id: id, version: z.number().int().nonnegative(),
  active: basePrice.loose().nullable(),
});
export const listingPreview = z.object({
  publishable: z.boolean(), problems: z.array(z.object({ code: z.string(), message: z.string() })),
  snapshot: z.object({ title: z.string(), description: z.string().nullish() }),
});
export type ListingDetail = z.infer<typeof listingDetail>;
export type ListingPreview = z.infer<typeof listingPreview>;
export type PricingSchedule = z.infer<typeof pricingSchedule>;
