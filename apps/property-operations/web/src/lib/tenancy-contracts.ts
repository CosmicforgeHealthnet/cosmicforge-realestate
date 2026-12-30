import { z } from "zod";
import { id } from "./contracts";

export const tenancyStatus = z.enum([
  "PENDING_MOVE_IN", "ACTIVE", "RENEWAL_PENDING", "TERMINATION_PENDING", "MOVE_OUT_PENDING", "ENDED",
]);
const money = z.number().int();
const currency = z.string().regex(/^[A-Z]{3}$/);
export const tenancy = z.object({
  id, property_id: id, agreement_id: id,
  customer_ref_id:id.nullish(),rent_collection:z.string().optional(),deposit_handling:z.string().optional(),
  tenant_display_name: z.string(), status: z.string(),
  start_date: z.iso.date(), end_date: z.iso.date().nullish(),
  rent_minor: money, recurring_fees_minor: money, currency, frequency: z.string(),
  outstanding: z.object({ outstanding_minor: money, open_obligations: z.number().int() }).nullish(),
});
export const obligation = z.object({
  id, tenancy_id: id, kind: z.string(), status: z.string(),
  period_start:z.iso.date().optional(),period_end:z.iso.date().optional(),last_payment_status:z.string().nullish(),
  payment_intent_ref:z.string().nullish(),status_reason:z.string().nullish(),
  history:z.array(z.object({from_status:z.string(),to_status:z.string(),source:z.string(),occurred_at:z.iso.datetime({offset:true}),
    reason:z.string().nullish(),paid_minor:money.nullish(),payment_ref:z.string().nullish()})).optional(),
  due_date: z.iso.date(), amount_minor: money, paid_minor: money, refunded_minor: money, currency,
});
export type Tenancy = z.infer<typeof tenancy>;
export type Obligation = z.infer<typeof obligation>;

export const keyTypes = ["KEY","CARD","FOB","REMOTE","LOCKBOX","SMART_ACCESS","OTHER"] as const;
export const conditions = ["EXCELLENT","GOOD","FAIR","POOR","DAMAGED","MISSING","NOT_PRESENT"] as const;
const label = z.string().trim().min(1).max(120);
const code = z.string().regex(/^[A-Z][A-Z0-9_]{1,63}$/);
const instant = z.iso.datetime({offset:true});
const quantity = z.int().min(0).max(100);
const notes = z.string().trim().max(500).optional();
const keyFields = {item_type:z.enum(keyTypes), label, quantity:quantity.min(1)};
export const accessItem = z.object({id,...keyFields,issued_at:instant,returned_at:instant.nullish(),
  returned_quantity:quantity.nullish(),notes:z.string().nullish(),access_grant_ref:id.nullish()});
const condition = z.strictObject({room:label.max(80),item:label,condition:z.enum(conditions),
  notes:z.string().trim().max(1000).optional(),media_ids:z.array(id).max(10).optional(),supersedes_id:id.optional()});
export const checklist = z.object({id,tenancy_id:id,phase:z.enum(["MOVE_IN","MOVE_OUT"]),status:z.string(),
  items:z.array(z.object({...condition.shape,id,recorded_by_party:z.string(),addendum:z.boolean(),recorded_at:instant,
    notes:z.string().nullish(),media_ids:z.array(id).nullish(),supersedes_id:id.nullish()}))});
const offer = z.strictObject({rent_minor:money.positive(),term_months:z.int().min(1).max(600),
  change_explanation:z.string().trim().min(10).max(2000).optional()});
export const renewal = z.object({id,tenancy_id:id,status:z.string(),respond_by:instant,addendum_agreement_id:id.nullish(),
  rounds:z.array(z.object({round_no:z.int(),rent_minor:money,currency,term_months:z.int(),proposed_by:z.string(),
    change_explanation:z.string().nullish(),start_date:z.iso.date()}))});
export const departure = z.object({id,tenancy_id:id,status:z.string(),move_out_date:z.iso.date(),inspection_at:instant.nullish(),
  inspected_at:instant.nullish(),keys_returned_at:instant.nullish(),return_to_market:z.boolean().nullish(),completed_at:instant.nullish()});
const deduction=z.strictObject({code,description:z.string().trim().min(1).max(500),amount_minor:money.positive(),media_ids:z.array(id).min(1).max(10)});
export const deposit=z.object({
 id,currency,status:z.string(),amount_minor:money.nonnegative(),funded_minor:money.nonnegative(),
 deduction_total_minor:money.nonnegative(),disputed_minor:money.nonnegative(),released_minor:money.nonnegative(),
 deductions:z.array(deduction).nullish(),response_due_at:instant.nullish(),tenant_response:z.string().nullish(),
 resolution_owner_minor:money.nullish(),release_due_days:z.int(),version:z.int().positive(),
});
export type Deposit=z.infer<typeof deposit>;
export type Deduction=z.infer<typeof deduction>;
export const noticeKinds=["GENERAL","RENT_REMINDER","ARREARS","RENT_REVIEW","RENEWAL","TERMINATION","ENTRY","BREACH"] as const;
export const channels=["PLATFORM","EMAIL","POST","HAND_DELIVERY","COURIER"] as const;
const draftNotice=z.strictObject({notice_type:z.enum(noticeKinds),template_id:id.optional(),summary:z.string().trim().min(1).max(2000),
 document_media_id:id.optional(),requested_effective_date:z.iso.date().optional(),delivery_channel:z.enum(channels)});
export const noticeTemplate=z.object({id,title:z.string(),version_no:z.int(),country:z.string(),status:z.literal("ACTIVE"),
 min_notice_days:z.int(),notice_type:z.enum(noticeKinds),policy_version:z.string()});
export const notice=z.object({...draftNotice.shape,id,tenancy_id:id,issued_by:z.enum(["OWNER","TENANT"]),status:z.string(),
 requested_effective_date:z.iso.date().nullish(),document_media_id:id.nullish(),template_id:id.nullish(),effective_date:z.iso.date().nullish(),
 issued_at:instant.nullish(),delivered_at:instant.nullish(),acknowledged_at:instant.nullish(),delivery_ref:z.string().nullish(),
 dispute_reason:z.string().nullish(),failure_reason:z.string().nullish(),policy_version:z.string().nullish(),delivery_evidence_media_id:id.nullish()});
export type Notice=z.infer<typeof notice>;
export type NoticeTemplate=z.infer<typeof noticeTemplate>;
const empty = z.strictObject({});
export const legalPolicy=z.object({
  country:z.string().min(2), region:z.string().nullish(), version_no:z.number().int().nonnegative(),
  approved:z.boolean(), rules:z.object({
    automatic_late_fees:z.boolean(),max_late_fee_bps:z.number().int().min(0).max(5000),
    deposit_response_days:z.number().int().positive(),deposit_release_days_max:z.number().int().positive(),
    deposit_silence_acceptance:z.boolean(),
  }),
}).refine(v=>v.approved?v.version_no>0:!v.rules.automatic_late_fees&&!v.rules.deposit_silence_acceptance);
export type LegalPolicy=z.infer<typeof legalPolicy>;
export const feeSnapshot=z.strictObject({
  amount:money.positive(),currency,start:z.iso.date(),end:z.iso.date(),agreement:id,version:z.number().int().positive(),
  policyVersion:z.number().int().nonnegative(),approved:z.boolean(),cap:money.nonnegative(),tenant:z.string(),property:id
});
export type FeeReview={snapshot:z.infer<typeof feeSnapshot>|null;policy:LegalPolicy;reason:string};
export const leaseCommands = {
  "late-fee":feeSnapshot,
  draft:draftNotice,issue:empty,acknowledge:empty,
  delivery:z.union([z.strictObject({outcome:z.literal("FAILED"),failure_reason:z.string().trim().min(1).max(500)}),
    z.strictObject({outcome:z.literal("DELIVERED"),evidence_media_id:id.optional(),delivery_ref:z.string().trim().min(1).max(200).optional()})
      .refine(v=>!!(v.delivery_ref||v.evidence_media_id))]),
  settlement:z.strictObject({deductions:z.array(deduction).max(50)}),concede:empty,
  "move-in":empty, cancel:z.strictObject({reason_code:code,note:notes}),
  "issue-key":z.strictObject({...keyFields,access_grant_ref:id.optional(),notes}),
  "return-key":z.strictObject({returned_quantity:quantity,notes}),
  decision:z.strictObject({action:z.enum(["WAIVE","DISPUTE","REINSTATE"]),reason_code:code}),
  "condition-items":z.strictObject({items:z.array(condition).min(1).max(100)}),
  "condition-submit":z.strictObject({tenant_ack_evidence_media_id:id.optional()}),
  renewal:offer,
  response:z.union([z.strictObject({decision:z.enum(["ACCEPT","DECLINE","WITHDRAW"])}),
    z.strictObject({decision:z.literal("COUNTER"),counter:offer})]),
  "move-out":z.discriminatedUnion("action",[
    z.strictObject({action:z.literal("START"),move_out_date:z.iso.date(),notice_id:id.optional()}),
    z.strictObject({action:z.literal("SCHEDULE_INSPECTION"),inspection_at:instant}),
    z.strictObject({action:z.enum(["COMPLETE_INSPECTION","KEYS_RETURNED"])}),
    z.strictObject({action:z.literal("COMPLETE"),return_to_market:z.boolean()}),
  ]),
};
export type LeaseCommand=keyof typeof leaseCommands;
export type AccessItem=z.infer<typeof accessItem>;
export type Checklist=z.infer<typeof checklist>;
export type Renewal=z.infer<typeof renewal>;
export type Departure=z.infer<typeof departure>;
