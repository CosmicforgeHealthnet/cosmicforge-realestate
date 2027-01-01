import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";

export const agreementManagerActions=new Set(["pm-agreement","pm-sign","pm-end","pm-amend","pm-change","pm-approve-change","pm-reject-change"]);
const base=z.strictObject({workspaceId:id,agreementId:id});
const text=z.string().min(1),date=z.iso.date(),timestamp=z.iso.datetime({offset:true}),amount=z.int().nonnegative();
const digest=z.string().regex(/^[a-f0-9]{64}$/i),reason=text.trim().min(3).max(500),labels=z.array(text).nullish();
const terms=z.object({
 schema:z.literal("pm-management-agreement-v1"),
 parties:z.object({source:text,source_party_id:id,manager:z.object({owner_id:id,owner_type:text,profile_id:id})}),
 service:z.object({name:text,service_code:text,description:z.string(),terms:z.string(),inclusions:labels,exclusions:labels,property_category:text,package_id:id,package_version_id:id}),
 scope:z.object({items:z.array(z.object({property_id:id,region_code:text,property_category:text,unit_ids:z.array(id).nonempty()})).nonempty(),unit_count:amount,property_count:amount,digest:text}),
 price:z.object({quote_id:id,price_book_version_id:id,currency:z.string().regex(/^[A-Z]{3}$/),interval:text,estimated:z.boolean(),formula:z.string(),total_minor:amount,gross_minor:amount,tax_minor:amount,
  lines:z.array(z.object({description:z.string(),quantity:z.int(),amount_minor:z.int(),unit_amount_minor:z.int()})),addons:labels}),
 term:z.object({starts_on:date,ends_on:date,months:amount,renewal:text}),
 permissions:z.object({requested_capabilities:labels,granted_by:text}),
 obligations:z.object({manager:text,owner:text}),reporting:text,
 termination:z.object({notice_days:amount,handover:text}),cancellation:text,fees:text,signature:text,
}).passthrough();
const common=z.object({id,version:z.int().positive(),digest,terms,state:text,
 acceptances:z.array(z.object({party:text,accepted_at:timestamp,digest})).nullish()});
const agreement=common.extend({appointment_id:id,current_version_id:id,version_number:z.int().positive(),
 bindings:z.array(z.object({source_assignment_id:id,property_id:id,status:text,permission_version:amount})).nullish(),
 termination_requested_by:text.nullish(),termination_reason:z.string().nullish(),termination_effective_on:date.nullish(),terminated_at:timestamp.nullish(),handover_case_id:id.nullish(),open_amendment_id:id.nullish()});
const portion=z.object({interval:text,total_minor:amount,period_start:date.optional(),period_end:date.optional(),period_days:amount,remaining_days:amount,amount_minor:amount});
const change=common.extend({agreement_id:id,number:z.int().positive(),requested_by_party:text,reason:text,changes:labels,base_version_id:id,proposed_version_id:id,
 effective_on:date,state_reason:z.string().nullish(),expires_at:timestamp,
 proration:z.object({method:text,currency:text,credit_minor:amount,charge_minor:amount,adjustment_minor:z.int(),outgoing:portion,incoming:portion})});
const ids=z.array(id).max(1000).refine(a=>a.length===new Set(a).size);
const proposal=z.strictObject({price_book_id:id.optional(),unit_ids:ids,addons:z.array(text).max(20).refine(a=>a.length===new Set(a).size),
 term_months:z.int().min(1).max(36),effective_on:date,reason});
const ended=z.object({agreement_id:id,revoked_assignment_ids:z.array(id),pm_termination:z.enum(["PENDING","RECORDED"])});
const accepted=z.object({agreement,assignment_ids:z.array(id)});
export type ManagementAgreement=z.infer<typeof agreement>;
export type ManagementChange=z.infer<typeof change>;
export type Termination=z.infer<typeof ended>;
export type Acceptance=z.infer<typeof accepted>;

export async function managerAgreementData(action:string,value:unknown,bearer:string){
 const {agreementId}=base.strip().parse(value);
 const path="/api/v1/owner/manager-agreements/"+agreementId;
 const read=async()=>checked(agreement.refine(g=>g.id===agreementId),await gateway(path,"GET",undefined,bearer));
 const readChange=async(key:string)=>checked(change.refine(c=>c.id===key&&c.agreement_id===agreementId),await gateway(path+"/amendments/"+key,"GET",undefined,bearer));
 const changed=()=>new GatewayError(409,"VERSION_CONFLICT");
 if(action==="pm-agreement"){base.parse(value);return read();}
 if(action==="pm-change")return readChange(base.extend({changeId:id}).parse(value).changeId);
 const write=base.extend({intent:id,version:z.int().positive(),digest});
 const {intent,version,digest:reviewed}=write.strip().parse(value);
 const post=(suffix:string,body:unknown)=>gateway(path+suffix,"POST",body,bearer,{idempotencyKey:intent});
 if(action==="pm-approve-change"||action==="pm-reject-change"){
  const approve=action==="pm-approve-change";
  const {changeId}=write.extend({changeId:id}).strip().parse(value);
  const c=await readChange(changeId);
  if(c.version!==version||c.digest!==reviewed||Date.parse(c.expires_at)<=Date.now()||!(c.state==="QUOTED"||!approve&&c.state==="PENDING_SOURCE"))throw changed();
  const body=approve?{digest:write.extend({changeId:id}).parse(value).digest}:{reason:write.extend({changeId:id,reason}).parse(value).reason};
  return checked(change.refine(x=>x.id===changeId&&x.agreement_id===agreementId&&x.digest===reviewed&&
     (approve?x.acceptances?.some(a=>a.party==="OWNER"&&a.digest===reviewed)===true:x.state===(c.state==="PENDING_SOURCE"?"CANCELLED":"REJECTED"))),
    await post("/amendments/"+changeId+(approve?"/accept":"/reject"),body));
 }
 const g=await read();
 if(g.version!==version||g.digest!==reviewed)throw changed();
 if(action==="pm-sign"){
  write.parse(value);
  if(g.state!=="PENDING_SIGNATURES"||g.acceptances?.some(a=>a.party==="OWNER"))throw changed();
  return checked(accepted.refine(x=>x.agreement.id===agreementId&&x.agreement.digest===reviewed&&x.agreement.acceptances?.some(a=>a.party==="OWNER"&&a.digest===reviewed)===true),await post("/accept",{digest:reviewed}));
 }
 if(action==="pm-end"){
  const {reason:why}=write.extend({reason}).parse(value);
  if(!["ACTIVE","SIGNED"].includes(g.state))throw changed();
  return checked(ended.refine(x=>x.agreement_id===agreementId),await post("/terminate",{reason:why}));
 }
 if(action!=="pm-amend"||g.state!=="ACTIVE"||g.open_amendment_id||g.termination_effective_on)throw changed();
 const {input}=write.extend({input:proposal}).parse(value);
 return checked(change.refine(c=>c.agreement_id===agreementId&&c.base_version_id===g.current_version_id&&c.state==="QUOTED"&&c.effective_on===input.effective_on),await post("/amend",input));
}
