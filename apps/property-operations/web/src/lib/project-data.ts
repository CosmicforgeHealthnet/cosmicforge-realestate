import {paymentActions,paymentData} from "./project-payments";
import {handoverActions,handoverData} from "./site-handover";
import {z} from "zod";
import {id,type Workspace} from "./contracts";
import {checked,gateway,GatewayError,prefix} from "./gateway";
import {governance,type Authority} from "./governance";
import {permits} from "./customer-data";

const revision=z.int().positive(), amount=revision.max(9000000000000000), digest=z.string().regex(/^[a-f0-9]{64}$/);
const instant=z.iso.datetime({offset:true}), currency=z.literal("NGN");
const scopeText=z.string().trim().min(3).refine(t=>Buffer.byteLength(t)<=1500);
const proposal=z.object({contractor_account_id:id,inspector_account_id:id,contractor_company_id:id.optional(),
 design_appointment_id:id.optional(),scope:scopeText,budget_minor:amount,currency,expires_at:instant});
const grant=proposal.extend({id,source_domain:z.enum(["individual-owner","business-operations"]),property_id:id,
 project_id:id,contract_id:id,approval_id:z.union([id,z.literal("00000000-0000-0000-0000-000000000000")]),
 state:z.enum(["PENDING","APPROVED","REVOKED"]),version:revision,digest,design_digest:digest.optional()});
const equipment=z.object({equipment_id:id,listing_version:revision,starts_at:instant,deadline:instant,
 rental_deposit_minor:z.int().nonnegative(),rental_tax_minor:z.int().nonnegative()});
const line=z.object({id,kind:z.string(),type_id:id,specification:z.string(),quantity:z.string(),unit:z.string(),ceiling_minor:amount,
 invoice_required:z.boolean().optional(),equipment:equipment.optional()});
const schedule=z.object({grant,boq_version:revision,digest,lines:z.array(line).min(1).max(100),variation:z.object({previous_digest:digest,reason:z.string()}).optional()});
const base=z.strictObject({workspaceId:id}),place=base.extend({propertyId:id,sourceId:id}),read=place.extend({reference:id});
const create=place.extend({intent:id,proposal:proposal.strict().extend({design_report_id:id.optional(),budget_id:id.optional(),budget_line_no:revision.optional()})});
const decide=read.extend({intent:id,version:revision,digest,reason:z.string().trim().min(3).refine(t=>Buffer.byteLength(t)<=1000),approval_id:id.optional()});
export type ProjectGrant=z.infer<typeof grant>;
export type Schedule=z.infer<typeof schedule>;
export type ProjectPlace={name?:string;source_property_id:string;property_id?:string;create:boolean;decide:boolean;actor?:string;care:boolean;link:boolean;report:boolean};
export type ProjectPage={items:ProjectPlace[];next_cursor?:string};
export const projectActions=new Set([...paymentActions,...handoverActions,"project-places","project-propose","project-read","project-approve","project-revoke","project-schedule","project-accept-schedule"]);
export async function projectData(action:string,value:unknown,scope:{workspace:Workspace;access_token:string},
 account:(path:string,method:string,data?:unknown)=>Promise<unknown>){
 const w=scope.workspace,token=scope.access_token;
 const member=w.kind==="BUSINESS"?await governance("my-authority",{workspaceId:w.id},scope,account) as Authority:null;
 const deny=()=>new GatewayError(403,"PERMISSION_DENIED");
 const finance=(right:string)=>{
   if(!member)return w.role==="OWNER";
   const applicable=member.grants.filter(g=>g.capability==="finance:"+right&&g.scope_kind==="COMPANY"&&g.scope_id===member.org);
   return !applicable.some(g=>g.deny)&&applicable.some(g=>g.amount_limit_minor==null);
 };
 if(!finance("read")||!permits(member,"projects:read"))throw deny();
 const write=(source:string,right:string)=>finance(right)&&permits(member,"projects:write",source);
 const care=(source:string,right:string)=>["projects","housekeeping","maintenance"].every(area=>permits(member,area+":"+right,source));
 if(action==="project-places"){
   const {after}=base.extend({after:id.optional()}).parse(value);
   const item=z.object({origin:z.literal(member?"BUSINESS":"OWNER"),name:z.string().optional(),property_id:id.optional(),source_property_id:id});
   const page=checked(z.object({items:z.array(item).max(50),next_cursor:id.optional()}).refine(p=>!p.next_cursor||p.next_cursor!==after&&p.next_cursor===p.items.at(-1)?.source_property_id),
    await gateway(prefix+"/workspaces/"+w.id+"/properties/origins"+(after?"?after="+after:""),"GET",undefined,token));
   return {...page,items:page.items.filter(p=>permits(member,"projects:read",p.source_property_id)).map(p=>({...p,
    name:w.role==="STAFF"?undefined:p.name,actor:member?.account_id,create:write(p.source_property_id,"write"),decide:write(p.source_property_id,"approve"),
    report:permits(member,"projects:write",p.source_property_id),care:care(p.source_property_id,"read"),link:care(p.source_property_id,"read")&&care(p.source_property_id,"write")}))};
 }
 const {propertyId,sourceId}=place.strip().parse(value);
 if(!permits(member,"projects:read",sourceId))throw deny();
 const url=prefix+(member?"/business":"/personal")+"/project-authorizations";
 const request=(suffix:string,data?:object,intent?:string)=>gateway(url+suffix,data?"POST":"GET",data,token,{canonicalProperty:propertyId,idempotencyKey:intent});
 if(paymentActions.has(action)){
  if(!["project-payables","project-status","project-refund"].includes(action)&&!write(sourceId,"write"))throw deny();
  return paymentData(action,value,member?.org,request);
 }
 if(handoverActions.has(action)){
  if(action==="project-close"&&!write(sourceId,"approve")||action==="project-defect"&&!permits(member,"projects:write",sourceId)||
    (action==="project-care"||action==="project-link")&&!care(sourceId,"read")||action==="project-link"&&!care(sourceId,"write"))throw deny();
  return handoverData(action,value,!!member,request);
 }
 const bound=(g:ProjectGrant)=>g.property_id===sourceId&&g.source_domain===(member?"business-operations":"individual-owner")&&
   g.contractor_account_id!==g.inspector_account_id&&!!g.design_appointment_id===!!g.design_digest;
 if(action==="project-propose"){
   if(!write(sourceId,"write"))throw deny();
   const {intent,proposal:p}=create.parse(value);
   if(!!member!==!!p.budget_id||!!member!==!!p.budget_line_no||!!p.design_appointment_id!==!!p.design_report_id||
     Date.parse(p.expires_at)<=Date.now()||new Set([p.contractor_account_id,p.inspector_account_id,p.contractor_company_id]).size!==3)
     throw new GatewayError(422,"INVALID_PROJECT");
   return checked(grant.refine(g=>bound(g)&&g.state==="PENDING"&&g.version===1&&g.budget_minor===p.budget_minor&&g.scope===p.scope&&
     g.contractor_account_id===p.contractor_account_id&&g.inspector_account_id===p.inspector_account_id&&g.contractor_company_id===p.contractor_company_id&&
     g.design_appointment_id===p.design_appointment_id&&Date.parse(g.expires_at)===Date.parse(p.expires_at)),await request("",{...p,property_id:propertyId},intent));
 }
 const {reference}=read.strip().parse(value);
 const route="/"+reference;
 const match=(g:ProjectGrant)=>bound(g)&&g.id===reference;
 const matches=(s:Schedule)=>match(s.grant)&&s.grant.state==="APPROVED"&&
  s.lines.reduce((a,l)=>a+l.ceiling_minor,0)<=s.grant.budget_minor&&new Set(s.lines.map(l=>l.id)).size===s.lines.length;
 if(action==="project-read"||action==="project-schedule"){
   read.parse(value);
   return action==="project-read"?checked(grant.refine(match),await request(route)):checked(schedule.refine(matches),await request(route+"/schedule"));
 }
 if(!write(sourceId,"approve"))throw deny();
 const {intent,version,digest:hash,reason,approval_id}=decide.parse(value);
 const revoke=action==="project-revoke";
 if(!!approval_id!==(!!member&&!revoke))throw deny();
 const command={version,digest:hash,reason,approval_id};
 if(action==="project-accept-schedule")return checked(schedule.refine(s=>matches(s)&&s.boq_version===version&&s.digest===hash),await request(route+"/schedule",command,intent));
 if(!revoke&&action!=="project-approve")throw deny();
 return checked(grant.refine(g=>match(g)&&g.version===version+1&&g.state===(revoke?"REVOKED":"APPROVED")&&(!approval_id||g.approval_id===approval_id)),
  await request(route+(revoke?"/revoke":"/approve"),command,intent));
}
