import {z} from "zod";
import {id,type Workspace} from "./contracts";
import {checked,gateway,GatewayError,prefix} from "./gateway";
import {governance,type Authority} from "./governance";
import {permits,safeAttachment} from "./customer-data";
import {identityData} from "./verification-data";
import {readSignedReport} from "./delivered-reports";

const stamp=z.iso.datetime({offset:true}),rev=z.int().positive(),str=z.string(),yes=z.boolean();
const origin=z.enum(["individual-owner","business-operations"]);
const audience=z.enum(["OWNER","BUYER","PUBLIC"]);
const service=z.enum(["marketplace","professional-services","property-manager"]);
const place=z.object({origin:z.enum(["OWNER","BUSINESS"]),source_property_id:id,property_id:id.optional(),name:str.optional()});
const component=z.object({id,source:origin,property_ref:id,state:str,version:rev});
const entry=component.extend({report_id:id,manifest_digest:str.regex(/^[0-9a-f]{64}$/),revision:rev,kind:str,title:str,public_summary:str,
  visibility:audience,standing:str,issuer:str,signed_at:stamp.nullable(),valid_until:stamp.nullable(),verified:yes,consented:yes});
const grant=z.object({id,source:origin,property_id:id,grantee_id:id,grantee_domain:service,purpose:str,expires_at:stamp,ended_at:stamp.nullable(),end_reason:str,created_at:stamp});
const check=z.object({code:str,outcome:str,method:str});
const review=z.object({id,source_domain:origin,property_id:id,state:str,intended_use:str,evidence:z.array(id),note:str,checks:z.array(check).nullish(),
 signals:z.array(z.object({code:str})).nullish(),limitations:str,reason:str,created_at:stamp,valid_until:stamp.nullish()});
const issue=z.object({id,category:str,state:str,notice:str,answer:str,held:yes,can_answer:yes,can_appeal:yes,version:rev,updated_at:stamp});
const paper=z.object({id,kind:str,title:str,standing:str,given_at:stamp});
const unit=z.object({code:str,name:str,kind:str,floor:z.union([str,z.number()]).nullish(),bedrooms:z.int().nullish(),area_sqm:z.union([str,z.number()]).nullish(),record_id:id.nullish()});
const warranty=z.object({warranty_id:str.nullish(),terms:str.nullish(),starts_at:str.nullish(),ends_at:str.nullish()});
const line=z.object({id,title:str.nullish(),units:z.array(unit).optional(),papers:z.array(paper).optional(),warranties:z.array(warranty).optional(),status:str.optional(),claim_type:str.optional(),verified_at:stamp.nullish(),expires_at:stamp.nullish(),
 case_type:str.optional(),completed_at:stamp.nullish(),parcel_ref:str.nullish(),title_type:str.nullish(),zoning:str.nullish(),
 category:str.nullish(),accepted_at:stamp.nullish(),asset_type:str.nullish(),kind:str.nullish(),state:str.nullish(),ends_at:stamp.nullish(),scope:str.nullish(),project_id:id.optional()});
const history=z.array(line).optional();
export type ConstructionHistory=z.infer<typeof line>;
const view=z.object({source:origin,property_id:id,audience:z.literal("OWNER"),notice:str,synced_at:stamp.nullable(),
 sections:z.object({known:z.literal(true),ownership_verified:yes,completed_maintenance:z.int().nonnegative(),
 ownership:history,transfers:history,parcels:history,equipment:history,maintenance:history,insurance:history,construction:history}),
 components:z.array(entry),legal_review:z.object({intended_use:str,notice:str,valid_until:stamp,limitations:str,checks:z.array(check).nullish()}).nullish()});
export type PassportPlace=z.infer<typeof place>&{property:boolean;content:boolean};
export type PassportPage={items:PassportPlace[];next_cursor?:string};
export type Entry=z.infer<typeof entry>;
export type PassportData={write:boolean}&(
 {tab:"overview";mayDownload:boolean;view:z.infer<typeof view>}|{tab:"offers";items:Entry[]}|{tab:"grants";items:z.infer<typeof grant>[]}
 |{tab:"legal-reviews";items:z.infer<typeof review>[]}|{tab:"cases";items:z.infer<typeof issue>[]});
const base=z.strictObject({workspaceId:id});
const target=base.extend({propertyId:id,sourceId:id});
const input=target.extend({intent:id});
const evidence=z.array(id).max(20).refine(v=>new Set(v).size===v.length);
const text=(min:number,max:number)=>str.trim().min(min).refine(t=>Buffer.byteLength(t)<=max);
const tabs=z.enum(["overview","offers","grants","legal-reviews","cases"]);
const upload=["passport-upload","passport-upload-complete","passport-file"];
export const passportActions=new Set(["report-consents","report-consent",...upload,"passport-places","passport-read","passport-construction","passport-report","passport-decide","passport-share","passport-end","passport-review","passport-answer"]);

export async function passportData(action:string,value:unknown,scope:{workspace:Workspace;access_token:string},
 account:(path:string,method:string,data?:unknown)=>Promise<unknown>){
 const w=scope.workspace,token=scope.access_token;
 const member=w.kind==="BUSINESS"?await governance("my-authority",{workspaceId:w.id},scope,account) as Authority:null;
 const deny=()=>new GatewayError(403,"PERMISSION_DENIED");
 if(!member&&w.role!=="OWNER")throw deny();
 if(action==="report-consent"||action==="report-consents")return professionalConsent(action,value,member,token);
 if(action==="passport-places"){
   if(!permits(member,"property:read")&&!permits(member,"content:read"))throw deny();
   const {after}=base.extend({after:id.optional()}).parse(value);
   const p=checked(z.object({items:z.array(place.refine(s=>s.origin===(member?"BUSINESS":"OWNER"))).max(50),next_cursor:id.optional()})
     .refine(p=>!p.next_cursor||p.next_cursor!==after&&p.next_cursor===p.items.at(-1)?.source_property_id),
     await gateway(prefix+"/workspaces/"+w.id+"/properties/origins"+(after?"?after="+after:""),"GET",undefined,token));
   return {...p,items:p.items.map(r=>({...r,name:w.role==="STAFF"?undefined:r.name,
     property:permits(member,"property:read",r.source_property_id),content:permits(member,"content:read",r.source_property_id)})).filter(r=>r.content||r.property)};
 }
 const {propertyId,sourceId}=target.strip().parse(value);
 const tab=action==="passport-read"?target.extend({tab:tabs}).parse(value).tab:undefined;
 const category=upload.includes(action)||tab==="legal-reviews"||tab==="cases"||action==="passport-review"||action==="passport-answer"?"content":"property";
 const write=permits(member,category+":write",sourceId);
 if(!permits(member,category+":read",sourceId)||(!tab&&action!=="passport-report"&&action!=="passport-construction"&&!write))throw deny();
 const source=member?"business-operations":"individual-owner";
 const url=prefix+(member?"/business":"/personal")+"/properties/"+propertyId+"/passport";
 const get=(route:string)=>gateway(url+route,"GET",undefined,token,{canonicalProperty:propertyId});
 const post=(route:string,data:object,intent:string)=>gateway(url+route,"POST",data,token,{idempotencyKey:intent,canonicalProperty:propertyId});
 const bound=grant.refine(g=>g.source===source&&g.property_id===sourceId);
 const legal=review.refine(r=>r.source_domain===source&&r.property_id===sourceId);
 const matches=(e:z.infer<typeof component>)=>e.source===source&&e.property_ref===sourceId;
 if(upload.includes(action)){
   const origin=member?"BUSINESS":"OWNER";
   const proof=checked(z.object({access_token:z.string().min(1),origin:z.literal(origin),organisation_id:id.optional()}),
     await account(prefix+"/auth/origin-access","POST",{origin,organisation_id:member?.org}));
   if(proof.organisation_id!==member?.org)throw deny();
   const data=Object.fromEntries(Object.entries(target.loose().parse(value)).filter(([k])=>!(k in target.shape)));
   return identityData(action.replace("passport-","identity-"),data,proof.access_token,z.literal("PASSPORT_EVIDENCE"));
 }
 if(tab==="overview"||action==="passport-construction"){
   const mayDownload=permits(member,"pms:read",sourceId);
   if(!mayDownload&&action==="passport-construction")throw deny();
   const passport=checked(view.refine(r=>r.source===source&&r.property_id===sourceId&&r.components.every(matches)),await get(""));
   if(tab==="overview")return {tab,write,mayDownload,view:passport};
   const {projectId,fileId}=target.extend({projectId:id,fileId:id}).parse(value);
   if(!passport.sections.construction?.some(v=>v.id===projectId&&v.papers?.some(f=>f.id===fileId)))throw deny();
   return safeAttachment(await gateway(prefix+"/workspaces/"+w.id+"/construction-files/"+fileId,"GET",undefined,token));
 }
 if(tab==="offers")return {tab,write,...checked(z.object({items:z.array(entry.refine(e=>matches(e)&&e.state==="PROPOSED")).max(200).nullable().transform(r=>r??[])}),await get("/offers"))};
 if(tab==="grants")return {tab,write,...checked(z.object({items:z.array(bound).max(200)}),await get("/grants"))};
 if(tab==="legal-reviews")return {tab,write,...checked(z.object({items:z.array(legal).max(50)}),await get("/legal-reviews"))};
 if(tab==="cases")return {tab,write,...checked(z.object({items:z.array(issue).max(50)}),await get("/cases"))};
 if(action==="passport-report"){
   const {componentId,reportId,digest}=target.extend({componentId:id,reportId:id,digest:str.regex(/^[0-9a-f]{64}$/)}).parse(value);
   const result=readSignedReport(await get("/components/"+componentId+"/report"),{reportId,digest});
   if(result.content.mandate.property_ref!==sourceId)throw new GatewayError(409,"REPORT_CHANGED");
   return result;
 }
 if(action==="passport-share"){
   const {intent,grantee_domain,grantee_id,purpose,expires_at}=input.extend({grantee_domain:service,grantee_id:id,purpose:text(5,300),expires_at:stamp.refine(t=>Date.parse(t)>Date.now()&&Date.parse(t)<=Date.now()+90*86400000)}).parse(value);
   return checked(bound.refine(g=>g.grantee_id===grantee_id&&g.grantee_domain===grantee_domain&&!g.ended_at&&g.purpose===purpose&&Date.parse(g.expires_at)===Date.parse(expires_at)),
     await post("/grants",{grantee_domain,grantee_id,purpose,expires_at},intent));
 }
 if(action==="passport-end"){
   const {intent,grantId}=input.extend({grantId:id}).parse(value);
   return checked(bound.refine(g=>g.id===grantId&&!!g.ended_at),await post("/grants/"+grantId+"/revoke",{},intent));
 }
 if(action==="passport-review"){
   const {intent,intended_use,note,evidence:files}=input.extend({intended_use:z.enum(["RENT","LEASE","SALE","SHORT_LET","OFF_PLAN"]),note:text(0,2000),evidence:evidence.refine(v=>v.length>0)}).parse(value);
   return checked(legal.refine(r=>r.intended_use===intended_use),await post("/legal-reviews",{intended_use,note,evidence:files},intent));
 }
 if(action==="passport-answer"){
   const {intent,caseId,version,answer,evidence:files}=input.extend({caseId:id,version:rev,answer:text(10,2000),evidence}).parse(value);
   return checked(issue.refine(i=>i.id===caseId&&i.version===version+1),await post("/cases/"+caseId+"/answer",{answer,version,evidence:files},intent));
 }
 if(action==="passport-decide"){
   const {intent,componentId,version,decision,visibility,reason}=input.extend({componentId:id,version:rev,decision:z.enum(["ACCEPT","REJECT","REVOKE"]),visibility:audience.optional(),reason:text(5,1000)}).refine(r=>(r.decision==="ACCEPT")===!!r.visibility).parse(value);
   return checked(component.refine(c=>matches(c)&&c.id===componentId&&c.version>version&&c.state===({ACCEPT:"ACCEPTED",REJECT:"REJECTED",REVOKE:"REVOKED"})[decision]),
     await post("/components/"+componentId+"/decide",{action:decision,version,visibility,reason},intent));
 }
 throw deny();
}
const proposal=z.object({id,version:rev,state:str,source:origin,property_ref:id,mandate_id:id,report_id:id,kind:str,title:str,public_summary:str,
  visibility:audience,standing:str,consented_at:stamp.nullish(),end_reason:str,manifest_digest:str.regex(/^[0-9a-f]{64}$/)});
export type ReportProposal=z.infer<typeof proposal>;
export type ProposalPage={items:ReportProposal[];write:boolean;next_cursor:string|null};
async function professionalConsent(action:string,value:unknown,member:Authority|null,token:string){
 const can=(code:string)=>{
  if(!member)return true;
  const list=member.grants.filter(g=>g.capability===code&&g.scope_kind==="COMPANY"&&g.scope_id===member.org);
  return list.some(g=>!g.deny&&g.amount_limit_minor==null)&&!list.some(g=>g.deny);
 };
 const write=can("professional:write");
 if(!can("professional:read")||!write&&action==="report-consent")throw new GatewayError(403,"PERMISSION_DENIED");
 const path=prefix+(member?"/business":"/personal")+"/professional-services/passport-consents";
 if(action==="report-consents"){
  const {cursor}=base.extend({cursor:str.min(1).max(512).optional()}).parse(value);
  const query=new URLSearchParams({limit:"20"});
  if(cursor)query.set("cursor",cursor);
  const result=checked(z.object({items:z.array(proposal).max(20),next_cursor:str.nullable()}).refine(r=>!r.next_cursor||r.next_cursor!==cursor),await gateway(path+"?"+query,"GET",undefined,token));
  return {...result,write};
 }
 const {item,allow,intent}=base.extend({item:proposal,allow:yes,intent:id}).parse(value);
 if(allow?(item.state!=="PROPOSED"||item.consented_at):!["PROPOSED","ACCEPTED"].includes(item.state))throw new GatewayError(409,"VERSION_CONFLICT");
 const state=allow?"PROPOSED":item.state==="ACCEPTED"?"WITHDRAWN":"REJECTED";
 return checked(proposal.refine(row=>row.id===item.id&&row.source===item.source&&row.mandate_id===item.mandate_id&&row.property_ref===item.property_ref&&
   row.report_id===item.report_id&&row.manifest_digest===item.manifest_digest&&row.version===item.version+1&&row.state===state&&(!allow||!!row.consented_at)),
   await gateway(path+"/"+item.id,"POST",{version:item.version,allow},token,{idempotencyKey:intent}));
}
