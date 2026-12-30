import {z} from "zod";
import {id} from "./contracts";

export const agreementStates=z.enum(["DRAFT","REVIEW","SIGNING","FULLY_SIGNED","EFFECTIVE","CANCELLED"]);
export const kinds=z.enum(["RESIDENTIAL_LEASE","COMMERCIAL_LEASE","LAND_LEASE","RENEWAL_ADDENDUM"]);
export const frequencies=z.enum(["MONTHLY","QUARTERLY","BIANNUAL","ANNUAL","ONE_TIME"]);
export const collection=z.enum(["PLATFORM","OFF_PLATFORM"]);
export const deposits=z.enum(["PLATFORM","OFF_PLATFORM","NONE"]);
export const signing=z.enum(["OFFLINE","ESIGN"]);
export const roles=z.enum(["OWNER","CO_OWNER","REPRESENTATIVE","TENANT","CO_TENANT","GUARANTOR","WITNESS"]);
const parties=z.enum(["individual-owner","marketplace","external"]);
const at=z.iso.datetime({offset:true});
const positive=z.number().int().positive();
const nonnegative=z.number().int().nonnegative();
const rule=z.string().trim().min(1).max(500);
const by=z.enum(["OWNER","TENANT","SHARED"]);
export const commercial=z.strictObject({
 permitted_use:z.string().trim().min(1).max(200),fit_out_days:positive.max(730).optional(),break_after_months:positive.max(600).optional(),
 break_notice_days:positive.max(730).optional(),service_charge_by:by,insurance_by:by,repairs_by:by,
 subletting_allowed:z.boolean(),signage_allowed:z.boolean(),parking_spaces:positive.max(10000).optional(),
});
export const terms=z.strictObject({
 start_date:z.iso.date(),term_months:positive.max(600),currency:z.string().regex(/^[A-Z]{3}$/),rent_minor:positive,
 recurring_fees_minor:nonnegative.optional(),frequency:frequencies,due_day:positive.max(28),
 escalation_after_months:positive.max(600).optional(),escalation_bps:z.number().int().min(-10000).max(10000).optional(),
 rent_free_months:positive.max(120).optional(),rent_collection:collection,
 deposit_minor:nonnegative.optional(),deposit_handling:deposits,deposit_release_days:positive.max(180).optional(),
 late_fee_minor:nonnegative.optional(),late_fee_grace_days:nonnegative.max(60).optional(),
 clauses:z.array(z.string()).max(100).optional(),house_rules:z.array(rule).max(30).optional(),
 special_conditions:z.array(rule).max(30).optional(),inventory_notes:z.string().max(4000).optional(),commercial:commercial.optional(),
});
export const template=z.object({id,code:z.string(),version_no:positive,country:z.string(),agreement_kind:kinds,title:z.string(),
 document_media_id:id,clauses:z.array(z.object({code:z.string(),title:z.string(),required:z.boolean()})).nullish(),status:z.string()});
const optionalText=z.string().nullish();
export const revision=z.object({version_no:positive,terms,document_media_id:id.nullish(),template_id:id.nullish(),
 template_version_no:positive.nullish(),change_note:optionalText,created_at:at});
const participant=z.object({id,role:roles,party_domain:parties,party_ref_id:id.nullish(),display_name:z.string(),signing_email:optionalText,sign_required:z.boolean()});
const signature=z.object({participant_id:id,method:signing,status:z.string(),attested_by:optionalText,signed_at:at.nullish(),
 declined_reason:optionalText,evidence_media_id:id.nullish(),certificate_media_id:id.nullish()});
export const agreement=z.object({id,property_id:id,unit_id:id.nullish(),listing_id:id.nullish(),offer_id:id.nullish(),tenancy_id:id.nullish(),agreement_kind:kinds,source:z.string(),
 status:agreementStates,template_id:id.nullish(),customer_ref_id:id.nullish(),pricing_version_id:id.nullish(),current_version:revision.nullish(),
 participants:z.array(participant),signatures:z.array(signature),signing_method:signing.nullish(),signing_version_no:positive.nullish(),
 version:positive,created_at:at,updated_at:at,cancel_reason:optionalText,effective_at:at.nullish()});
const validTerms=terms.refine(v=>(v.deposit_handling==="NONE")===!(v.deposit_minor??0));
const draft={template_id:id.optional(),terms:validTerms,document_media_id:id.optional()};
const name=z.string().trim().min(1).max(120);
export const createAgreement=z.strictObject({...draft,property_id:id,unit_id:id.optional(),listing_id:id.optional(),
 agreement_kind:kinds.exclude(["RENEWAL_ADDENDUM"]),tenant:z.strictObject({display_name:name,customer_ref_id:id.optional(),signing_email:z.email().optional()})});
const signer=z.strictObject({participant_id:id.optional(),role:roles,display_name:name,party_domain:parties,party_ref_id:id.optional(),
 signing_email:z.email().optional(),sign_required:z.boolean()}).refine(v=>(v.party_domain==="external")===!v.party_ref_id);
export const commands={
  edit:z.strictObject({...draft,change_note:z.string().max(1000).optional()}),
  "invite-signers":z.strictObject({participants:z.array(signer).min(2).max(20)}),
  "submit-review":z.strictObject({}),reopen:z.strictObject({}),
  "send-for-signature":z.strictObject({method:signing}),
  signatures:z.strictObject({participant_id:id,evidence_media_id:id,signed_at:at}),
  activate:z.strictObject({}),
  cancel:z.strictObject({reason_code:z.string().regex(/^[A-Z][A-Z0-9_]{1,63}$/),note:z.string().max(1000).optional()})
};
export type Action=keyof typeof commands;
export type Agreement=z.infer<typeof agreement>;
export type Terms=z.infer<typeof terms>;
export type Template=z.infer<typeof template>;
export type Revision=z.infer<typeof revision>;
