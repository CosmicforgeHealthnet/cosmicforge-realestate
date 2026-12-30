import {z} from "zod";
import {id} from "./contracts";

export const cancellations=z.enum(["OWNER_UNAVAILABLE","PROPERTY_UNAVAILABLE","SAFETY_CONCERN","CUSTOMER_REQUEST","DUPLICATE","OTHER"]);
export const visitModes=z.enum(["PHYSICAL","VIRTUAL_LIVE","OPEN_HOUSE"]);
const iso=z.iso.datetime({offset:true});
const times={starts_at:iso,ends_at:iso};
const slotFields={...times,mode:visitModes,capacity:z.number().int().min(1).max(200)};
export const slotInput=z.strictObject({...slotFields,notes:z.string().trim().max(1000).optional()})
  .refine(slot=>{
    const duration=Date.parse(slot.ends_at)-Date.parse(slot.starts_at);
    return duration>0 && duration<=8*3600000;
  });
export const viewingSlot=z.object({...slotFields,id,listing_id:id,status:z.enum(["OPEN","CANCELLED"]),host_type:z.string(),
  booked:z.number().int().nonnegative(),notes:z.string().nullish()});
export type ViewingSlot=z.infer<typeof viewingSlot>;

export const visitStages=z.enum(["REQUESTED","CONFIRMED","CHECKED_IN","COMPLETED","RESCHEDULED","CANCELLED","NO_SHOW"]);
export const visitHosts=z.enum(["OWNER","REPRESENTATIVE","MANAGER"]);
export const viewing=z.object({...times,id,property_id:id,listing_id:id,slot_id:id.nullish(),inquiry_id:id.nullish(),
  customer_ref_id:id,customer_display_name:z.string(),mode:visitModes,status:visitStages,proposed_starts_at:iso.nullish(),proposed_ends_at:iso.nullish(),
  host_type:visitHosts,host_ref_id:id.nullish(),occupied:z.boolean(),occupant_consent_recorded:z.boolean(),access_code_issued:z.boolean(),
  video_session:z.string(),owner_notes:z.string().nullish(),cancel_reason:z.string().nullish(),
  attendance:z.array(z.object({party:z.string(),outcome:z.string(),rating:z.number().nullish(),feedback:z.string().nullish(),safety_flag:z.boolean(),occurred_at:iso})),
  allowed_next_statuses:z.array(visitStages),version:z.number().positive().int()});
export type Viewing=z.infer<typeof viewing>;
export const visitInputs={
  approve:z.strictObject({}),
  reschedule:z.union([z.strictObject({slot_id:id}),z.strictObject(times).refine(v=>{
    const duration=Date.parse(v.ends_at)-Date.parse(v.starts_at);
    return duration>0&&duration<=4*3600000;
  })]),
  cancel:z.strictObject({reason_code:cancellations}),
  representative:z.strictObject({host_type:visitHosts,host_ref_id:id.optional()}).refine(v=>(v.host_type==="OWNER")===!v.host_ref_id),
  "occupant-consent":z.strictObject({consent_ref:z.string().trim().min(1).max(128)}),
  "check-in":z.strictObject({access_code:z.string().regex(/^[0-9]{6}$/).optional()}),
  outcome:z.strictObject({outcome:z.enum(["COMPLETED","NO_SHOW"]),rating:z.number().int().min(1).max(5).optional(),
    feedback:z.string().trim().max(2000).optional(),safety_flag:z.boolean()}),
  notes:z.strictObject({owner_notes:z.string().max(2000)}),
};
export type ViewingAction=keyof typeof visitInputs;
