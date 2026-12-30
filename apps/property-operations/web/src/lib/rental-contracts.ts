import {z} from "zod";
import {id} from "./contracts";
import {estimate} from "./listing-market";

export const applicationStages=z.enum(["DRAFT","RECEIVED","SUBMITTED","UNDER_REVIEW","INFO_REQUESTED","APPROVED","CONDITIONAL","DECLINED","WAITLISTED","WITHDRAWN","EXPIRED","APPEAL","HUMAN_REVIEW"]);
export const decisions=z.enum(["APPROVED","CONDITIONAL","DECLINED","WAITLISTED"]);
export const criteria=z.enum(["MIN_INCOME_MULTIPLE","MAX_OCCUPANTS","PETS_ALLOWED","REFERENCES_REQUIRED","GUARANTOR_REQUIRED","INCOME_EVIDENCE_REQUIRED","IDENTITY_VERIFICATION_REQUIRED"]);
export const reasons=z.enum(["INCOME_BELOW_POLICY","INCOMPLETE_APPLICATION","REFERENCES_UNSATISFACTORY","OCCUPANCY_LIMIT","MOVE_IN_DATE_MISMATCH","PROPERTY_NO_LONGER_AVAILABLE","OTHER_LAWFUL_REASON"]);
export const evidenceKinds=z.enum(["PROOF_OF_INCOME","EMPLOYMENT_LETTER","BANK_STATEMENT","ID_DOCUMENT","REFERENCE_LETTER","GUARANTOR_FORM","PREVIOUS_LANDLORD_REFERENCE","OTHER_ALTERNATIVE_EVIDENCE"]);
export const results=z.enum(["MET","NOT_MET","UNKNOWN","WAIVED"]);
export const sources=z.enum(["APPLICANT_DECLARED","EVIDENCE_REVIEWED","OWNER_ASSESSED"]);
const at=z.iso.datetime({offset:true});
const number=z.number().int().positive();
const text=z.string().nullish();
const record={id,listing_id:id,customer_ref_id:id,version:number};
export const offer=estimate.extend({...record,application_id:id,status:z.enum(["DRAFT","SENT","ACCEPTED","DECLINED","EXPIRED","WITHDRAWN"]),
  start_date:z.iso.date(),term_months:number,conditions:z.array(z.string()),expires_at:at});
export const application=z.object({...record,property_id:id,status:applicationStages,
  desired_move_in:z.iso.date().nullish(),term_months:number.nullish(),occupants:number.nullish(),has_pets:z.boolean().nullish(),
  created_at:at,submitted_at:at.nullish(),expires_at:at.nullish(),allowed_next_statuses:z.array(applicationStages),
  participants:z.array(z.object({id,role:z.string(),display_name:z.string(),relationship:text,employment_status:text,identity_verification_linked:z.boolean(),
   declared_monthly_income_minor:z.number().int().nullish(),income_currency:z.string().regex(/^[A-Z]{3}$/).nullish()})),
  evidence:z.array(z.object({id,participant_id:id.nullish(),evidence_type:z.string(),purpose:z.string(),status:z.string(),
    request_note:text,due_at:at.nullish(),expires_at:at.nullish(),access_count:z.number().int()})),
  screening_policy:z.object({id,version_no:number,criteria:z.array(z.object({type:criteria,int_value:z.number().int().optional(),bool_value:z.boolean().optional()}))}).nullish(),
  screening_results:z.array(z.object({criterion:criteria,outcome:results,source:sources,note:text,recorded_at:at})),
  decisions:z.array(z.object({decision:decisions,reason_codes:z.array(z.string()).nullable(),conditions:z.array(z.string()).nullable(),note:text,policy_version:z.string(),decided_at:at,human_review:z.boolean()})),
  offers:z.array(offer),
});
export type Application=z.infer<typeof application>;
export type Offer=z.infer<typeof offer>;
const conditions=z.array(z.string().trim().min(1).max(500)).max(10).optional();
export const offerTerms=z.strictObject({start_date:z.iso.date(),term_months:number.max(600),conditions,expires_in_days:number.max(30).optional()});
export const applicationCommands={
  review:z.strictObject({}),
  "request-info":z.strictObject({items:z.array(z.strictObject({participant_id:id.optional(),evidence_type:evidenceKinds,
    note:z.string().trim().max(1000).optional(),due_in_days:number.max(30).optional()})).min(1).max(10)}),
  screening:z.strictObject({results:z.array(z.strictObject({criterion:criteria,outcome:results,source:sources,note:z.string().trim().max(500).optional()})).min(1).max(10)}),
  decision:z.strictObject({decision:decisions,conditions,reason_codes:z.array(reasons).max(5).optional(),note:z.string().trim().max(2000).optional()})
    .refine(v=>v.decision==="DECLINED"?!!v.reason_codes?.length&&(!v.reason_codes.includes("OTHER_LAWFUL_REASON")||(v.note?.length??0)>=10):
      v.decision!=="CONDITIONAL"||!!v.conditions?.length),
  offer:offerTerms,
};
export const offerCommands={
  edit:offerTerms,send:z.strictObject({}),withdraw:z.strictObject({reason_code:z.string().regex(/^[A-Z][A-Z0-9_]{1,63}$/),note:z.string().max(1000).optional()}),
};
