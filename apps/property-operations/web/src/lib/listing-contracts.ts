import { z } from "zod";
import { id } from "./contracts";
import { listing } from "./portfolio-contracts";

export const transactionType = z.enum(["RENT_LONG_TERM", "SALE", "SHORT_LET", "COMMERCIAL_LEASE", "LAND_LEASE"]);
export const listingCopy = z.strictObject({
  title: z.string().trim().min(5).max(160), description: z.string().trim().max(10_000).optional(),
});
export const listingDraft = listingCopy.extend({ property_id: id, transaction_type: transactionType });
export const listingDetail = listing.extend({
  title: z.string(), description: z.string().nullish(),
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
