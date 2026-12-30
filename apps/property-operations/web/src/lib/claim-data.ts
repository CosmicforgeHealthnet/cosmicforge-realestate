import {z} from "zod";
import {id,workspaceSource,type Workspace} from "./contracts";
import {checked,gateway,GatewayError,prefix} from "./gateway";
import {identityData} from "./verification-data";

const base=prefix+"/property-claims";
const request=z.strictObject({workspaceId:id});
const target=request.extend({claimId:id});
const time=z.iso.datetime({offset:true});
const strings=z.array(z.string()).nullish();
const version=z.int().positive();
const common={
 title:z.string(),place:z.string(),is_unit:z.boolean(),buyer_kind:z.enum(["PERSON","COMPANY"]),buyer_name:z.string(),
 share_bps:z.int().min(1).max(10000),title_state:z.string(),missing:strings,
 facts:z.object({payment:z.string(),possession:z.string(),registration:z.string()}),
};
const candidate=z.object({...common,candidate_ref:id,consent_ref:id,expected_version:version,closed_at:time,
 registration_number:z.string(),joint:z.boolean()});
const claim=z.object({...common,id,state:z.string(),workspace_id:id,statement:z.string(),evidence:z.array(id).nullish(),
 contested:z.boolean(),reason_code:z.string(),decision_reason:z.string(),source_property_id:id.nullish(),origin:z.string(),
 next_actions:z.array(z.string()),notice:z.string(),expires_at:time,version,updated_at:time,
 history:z.array(z.object({action:z.string(),from_state:z.string(),to_state:z.string(),summary:z.string(),created_at:time})).optional()});
const sold=z.object({id,source_property_id:id,source_unit_id:id.nullish(),sale_id:id,title:z.string(),state:z.string(),can_contest:z.boolean(),version,updated_at:time});
const steps=["confirm","correct","withdraw","contest","object"];
const files=["claim-upload","claim-upload-complete","claim-file"];
export const claimActions=new Set(["claim-list","claim-detail","claim-sold","claim-candidates","claim-start",...steps.map(s=>"claim-"+s),...files]);
export type Candidate=z.infer<typeof candidate>;
export type PropertyClaim=z.infer<typeof claim>;
export type SoldClaim=z.infer<typeof sold>;
type Account=(path:string,method:string,body?:unknown,key?:string)=>Promise<unknown>;
const denied=()=>new GatewayError(403,"PERMISSION_DENIED");
const number=(value:string)=>value.replace(/[^A-Za-z0-9]/g,"").toUpperCase();

export async function claimData(action:string,value:unknown,w:Workspace,account:Account,token:()=>Promise<string>){
 const personal=w.kind==="INDIVIDUAL";
 if(w.role!==(personal?"OWNER":"REPRESENTATIVE"))throw denied();
 const bound=(row:PropertyClaim)=>row.workspace_id===w.id&&row.origin===(personal?"OWNER":"BUSINESS");
 const soldPath=prefix+"/workspaces/"+w.id+"/sold-claims";
 const soldList=z.object({items:z.array(sold)});
 const get=async(key:string)=>checked(claim.refine(r=>r.id===key&&bound(r)),await account(base+"/"+key,"GET"));
 if(files.includes(action)){
   const payload={...request.loose().parse(value)};
   const data=Object.fromEntries(Object.entries(payload).filter(([k])=>k!=="workspaceId"));
   return identityData(action.replace("claim-","identity-"),data,await token(),z.literal("PROPERTY_CLAIM"),"DOCUMENT");
 }
 if(action==="claim-list"){
   return checked(z.object({items:z.array(claim)}),await account(base,"GET")).items.filter(bound);
 }
 if(action==="claim-detail")return get(target.parse(value).claimId);
 if(action==="claim-sold")return checked(soldList,await account(soldPath,"GET")).items;
 if(action==="claim-candidates"||action==="claim-start"){
   let registration="";
   if(!personal){
     const sources=checked(z.object({items:z.array(workspaceSource)}),await account(prefix+"/workspaces/origins","GET"));
     const org=sources.items.find(v=>v.workspace_id===w.id&&v.origin==="BUSINESS"&&v.verified&&v.role===w.role)?.organisation_id;
     if(!org)throw denied();
     const grant=checked(z.object({organisation_id:z.literal(org),origin:z.literal("BUSINESS"),access_token:z.string().min(1)}),
       await account(prefix+"/auth/origin-access","POST",{origin:"BUSINESS",organisation_id:org}));
     const profile=checked(z.object({organisation_id:z.literal(org),registration_number:z.string(),state:z.string()}),
       await gateway("/api/v1/business/organisation","GET",undefined,grant.access_token));
     registration=number(profile.registration_number);
     if(!registration||profile.state!=="ACTIVE")throw denied();
   }
   const list=checked(z.object({items:z.array(candidate),waiting_at_marketplace:z.int().nonnegative()}),await account(base+"/candidates","GET"));
   const visible=list.items.filter(v=>personal?v.buyer_kind==="PERSON":v.buyer_kind==="COMPANY"&&number(v.registration_number)===registration);
   if(action==="claim-candidates")return {items:visible,waiting:personal?list.waiting_at_marketplace:undefined};
   const {intent,change}=request.extend({intent:id,change:z.strictObject({candidate_ref:id,consent_ref:id,expected_version:version})}).parse(value);
   if(!visible.some(v=>v.candidate_ref===change.candidate_ref&&v.consent_ref===change.consent_ref&&v.expected_version===change.expected_version))
     throw new GatewayError(409,"PURCHASE_NOT_AVAILABLE");
   return checked(claim.refine(bound),await account(base,"POST",{...change,workspace_id:w.id},intent));
 }
 const step=action.slice(6);
 if(!steps.includes(step))throw denied();
 const needsReason=["object","contest","correct"].includes(step);
 const {claimId,intent,change}=target.extend({intent:id,change:z.strictObject({
   version,statement:z.string().trim().min(needsReason?10:0).refine(v=>new TextEncoder().encode(v).length<=2000),
   evidence:z.array(id).max(20).refine(arr=>new Set(arr).size===arr.length),
 })}).parse(value);
 if(step==="object"){
   const previous=checked(soldList,await account(soldPath,"GET"));
   if(!previous.items.some(r=>r.id===claimId&&r.can_contest&&r.version===change.version))throw denied();
   return checked(soldList,await account(soldPath+"/"+claimId+"/contest","POST",change,intent)).items;
 }
 const current=await get(claimId);
 if(current.version!==change.version||!current.next_actions.includes(step))throw new GatewayError(409,"INVALID_TRANSITION");
 return checked(claim.refine(r=>r.id===claimId&&bound(r)),await account(base+"/"+claimId+"/"+step,"POST",change,intent));
}
