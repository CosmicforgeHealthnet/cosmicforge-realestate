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
