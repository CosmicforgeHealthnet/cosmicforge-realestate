import {z} from "zod";
import {id} from "./contracts";
import {professionalRequest} from "./professional-contracts";

const amount=z.number().int().nonnegative();
const digest=z.string().length(64);
const instant=z.iso.datetime({offset:true});
const relation=z.object({name:z.string(),relationship:z.string()});
const interest=z.object({code:z.string(),detail:z.string()});
export const disclosure=z.object({id,request_id:id,statement:z.string(),outcome:z.string(),digest,
  parties:z.array(relation).nullable(),interests:z.array(interest).nullable(),
  findings:z.array(interest.extend({waivable:z.boolean(),declared:z.boolean()})).nullable(),
  waived_by:z.string(),waived_at:instant.nullable()});
export const note=z.object({id,request_id:id,side:z.string(),body:z.string(),created_at:instant});
const line=z.object({code:z.string(),description:z.string(),component:z.string(),amount_minor:amount,
 hours:z.string(),rate_minor:amount,due_on:z.string().nullable()});
export const issued=z.object({id,request_id:id,revision:z.number().int().positive(),
 basis:z.string(),currency:z.string().regex(/^[A-Z]{3}$/),amount_minor:amount,lines:z.array(line).min(1),
 deliverables:z.array(z.string()),assumptions:z.string(),reliance:z.string(),exclusions:z.string(),
 expense_policy:z.string(),expense_cap_minor:amount,cancellation_terms:z.string(),no_show_fee_minor:amount,
 starts_on:instant.nullable(),ends_on:instant,valid_until:instant,digest,state:z.string().refine(s=>s!=="DRAFT")});
export const requestDetail=professionalRequest.extend({property_ref:id.nullable(),property_label:z.string(),client_id:id,
 quotes:z.array(issued).nullable(),messages:z.array(note).nullable(),conflict:z.string().nullable(),mandate_id:id.nullable()})
 .refine(r=>[...r.quotes??[],...r.messages??[]].every(x=>x.request_id===r.id));
const signer=z.string().trim().min(2).max(150);
const reason=z.strictObject({reason:z.string().trim().max(500)});
export const proposalActions={
 clarify:z.strictObject({body:z.string().trim().min(2).max(3000)}),
 withdraw:reason,
 waive:z.strictObject({digest,name:signer}),
 accept:z.strictObject({digest,name:signer,capacity:signer,authority_reference:z.string().trim().max(200)}),
 decline:reason
};
export const appointmentReceipt=z.object({id,quote_id:id,request_id:id,state:z.literal("PENDING"),terms_digest:digest,
 currency:z.string(),fee_minor:amount});
export type RequestReview=z.infer<typeof requestDetail>;
export type Disclosure=z.infer<typeof disclosure>;
export type Proposal=z.infer<typeof issued>;
export type ResponseKind=keyof typeof proposalActions;
