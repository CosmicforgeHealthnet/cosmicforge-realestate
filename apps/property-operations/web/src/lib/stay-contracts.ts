import {z} from "zod";
import {id} from "./contracts";
import {stayRecord} from "./operations-contracts";

const money=z.number().int().nonnegative();
const currency=z.string().regex(/^[A-Z]{3}$/);
const instant=z.iso.datetime({offset:true});
const state={id,status:z.string(),version:z.number().int().positive()};
const receipt={amount_minor:money,currency,paid_minor:money,payment_collection:z.string()};
export const booking=stayRecord.extend({...state,currency,total_minor:money,paid_minor:money,payment_collection:z.string(),
 refund_due_minor:money,refunded_minor:money,refund_status:z.string().nullish(),extensions_total_minor:money,hold_expires_at:instant.nullish(),
 cancel_reason:z.string().nullish(),guest_list:z.array(z.object({id,primary:z.boolean(),display_name:z.string(),verification_status:z.string()})).nullish()});
export const extension=z.object({...state,...receipt,booking_id:id,previous_check_out:z.iso.date(),new_check_out:z.iso.date(),
 awaiting:z.string().nullish(),requested_by:z.string(),respond_by:instant});
export const jobKinds=z.enum(["CLEANING","INSPECTION","RESTOCK","MAINTENANCE_CHECK"]);
export const turnoverStates=z.enum(["SCHEDULED","IN_PROGRESS","COMPLETED","ISSUE_REPORTED","CANCELLED"]);
const checklist=z.array(z.string().trim().min(1)).max(50);
const work={job_type:jobKinds,scheduled_for:instant,assignee_type:z.enum(["OWNER","MANAGER","ARTISAN"])};
export const turnover=z.object({...state,...work,listing_id:id,booking_id:id,checklist,notes:z.string().nullish(),evidence_media_ids:z.array(id).nullish()});
const files=z.array(id).min(1).max(10);
const damage=z.strictObject({description:z.string().trim().min(1).max(500),amount_minor:money.positive(),media_ids:files});
export const claim=z.object({...state,booking_id:id,items:z.array(damage),claimed_minor:money,currency,respond_by:instant.nullish(),
 guest_response_note:z.string().nullish(),awarded_minor:money.nullish(),settlement:z.string().nullish(),paid_minor:money});
const reason=z.string().regex(/^[A-Z][A-Z0-9_]{1,63}$/);
const notes=z.string().trim().max(2000).optional();
export const stayWrites={
 status:z.strictObject({action:z.enum(["APPROVE","DECLINE","CHECK_IN","CHECK_OUT","NO_SHOW","CANCEL"]),reason_code:reason.optional(),access_grant_ref:id.optional()})
  .refine(d=>d.action!=="CANCEL"||!!d.reason_code),
 extend:z.strictObject({new_check_out:z.iso.date()}),
 answer:z.strictObject({decision:z.enum(["ACCEPT","DECLINE"]),reason_code:reason.optional()}).refine(v=>v.decision!=="DECLINE"||!!v.reason_code),
 schedule:z.strictObject({...work,assignee_ref_id:id.optional(),checklist,notes}).refine(v=>v.assignee_type==="OWNER"||v.assignee_ref_id),
 progress:z.strictObject({status:turnoverStates,notes,checklist,evidence_media_ids:files.optional()}),
 damage:z.strictObject({items:z.array(damage).min(1).max(30)}),
 settle:z.strictObject({action:z.enum(["WITHDRAW","RECORD_SETTLEMENT"]),evidence_media_ids:files.optional()})
  .refine(v=>v.action!=="RECORD_SETTLEMENT"||!!v.evidence_media_ids)
};
export const transitions:Record<string,string[]>={PENDING_APPROVAL:["APPROVE","DECLINE"],PENDING_PAYMENT:["CANCEL"],HOLD:["CANCEL"],CONFIRMED:["CHECK_IN","NO_SHOW","CANCEL"],CHECKED_IN:["CHECK_OUT"]};
export type StayCommand=keyof typeof stayWrites;
export type Booking=z.infer<typeof booking>;
export type Extension=z.infer<typeof extension>;
export type Job=z.infer<typeof turnover>;
export type Claim=z.infer<typeof claim>;

const day=z.iso.date();
const time=z.string().regex(/^([01]\d|2[0-3]):[0-5]\d$/);
export const policies=z.enum(["FLEXIBLE","MODERATE","STRICT","NON_REFUNDABLE"]);
const nights=z.number().int().min(1).max(365);
const extra=z.strictObject({code:z.string().regex(/^[a-z][a-z0-9_]{1,39}$/),label:z.string().trim().min(1).max(80),amount_minor:money.positive(),per:z.enum(["STAY","NIGHT","GUEST"])});
export const preferences=z.strictObject({max_guests:z.number().int().min(1).max(100),min_nights:nights,max_nights:nights,
 check_in_time:time,check_out_time:time,instant_book:z.boolean(),guest_verification_required:z.boolean(),
 payment_collection:z.enum(["PLATFORM","OFF_PLATFORM"]),cancellation_policy:policies,
 turnover_buffer_days:z.number().int().min(0).max(3).optional(),damage_claim_window_hours:z.number().int().min(1).max(720),
 house_rules:z.array(z.string()).max(30).optional(),add_ons:z.array(extra).max(20).optional(),external_calendar_ref:z.string().max(500).optional()
}).refine(v=>v.min_nights<=v.max_nights);
export const staySettings=z.object({listing_id:id,version:state.version,settings:preferences});
export const datedRate=z.object({start_date:day,end_date:day,nightly_rate_minor:money.positive(),min_nights:nights.nullish(),label:z.string().max(80).nullish()}).refine(v=>v.start_date<=v.end_date);
export const availability=z.object({day,status:z.string(),source:z.string(),ref_id:id.optional()});
export const block=z.strictObject({from:day,to:day,status:z.enum(["AVAILABLE","BLOCKED"])}).refine(v=>v.from<=v.to);
export type Night=z.infer<typeof availability>;
export type Rate=z.infer<typeof datedRate>;
export type Settings=z.infer<typeof staySettings>;
