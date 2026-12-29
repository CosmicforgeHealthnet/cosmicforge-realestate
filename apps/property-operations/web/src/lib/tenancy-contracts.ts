import { z } from "zod";
import { id } from "./contracts";

export const tenancyStatus = z.enum([
  "PENDING_MOVE_IN", "ACTIVE", "RENEWAL_PENDING", "TERMINATION_PENDING", "MOVE_OUT_PENDING", "ENDED",
]);
const money = z.number().int();
const currency = z.string().regex(/^[A-Z]{3}$/);
export const tenancy = z.object({
  id, property_id: id, agreement_id: id,
  tenant_display_name: z.string(), status: z.string(),
  start_date: z.iso.date(), end_date: z.iso.date().nullish(),
  rent_minor: money, recurring_fees_minor: money, currency, frequency: z.string(),
  outstanding: z.object({ outstanding_minor: money, open_obligations: z.number().int() }).nullish(),
});
export const obligation = z.object({
  id, tenancy_id: id, kind: z.string(), status: z.string(),
  due_date: z.iso.date(), amount_minor: money, paid_minor: money, refunded_minor: money, currency,
});
export type Tenancy = z.infer<typeof tenancy>;
export type Obligation = z.infer<typeof obligation>;
