import {z} from "zod";
import {id} from "./contracts";

const title=z.string().trim().min(1).max(120);
const code=z.string().regex(/^[A-Z][A-Z0-9_]{1,39}$/);
const span=z.number().int().min(1).max(3650);
const short=z.string().trim().min(1).max(80).nullish();
const record={id,property_id:id,version:z.number().int().positive()};
const date=z.iso.date();
const status=z.enum(["ACTIVE","PAUSED","RETIRED"]);
const interval={title,interval_days:span,lead_days:z.number().int().min(0).max(90),priority:z.enum(["LOW","NORMAL","HIGH"])};
export const equipment=z.strictObject({
 unit_id:id.nullish(),name:title,asset_type:code,make:short,model:short,serial_number:short,
 installed_on:date.nullish(),last_serviced_on:date.nullish(),warranty_until:date.nullish(),
 service_interval_days:span.nullish(),status:z.enum(["ACTIVE","RETIRED"]),
});
export const register=equipment.strip().extend({...record,next_service_due:date.nullish()});
export const scheduleInput=z.strictObject({...interval,lead_days:interval.lead_days.min(1),category:code,asset_id:id.optional(),first_due_on:date});
export const scheduleEdit=z.strictObject({...interval,next_due_on:date,status});
export const schedule=scheduleEdit.strip().extend({...record,category:code,asset_id:id.nullish(),last_generated_on:date.nullish()});
export const observation=z.object({...record,unit_id:id.nullish(),kind:z.string(),category:z.string(),summary:z.string(),reported_via:z.string(),
 created_at:z.string(),note:z.string(),status:z.string(),evidence_media_ids:z.array(id).nullish()});
export type Equipment=z.infer<typeof register>;
export type Schedule=z.infer<typeof schedule>;
export type Observation=z.infer<typeof observation>;
