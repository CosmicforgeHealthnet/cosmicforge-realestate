import {z} from "zod";
import {id} from "./contracts";
import {maintenancePriorities,maintenanceRecord} from "./operations-contracts";

const value=z.number().int().positive();
const text=z.string().trim().min(1);
const currency=z.string().regex(/^[A-Z]{3}$/);
const files=z.array(id).min(1).max(10);
const note=text.max(1000).optional();
export const responsibility=z.enum(["OWNER","SHARED","WARRANTY","TENANT","INSURER","PENDING_REVIEW"]);
export const jobEvents=z.enum(["ATTENDED","PROGRESS","INVOICE","COMPLETION_SUBMITTED","WITHDRAWN"]);
const decision=z.enum(["APPROVE","REJECT"]);
const amount={amount_minor:value,currency};
export const repair=maintenanceRecord.extend({
 version:value,warranty_of_request_id:id.nullish(),currency,budget_minor:value.nullish(),sourcing:text.nullish(),asset_id:id.nullish(),
 responsibility_note:z.string().nullish(),cfmeet_context_id:z.string().nullish(),cancel_reason:text.nullish(),
 quotes:z.array(z.object({id,...amount,source:text,provider_display_name:z.string(),scope:text,warranty_days:z.number().int(),status:text,valid_until:text.nullish()})).nullish(),
 approvals:z.array(z.object({decision:text,approved_via:text,created_at:text,note:z.string().nullish()})).nullish(),
 job:z.object({id,...amount,quote_id:id,status:text,provider_ref:id.nullish(),invoiced_minor:value.nullish(),paid_minor:z.number().int().nonnegative(),
 payment_collection:text,payment_status:text.nullish(),rework_count:z.number().int(),events:z.array(z.object({event_type:text,note:z.string().nullish(),occurred_at:text,amount_minor:value.nullish(),evidence_media_ids:z.array(id).nullish()})).nullish()}).nullish(),
 warranty:z.object({starts_on:text,ends_on:text,status:text,claim_request_id:id.nullish()}).nullish()
});
export const variation=z.object({id,request_id:id,job_id:id,...amount,version:value,status:text,reason:text,proposed_via:text});
export const allocation=z.object({request_id:id,quote_id:id,request_version:value,state:text,owner_minor:value,resident_minor:value,owner_fronts_minor:value,currency,digest:text.length(64),expires_at:text});
export const serviceHistory=z.object({request_id:id,job_id:id,asset_id:id,name:text,model:text.optional(),warranty_state:text.optional(),workmanship_until:text.optional(),manufacturer_warranty_until:text.optional(),history:z.array(z.object({recorded_at:text,report:z.object({fault:text,service:text,checklist:text,recommendation:text.optional()})})).nullish()});
export const repairDrafts={
 triage:z.strictObject({priority:maintenancePriorities,responsibility,responsibility_note:note,insurance_claim_id:id.optional(),budget_minor:value.optional(),cfmeet_context_id:text.max(128).optional()}),
 "request-quotes":z.strictObject({sourcing:z.enum(["SELF_SOURCED","PLATFORM"])}),
 quotes:z.strictObject({provider_display_name:text.max(120),scope:text.max(4000),amount_minor:value,warranty_days:z.number().int().min(0).max(3650),valid_until:z.iso.datetime().optional(),evidence_media_ids:files}),
 approve:z.union([z.strictObject({decision:z.literal("REJECT"),note}),z.strictObject({decision:z.literal("APPROVE"),quote_id:id,payment_collection:z.literal("OFF_PLATFORM"),exceed_budget:z.boolean(),owner_fronts_total:z.boolean(),share_digest:text.length(64).optional(),note})]),
 "job-events":z.strictObject({event_type:jobEvents,note:text.max(2000).optional(),amount_minor:value.optional(),evidence_media_ids:files.optional()}),
 completion:z.strictObject({decision:z.enum(["ACCEPT","REWORK","DISPUTE"]),note:text.max(2000).optional(),evidence_media_ids:files.optional()}),
 "offline-payment":z.strictObject({amount_minor:value,evidence_media_ids:files}),
 "warranty-claim":z.strictObject({description:text.max(4000),evidence_media_ids:files}),
 cancel:z.strictObject({reason_code:z.string().regex(/^[A-Z][A-Z0-9_]{1,63}$/)}),
 "cost-share":z.strictObject({quote_id:id,request_version:value,owner_minor:value,expires_at:z.iso.datetime()}),
 "change-orders":z.strictObject({...amount,reason:text.min(3).max(1000),evidence_media_ids:files.optional()}),
 decision:z.strictObject({decision,note}),
};
export type Repair=z.infer<typeof repair>;
export type Variation=z.infer<typeof variation>;
export type Allocation=z.infer<typeof allocation>;
export type History=z.infer<typeof serviceHistory>;
export type RepairCommand=keyof typeof repairDrafts;
