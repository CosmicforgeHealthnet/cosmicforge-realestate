import {z} from "zod";
import {id} from "./contracts";

export const leadStages = z.enum(["NEW","ACKNOWLEDGED","QUALIFIED","VIEWING","APPLICATION","OFFER","BOOKING","CLOSED_WON","CLOSED_LOST"]);
export const leadPriority = z.enum(["LOW","NORMAL","HIGH"]);
export const qualificationReasons = z.enum(["BUDGET_MISMATCH","DATES_MISMATCH","OCCUPANCY_LIMIT","PETS_NOT_ALLOWED","UNRESPONSIVE","NOT_INTERESTED","LISTING_UNAVAILABLE","DUPLICATE"]);
const timestamp = z.iso.datetime({offset:true});
const facts = {
  intended_move_in:z.iso.date(),occupants:z.number().int().min(1).max(100),
  term_months:z.number().int().min(1).max(600),budget_within_range:z.boolean(),has_pets:z.boolean(),
};
export const inquiry = z.object({
  id,property_id:id,listing_id:id,customer_ref_id:id,customer_display_name:z.string(),channel:z.string(),
  status:leadStages,priority:leadPriority,allowed_next_statuses:z.array(leadStages),version:z.number().int().positive(),
  created_at:timestamp,updated_at:timestamp,acknowledged_at:timestamp.nullish(),follow_up_at:timestamp.nullish(),
  conversation_ref:z.string().nullish(),close_reason:z.string().nullish(),
  intended_move_in:facts.intended_move_in.nullish(),occupants:facts.occupants.nullish(),
  term_months:facts.term_months.nullish(),budget_within_range:facts.budget_within_range.nullish(),has_pets:facts.has_pets.nullish(),
  activities:z.array(z.object({id,activity_type:z.string(),note:z.string().nullish(),occurred_at:timestamp})).optional(),
});
export const qualify = z.strictObject(facts).partial().extend({outcome:z.literal("QUALIFIED")})
 .or(z.strictObject({outcome:z.literal("CLOSED_LOST"),reason_code:qualificationReasons}));
export const note = z.strictObject({priority:leadPriority,follow_up_at:timestamp.optional(),note:z.string().trim().min(1).max(2000).optional()});
export const close = z.strictObject({outcome:z.enum(["CLOSED_WON","CLOSED_LOST"]),reason_code:z.string().regex(/^[A-Z][A-Z0-9_]{1,63}$/)});
export type Inquiry=z.infer<typeof inquiry>;
