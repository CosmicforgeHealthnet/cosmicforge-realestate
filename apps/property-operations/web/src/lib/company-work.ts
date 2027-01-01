import {z} from "zod";
import {companyRules} from "./company-rules";
import {id,type Workspace} from "./contracts";
import {checked,gateway,GatewayError,prefix} from "./gateway";
import {governance,type Authority} from "./governance";
import {permits} from "./customer-data";
import {professionalOffering} from "./professional-contracts";

export const caseActions=new Set(["company-advice-places","company-advice-list","company-advice-read","company-advice-create","company-advice-move","company-advice-policy","company-advice-request"]);
export type Family=keyof typeof companyRules;
export type Move={frm:readonly string[];to:string;reference:boolean;evidence:boolean;distinct:boolean;mfa:boolean};
const family=z.enum(Object.keys(companyRules) as [Family,...Family[]]);
const root=prefix+"/business",stamp=z.iso.datetime({offset:true}),version=z.int().positive();
const context=z.strictObject({workspaceId:id});
const selection=context.extend({place:id,source:id,family,parent:id.optional()});
const detail=selection.extend({record:id});
const command={reason:z.string().trim().min(3).max(2000),intent:id,confirmed:z.literal(true),evidence:z.array(id).max(20).default([])};
const create=selection.extend({...command,title:z.string().trim().min(3).max(200),kind:z.string(),purpose:z.string().trim().min(5).max(300).optional(),subject:id.optional(),ends:stamp.optional(),approval:id.optional(),person:id.optional(),offering:id.optional()});
const digest=z.string().regex(/^[a-f0-9]{64}$/);
const policyBinding=z.strictObject({id,version,digest});
const grantRequest=create.extend({family:z.literal("data_room_grant"),parent:id,subject:id,ends:stamp,purpose:z.string().trim().min(5).max(300),preview:policyBinding.optional()});
const policy=z.object({id,version,organisation_id:id,action:z.literal("PROFESSIONAL_DATA_ROOM_GRANT"),risk:z.literal("HIGH"),
 distinct_across_levels:z.literal(true),separation_of_duties:z.literal(true),
 levels:z.array(z.object({capability:z.string().min(1),count:version.max(20),require_mfa:z.literal(true)})).min(1).max(10)});
export type GrantReview=z.infer<typeof policyBinding>&{levels:z.infer<typeof policy>["levels"];room:string;request?:string;deadline?:string};
const change=detail.extend({...command,version,action:z.string(),reference:z.string().trim().min(3).max(300).optional()});
const row=z.object({id,scope_id:id,property_id:id,scope_kind:z.literal("PROPERTY"),parent_id:id.nullish(),subject_id:id.nullish(),version,
 title:z.string(),kind:z.string(),state:z.string(),created_at:stamp,ends_at:stamp.nullish(),last_actor_id:id.nullish(),assigned_to:id.nullish(),
 approval_id:id.nullish(),external_reference:z.string().nullish(),counterparty_reference:z.string().nullish(),attributes:z.object({purpose:z.string().optional()}).nullish(),evidence_refs:z.array(id).nullish()});
const event=z.object({entity_id:id,entity_type:z.string(),action:z.string(),to_state:z.string(),created_at:stamp});
export type CompanyItem=z.infer<typeof row>;
export type CompanyDetail={record:CompanyItem;history:z.infer<typeof event>[];moves:string[];separated:boolean};
export type CompanyPlaces={items:{id:string;source:string;name:string;request:boolean;read:Family[];write:Family[]}[];next?:string};
const deny=()=>new GatewayError(403,"PERMISSION_DENIED"),changed=()=>new GatewayError(409,"VERSION_CONFLICT");
const valid=(v:readonly string[],s:string)=>v.includes(s);
const ruleAt=(key:Family,move:string)=>Object.entries(companyRules[key].moves).find(([name])=>name===move)?.[1] as Move|undefined;

export async function companyCase(action:string,value:unknown,scope:{workspace:Workspace;access_token:string},account:(path:string,method:string,data?:unknown)=>Promise<unknown>){
 const w=scope.workspace,t=scope.access_token;
 const member=await governance("my-authority",{workspaceId:w.id},scope,account) as Authority;
 if(action==="company-advice-places"){
  const {after}=context.extend({after:id.optional()}).parse(value);
  const keys=Object.keys(companyRules) as Family[];
  if(!keys.some(k=>permits(member,companyRules[k].read)))throw deny();
  const result=checked(z.object({items:z.array(z.object({source_property_id:id,property_id:id.optional(),origin:z.literal("BUSINESS"),name:z.string().optional()})).max(50),next_cursor:id.optional()})
   .refine(p=>!p.next_cursor||p.next_cursor!==after&&p.items.at(-1)?.source_property_id===p.next_cursor),
   await gateway(prefix+"/workspaces/"+w.id+"/properties/origins"+(after?"?after="+after:""),"GET",undefined,t));
  return {next:result.next_cursor,items:result.items.flatMap(r=>{
   const source=r.source_property_id,read=keys.filter(k=>permits(member,companyRules[k].read,source));
   if(!r.property_id||!read.length)return [];
   return [{id:r.property_id,source,request:permits(member,"approvals:create",source),name:w.role!=="STAFF"&&r.name?r.name:"Property · "+source.slice(-8),read,write:read.filter(k=>permits(member,companyRules[k].write,source))}];
  })};
 }
 const q=selection.loose().parse(value),rule=companyRules[q.family];
 if(!permits(member,rule.read,q.source)||rule.nested!==!!q.parent)throw deny();
 const path=root+rule.path.replace("{id}",q.parent??"");
 const options={canonicalProperty:q.place};
 const check=(key:Family,parent?:string)=>row.refine(r=>r.scope_id===q.source&&r.property_id===q.source&&r.parent_id==parent&&valid(companyRules[key].states,r.state)&&valid(companyRules[key].kinds,r.kind));
 const exact=check(q.family,q.parent);
 const get=async(key:Family,suffix:string,record:string,parent?:string)=>checked(z.object({
  record:check(key,parent).refine(v=>v.id===record),history:z.array(event.refine(e=>e.entity_id===record&&e.entity_type===key)).max(500),
 }),await gateway(suffix+"/"+record,"GET",undefined,t,options));
 if(action==="company-advice-list"){
  const {offset,state}=selection.extend({offset:z.int().min(0).max(100000).multipleOf(20),state:z.string().optional()}).parse(value);
  if(state&&!valid(rule.states,state))throw changed();
  const page=checked(z.object({items:z.array(exact).max(20),offset:z.literal(offset),limit:z.literal(20)})
   .refine(p=>new Set(p.items.map(r=>r.id)).size===p.items.length&&(!state||p.items.every(r=>r.state===state))),
   await gateway(path+"?scope_id="+q.place+"&limit=20&offset="+offset+(state?"&state="+state:""),"GET",undefined,t,options));
  return {items:page.items};
 }
 const write=permits(member,rule.write,q.source);
 if(action==="company-advice-policy"||action==="company-advice-request"){
  if(!write||!permits(member,"approvals:create",q.source))throw deny();
  const c=grantRequest.parse(value),send=action==="company-advice-request",end=new Date(c.ends);
  if(send!==!!c.preview||c.approval||!valid(rule.kinds,c.kind)||end.getMilliseconds()||end.valueOf()<=Date.now()||end.valueOf()>Date.now()+90*86400000)throw changed();
  const visit=await get("professional_appointment",root+"/professional-appointments",c.parent);
  if(!valid(["ACCEPTED","IN_PROGRESS","REPORT_SUBMITTED"],visit.record.state))throw changed();
  const room=await get("data_room",root+"/data-rooms",c.subject);
  if(room.record.state!=="OPEN")throw changed();
  // Only the envelope uses the canonical property. The origin binds the
  // nested operation against its own property ID and Go RFC3339 timestamp.
  const operation={domain:c.family,action:"CREATE",scope_id:q.source,parent_id:c.parent,subject_id:c.subject,ends_at:end.toISOString().replace(".000Z","Z"),kind:c.kind};
  const body={action:"PROFESSIONAL_DATA_ROOM_GRANT",scope_kind:"PROPERTY",scope_id:q.place,operation,risk:"HIGH",reason:c.reason};
  const target=z.object({kind:z.literal("PROPERTY"),id:z.literal(q.source),organisation_id:z.literal(member.org)});
  const local=policy.refine(p=>p.organisation_id===member.org);
  const check=checked(z.object({required:z.literal(true),policy:local,operation_digest:digest,scope:target}),
   await gateway(root+"/approval-policies/evaluate","POST",body,t,{...options,idempotencyKey:c.intent+"-evaluate"}));
  const result:GrantReview={id:check.policy.id,version:check.policy.version,digest:check.operation_digest,levels:check.policy.levels,room:room.record.title};
  if(!c.preview)return result;
  if(c.preview.id!==result.id||c.preview.version!==result.version||c.preview.digest!==result.digest)throw changed();
  const receipt=checked(z.object({version,operation_digest:z.literal(result.digest),approval:z.object({id,state:z.literal("PENDING"),deadline:stamp,
   requester_id:z.literal(member.account_id),scope:target,policy:local.refine(p=>p.id===result.id&&p.version===result.version)})}),
   await gateway(root+"/approvals","POST",body,t,{...options,idempotencyKey:c.intent}));
  return {...result,request:receipt.approval.id,deadline:receipt.approval.deadline};
 }
 if(action==="company-advice-create"){
  if(!write)throw deny();
  const c=create.parse(value);
  if(!valid(rule.kinds,c.kind))throw changed();
  const body:Record<string,unknown>={title:c.title,kind:c.kind,reason:c.reason};
  if(!q.parent)body.scope_id=q.place;
  else{
   const a=await get("professional_appointment",root+"/professional-appointments",q.parent);
   if(!valid(q.family==="data_room_grant"?["ACCEPTED","IN_PROGRESS","REPORT_SUBMITTED"]:["IN_PROGRESS","REPORT_SUBMITTED"],a.record.state))throw changed();
  }
  if(q.family==="professional_appointment"){
   if(!c.offering||!c.person||!c.purpose)throw changed();
   const card=checked(professionalOffering,await gateway(root+"/professional-services/offerings/"+c.offering,"GET",undefined,t));
   if(!card.accepting||card.id!==c.offering||!card.practitioners.some(p=>p.account_id===c.person&&p.profession===c.kind&&Date.parse(p.valid_until)>Date.now()))throw changed();
   body.counterparty_reference="professional-services-service:account:"+c.person;
   body.attributes={purpose:c.purpose};
  }
  if(q.family==="professional_finding"){
   if(!c.evidence.length)throw changed();
   body.evidence_refs=c.evidence;
  }
  if(q.family==="data_room_grant"){
   if(!c.ends||!c.approval||!c.subject||!c.purpose||Date.parse(c.ends)<=Date.now()||Date.parse(c.ends)>Date.now()+90*86400000)throw changed();
   const room=await get("data_room",root+"/data-rooms",c.subject);
   if(room.record.state!=="OPEN")throw changed();
   Object.assign(body,{subject_id:c.subject,ends_at:c.ends,approval_id:c.approval,attributes:{purpose:c.purpose}});
  }
  if(q.family==="due_diligence_item")body.subject_id=id.parse(c.subject);
  return checked(exact.refine(r=>r.state===rule.initial&&r.kind===c.kind&&r.title===c.title&&r.subject_id==body.subject_id&&
    (!body.approval_id||r.approval_id===body.approval_id)&&(!body.counterparty_reference||r.counterparty_reference===body.counterparty_reference)),
    await gateway(path,"POST",body,t,{...options,idempotencyKey:c.intent}));
 }
 const {record}=detail.loose().parse(value);
 const view=await get(q.family,path,record,q.parent),r=view.record;
 const separated=[r.last_actor_id,r.assigned_to].includes(member.account_id);
 const moves=Object.keys(rule.moves).filter(name=>{
  const move=ruleAt(q.family,name)!;
  return write&&move.frm.includes(r.state)&&!(move.distinct&&separated);
 });
 if(action==="company-advice-read")return {...view,moves,separated:write&&separated&&Object.values(rule.moves).some((m:Move)=>m.distinct&&m.frm.includes(r.state))};
 const c=change.parse(value),move=ruleAt(q.family,c.action);
 if(r.version!==c.version)throw changed();
 if(!move||!moves.includes(c.action))throw deny();
 if(move.reference&&!c.reference||move.evidence&&!c.evidence.length)throw changed();
 const body={version:r.version,action:c.action,reason:c.reason,external_reference:move.reference?c.reference:undefined,evidence_refs:move.evidence?c.evidence:undefined};
 return checked(exact.refine(v=>v.id===record&&v.version===r.version+1&&v.state===move.to),
  await gateway(path+"/"+record+"/transitions","POST",body,t,{...options,idempotencyKey:c.intent}));
}
