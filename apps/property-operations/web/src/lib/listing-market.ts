import { z } from "zod";
import { id } from "./contracts";
import { basePrice } from "./listing-contracts";

export const ownerStates = z.enum(["AVAILABLE","TEMP_UNAVAILABLE","OFF_MARKET","OCCUPIED","SOLD"]);
export const availability = z.object({
  status: z.string(), version: z.number().int().positive(),
  available_from: z.iso.date().nullish(), available_until: z.iso.date().nullish(),
  last_confirmed_at: z.string().nullish(), next_confirmation_due: z.string().nullish(),
  allowed_next_statuses: z.array(z.string()), note: z.string().nullish(),
});
export const availabilityChange = z.strictObject({
  status: ownerStates, available_from: z.iso.date().optional(), available_until: z.iso.date().optional(),
  note: z.string().max(500).optional(),
}).refine(v => !v.available_from || !v.available_until || v.available_from <= v.available_until);

const revision = z.object({ version_no: z.number().int().positive(), created_at: z.string() });
export const publications = z.object({ items: z.array(revision.extend({
  reason: z.string(), snapshot: z.object({ title: z.string(), description: z.string().nullish() }),
})) });
export const prices = z.object({ items: z.array(z.object({ ...basePrice.shape,
  ...revision.shape, active: z.boolean(), accepted: z.boolean(), deposit_amount_minor: z.number().int(),
})) });
export const scenario = z.strictObject({
  term_months: z.number().int().min(1).max(600).optional(),
  check_in: z.iso.datetime().optional(), check_out: z.iso.datetime().optional(),
}).refine(v => v.check_in || v.check_out ? !!v.check_in && !!v.check_out && v.check_out > v.check_in && !v.term_months : true);
const amount = z.number().int();
const line = z.object({ label: z.string(), timing: z.string(), amount_minor: amount, refundable: z.boolean(), payable_to: z.string() });
export const estimate = z.object({ listing_id: id, pricing_version_id: id, cost: z.object({
  currency: z.string().regex(/^[A-Z]{3}$/), upfront_total_minor: amount, recurring_per_cycle_minor: amount,
  refundable_total_minor: amount, term_total_minor: amount, cycle: z.string(), cycle_count: amount,
  lines: z.array(line), optional_lines: z.array(line).nullish(), assumptions: z.array(z.string()).nullish(),
}) });
export type Availability = z.infer<typeof availability>;
export type Estimate = z.infer<typeof estimate>;
export type Publications = z.infer<typeof publications>;
export type Prices = z.infer<typeof prices>;
