import {z} from "zod";
import {checked,gateway,GatewayError} from "./gateway";
import {id} from "./contracts";
import {managerRoles,delegable} from "./owner-grants";

const time=z.iso.datetime({offset:true}),currency=z.string().regex(/^[A-Z]{3}$/),amount=z.int().nonnegative();
const caps=z.array(z.enum(delegable)).min(1).max(30).refine(a=>a.length===new Set(a).size);
const roleType=z.enum(Object.keys(managerRoles) as (keyof typeof managerRoles)[]);
const manager=z.object({manager_domain:z.enum(["property-manager","business-operations"]),manager_ref_id:id,
 manager_display_name:z.string().trim().min(1).max(160),role_type:roleType});
const covers=(role:keyof typeof managerRoles,selected:string[])=>selected.every(c=>managerRoles[role].some(x=>x===c));
const offer=manager.extend({property_id:id,capabilities:caps,fee_type:z.enum(["PERCENT_OF_RENT","FIXED_MONTHLY","PER_TASK","NONE"]),
 fee_bps:amount.max(10000).optional(),fee_amount_minor:amount.optional(),fee_currency:currency.optional(),
 message:z.string().trim().max(2000).optional(),expires_in_days:z.int().min(1).max(30)}).strict()
 .refine(v=>covers(v.role_type,v.capabilities)&&(v.fee_type==="PERCENT_OF_RENT")===(v.fee_bps!=null)&&
 ["FIXED_MONTHLY","PER_TASK"].includes(v.fee_type)===(v.fee_amount_minor!=null)&&(v.fee_currency!=null)===(v.fee_amount_minor!=null));
const proposal=manager.extend({id,property_id:id,capabilities:caps,status:z.string(),fee_type:z.string(),fee_bps:amount.nullish(),
 fee_amount_minor:amount.nullish(),fee_currency:currency.nullish(),message:z.string().nullish(),expires_at:time,created_at:time});
const limits=z.object({capabilities:caps,spend_limit_minor:amount,emergency_limit_minor:amount,period_limit_minor:amount.optional(),
 emergency_rule:z.enum(["OWNER_APPROVAL","NOTIFY_OWNER","ACT_WITHIN_LIMIT"]),report_schedule:z.enum(["WEEKLY","MONTHLY","QUARTERLY"])});
const terms=limits.extend({currency,proposal_id:id,starts_at:time,ends_at:time}).strict().refine(v=>v.emergency_limit_minor<=v.spend_limit_minor&&Date.parse(v.ends_at)>Date.parse(v.starts_at));
const changes=limits.extend({ends_at:time.optional()}).strict().refine(v=>v.emergency_limit_minor<=v.spend_limit_minor);
const permission=limits.omit({report_schedule:true}).extend({period_limit_minor:amount.nullish(),currency,version_no:z.int().positive(),created_at:time});
const assignment=manager.extend({id,property_id:id,proposal_id:id.nullish(),starts_at:time,ends_at:time,report_schedule:z.string(),status:z.string(),
 permissions:permission,permission_history:z.array(permission),allowed_next_statuses:z.array(z.string()),revoked_at:time.nullish(),revoke_reason:z.string().nullish(),version:z.int().positive()});
const activity=z.object({id,activity_type:z.string(),ref_service:z.string(),ref_type:z.string().nullish(),ref_id:id.nullish(),summary:z.string(),occurred_at:time});
const approval=z.object({id,assignment_id:id,property_id:id,manager_ref_id:id,action:z.string(),payload:z.record(z.string(),z.unknown()),digest:z.string().min(1),
 amount_minor:amount.nullish(),currency:currency.nullish(),summary:z.string(),state:z.string(),expires_at:time,created_at:time,version:z.int().positive()})
 .refine(r=>r.amount_minor==null||r.currency!=null);
export type ManagementProposal=z.infer<typeof proposal>;
export type ManagementAssignment=z.infer<typeof assignment>;
export type ManagerActivity=z.infer<typeof activity>;
export type ManagerDecision=z.infer<typeof approval>;
export type ManagerPage<T>={items:T[];next?:string|null};
export const managementActions=new Set(["managers-assignments","managers-assignment","managers-activity","managers-proposals","managers-approvals","managers-decide",
 "managers-propose","managers-withdraw","managers-assign","managers-edit","managers-suspend","managers-resume","managers-revoke"]);
const scope=z.strictObject({workspaceId:id}),paged=scope.extend({cursor:z.string().min(1).max(1024).optional()});
const site=scope.extend({propertyId:id}),write=scope.extend({intent:id});
const changed=()=>new GatewayError(409,"VERSION_CONFLICT");
export async function managementData(action:string,value:unknown,bearer:string){
 const root="/api/v1/owner/manager-",assignments=root+"assignments",proposals=root+"proposals",requests=root+"approval-requests";
 const post=(path:string,data:unknown,intent:string)=>gateway(path,"POST",data,bearer,{idempotencyKey:intent});
 async function page<T extends z.ZodType>(path:string,model:T,cursor?:string,propertyId?:string){
  const q=new URLSearchParams(propertyId?{property_id:propertyId}:{limit:"20"});
  if(cursor)q.set("cursor",cursor);
  const r=checked(z.object({data:z.array(model),page:z.object({next_cursor:z.string().nullish(),has_more:z.boolean()})})
    .refine(r=>!r.page.has_more||!!r.page.next_cursor&&!propertyId),await gateway(path+"?"+q,"GET",undefined,bearer,{paginated:true}));
  return {items:r.data,next:r.page.has_more?r.page.next_cursor:null};
 }
 const read=(key:string)=>gateway(assignments+"/"+key,"GET",undefined,bearer).then(r=>checked(assignment.refine(v=>v.id===key),r));
 const offers=(property:string)=>page(proposals,proposal.refine(v=>v.property_id===property),undefined,property);
 const decisions=async(property:string)=>checked(z.array(approval.refine(v=>v.property_id===property)),await gateway(requests+"?property_id="+property,"GET",undefined,bearer));
 if(action==="managers-assignments")return page(assignments,assignment,paged.parse(value).cursor);
 if(action==="managers-assignment")return read(scope.extend({assignmentId:id}).parse(value).assignmentId);
 if(action==="managers-activity"){
  const {assignmentId,cursor}=paged.extend({assignmentId:id}).parse(value);
  return page(assignments+"/"+assignmentId+"/activity",activity,cursor);
 }
 if(action==="managers-proposals")return offers(site.parse(value).propertyId);
 if(action==="managers-approvals")return decisions(site.parse(value).propertyId);
 const {intent}=write.loose().parse(value);
 if(action==="managers-propose"){
  const {input}=write.extend({input:offer}).parse(value);
  return checked(proposal.refine(v=>v.status==="SUBMITTED"&&v.property_id===input.property_id&&v.manager_ref_id===input.manager_ref_id&&
    v.role_type===input.role_type&&v.capabilities.length===input.capabilities.length&&v.capabilities.every(c=>input.capabilities.includes(c))),await post(proposals,input,intent));
 }
 if(action==="managers-decide"){
  const {propertyId,requestId,digest,input}=write.extend({propertyId:id,requestId:id,digest:z.string(),input:z.strictObject({
   decision:z.enum(["APPROVE","REJECT"]),version:z.int().positive(),note:z.string().max(1000).optional()})}).parse(value);
  const before=(await decisions(propertyId)).find(v=>v.id===requestId);
  if(!before||before.state!=="PENDING"||before.version!==input.version||before.digest!==digest)throw changed();
  return checked(approval.refine(v=>v.id===requestId&&v.digest===digest&&v.state===(input.decision==="APPROVE"?"APPROVED":"REJECTED")),await post(requests+"/"+requestId+"/decision",input,intent));
 }
 if(action==="managers-withdraw"||action==="managers-assign"){
  const {propertyId,proposalId,input}=write.extend({propertyId:id,proposalId:id,input:terms.optional()}).parse(value);
  const before=(await offers(propertyId)).items.find(v=>v.id===proposalId);
  if(!before||before.status!=="SUBMITTED")throw changed();
  if(action==="managers-withdraw"&&!input)return checked(proposal.refine(v=>v.id===proposalId&&v.status==="WITHDRAWN"),await post(proposals+"/"+proposalId+"/withdraw",{},intent));
  if(action!=="managers-assign"||!input||input.proposal_id!==proposalId||!input.capabilities.every(c=>before.capabilities.includes(c)))throw changed();
  return checked(assignment.refine(v=>v.proposal_id===proposalId&&v.property_id===propertyId&&v.status==="PROPOSED"&&v.manager_ref_id===before.manager_ref_id),await post(assignments,input,intent));
 }
 const revision=write.extend({assignmentId:id,version:z.int().positive()});
 const {assignmentId,version}=revision.loose().parse(value),current=await read(assignmentId),path=assignments+"/"+assignmentId;
 if(current.version!==version||!current.allowed_next_statuses.length)throw changed();
 const updated=assignment.refine(v=>v.id===assignmentId&&v.version>version&&v.property_id===current.property_id);
 if(action==="managers-edit"){
  const {input}=revision.extend({input:changes}).parse(value);
  if(!covers(current.role_type,input.capabilities))throw changed();
  return checked(updated,await gateway(path,"PATCH",input,bearer,{version,idempotencyKey:intent}));
 }
 const {input}=revision.extend({input:z.strictObject({reason_code:z.string().regex(/^[A-Z][A-Z0-9_]{1,63}$/),note:z.string().max(1000).optional()})}).parse(value);
 const op=z.enum(["suspend","resume","revoke"]).parse(action.slice(9));
 const target=op==="suspend"?"SUSPENDED":op==="resume"?"ACTIVE":current.status==="PROPOSED"?"TERMINATED":"REVOKED";
 if(!current.allowed_next_statuses.includes(target)||op==="resume"&&current.status!=="SUSPENDED")throw changed();
 return checked(updated.refine(v=>v.status===target),await post(path+"/"+op,input,intent));
}
