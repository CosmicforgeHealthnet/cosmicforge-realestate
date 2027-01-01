import {inventoryActions,companyInventory} from "./company-inventory";
import {policyOps,policyData} from "./policy-data";
import {employeeActions,employeeData} from "./staff-transition";
import {structureActions,structureData} from "./structure-data";
import {z} from "zod";
import {id,workspaceSource,type Workspace} from "./contracts";
import {checked,gateway,GatewayError,prefix} from "./gateway";

export const governanceActions=new Set([...inventoryActions,...policyOps,...employeeActions,...structureActions,"my-authority","approval-page","approval-detail","approval-update"]);
const stamp=z.iso.datetime({offset:true}), positive=z.number().int().positive(), natural=z.number().int().nonnegative();
const currency=z.string().regex(/^[A-Z]{3}$/);
const base=z.strictObject({workspaceId:id});
const grant=z.object({capability:z.string(),scope_kind:z.string(),scope_id:id,inherit:z.boolean(),deny:z.boolean(),
 effective_at:stamp,expires_at:stamp.nullish(),amount_limit_minor:natural.nullish(),currency:currency.nullish(),require_mfa:z.boolean()});
const staff=z.object({staff_id:id.optional(),account_id:id,status:z.literal("ACTIVE"),role_name:z.string(),grants:z.array(grant)});
const state=z.enum(["PENDING","DRAFT","APPROVED","REJECTED","CANCELLED","EXPIRED"]);
const snapshot=z.object({
 version:positive,
 approval:z.object({id,requester_id:id,state,level:natural,deadline:stamp,
   scope:z.object({organisation_id:id,kind:z.string(),id}),
   policy:z.object({id,organisation_id:id,version:positive,risk:z.string(),action:z.string(),distinct_across_levels:z.boolean(),
    levels:z.array(z.object({capability:z.string(),count:positive,require_mfa:z.boolean()})).min(1)}),
   decisions:z.array(z.object({id,actor_id:id,reason:z.string(),at:stamp,outcome:z.string(),level:natural,evidence:z.array(id).nullish()})).nullish()
 })
});
const row=snapshot.extend({operation_digest:z.string().min(1)});
const detail=row.extend({context:z.object({operation:z.record(z.string(),z.json()),reason:z.string(),amount_minor:natural.nullish(),currency:currency.nullish(),channel:z.string().nullish()})
 .refine(c=>c.amount_minor==null||!!c.currency)});
const action=z.enum(["submit","cancel","approve","reject"]);
const lookup=base.extend({reference:id});
const update=lookup.extend({version:positive,digest:z.string(),level:natural,choice:action,intent:id,
 reason:z.string().trim().min(3).max(2000),evidence:z.array(id).max(20)});
export type Authority=z.infer<typeof staff>&{org:string;read:boolean};
export type ApprovalPage={items:z.infer<typeof row>[];next:number|null};
export type Choice=z.infer<typeof action>;
export type Review=z.infer<typeof detail>&{choices:Choice[]};

function allowed(member:Authority,data:z.infer<typeof detail>):Choice[]{
 const a=data.approval;
 if(Date.parse(a.deadline)<=Date.now()||!["PENDING","DRAFT"].includes(a.state))return [];
 const can=(code:string)=>{
   const matches=member.grants.filter(g=>g.capability===code&&(
     (g.scope_kind===a.scope.kind&&g.scope_id===a.scope.id)||
     (g.inherit&&g.scope_kind==="COMPANY"&&g.scope_id===member.org)));
   return !matches.some(g=>g.deny)&&matches.some(g=>g.amount_limit_minor==null||
     (data.context.amount_minor!=null&&data.context.currency===g.currency&&data.context.amount_minor<=g.amount_limit_minor));
 };
 if(a.requester_id===member.account_id)return !can("approvals:create")?[]:a.state==="PENDING"?["cancel"]:["submit","cancel"];
 if(a.state!=="PENDING"||a.decisions?.some(d=>d.actor_id===member.account_id&&(a.policy.distinct_across_levels||d.level===a.level)))return [];
 const current=a.policy.levels[a.level];
 return current&&can("approvals:decide")&&can(current.capability)?["approve","reject"]:[];
}

export async function governance(operation:string,value:unknown,scope:{workspace:Workspace;access_token:string},
 account:(path:string,method:string,data?:unknown)=>Promise<unknown>){
 const deny=()=>new GatewayError(403,"PERMISSION_DENIED");
 const conflict=()=>new GatewayError(409,"VERSION_CONFLICT");
 const w=scope.workspace;
 if(w.kind!=="BUSINESS")throw deny();
 const sources=checked(z.object({items:z.array(workspaceSource)}),await account(prefix+"/workspaces/origins","GET"));
 const matches=sources.items.filter(s=>s.origin==="BUSINESS"&&s.workspace_id===w.id&&s.verified&&s.role===w.role);
 const org=matches[0]?.organisation_id;
 if(!org||matches.length!==1)throw deny();
 const proof=checked(z.object({access_token:z.string().min(1),origin:z.literal("BUSINESS"),organisation_id:z.literal(org)}),
   await account(prefix+"/auth/origin-access","POST",{origin:"BUSINESS",organisation_id:org}));
 const record=checked(staff,await gateway("/api/v1/business/staff/me","GET",undefined,proof.access_token));
 const now=Date.now();
 const grants=record.grants.filter(g=>Date.parse(g.effective_at)<=now&&(!g.expires_at||Date.parse(g.expires_at)>now));
 const member={...record,org,grants,read:grants.some(g=>!g.deny&&g.capability==="approvals:read")};
 if(operation==="my-authority"){base.parse(value);return member;}
 if(inventoryActions.has(operation))return companyInventory(operation,value,member,proof.access_token);
 if(policyOps.has(operation))return policyData(operation,value,member,scope.access_token,proof.access_token);
 if(employeeActions.has(operation))return employeeData(operation,value,member,proof.access_token);
 if(structureActions.has(operation))return structureData(operation,value,member,proof.access_token);
 if(!member.read)throw deny();
 const root=prefix+"/business/approvals";
 const get=(suffix:string)=>gateway(root+suffix,"GET",undefined,scope.access_token);
 const valid=(r:z.infer<typeof snapshot>)=>r.approval.scope.organisation_id===org&&r.approval.policy.organisation_id===org&&
  (r.approval.scope.kind!=="COMPANY"||r.approval.scope.id===org)&&r.approval.level<=r.approval.policy.levels.length;
 if(operation==="approval-page"){
   const {filter,offset}=base.extend({filter:state,offset:natural}).parse(value);
   const p=checked(z.object({items:z.array(row.refine(r=>valid(r)&&r.approval.state===filter)).max(20),
     limit:z.literal(20),offset:z.literal(offset),next_offset:natural.min(offset).max(offset+20)}).refine(p=>p.next_offset>=offset+p.items.length),
     await get("?limit=20&offset="+offset+"&state="+filter));
   return {items:p.items,next:p.next_offset===offset+20?p.next_offset:null};
 }
 const {reference}=lookup.strip().parse(value);
 const current=checked(detail.refine(r=>valid(r)&&r.approval.id===reference),await get("/"+reference));
 const choices=allowed(member,current);
 if(operation==="approval-detail"){lookup.parse(value);return {...current,choices};}
 const cmd=update.parse(value);
 if(cmd.version!==current.version||cmd.digest!==current.operation_digest||cmd.level!==current.approval.level)throw conflict();
 if(!choices.includes(cmd.choice))throw deny();
 const vote=cmd.choice==="approve"||cmd.choice==="reject";
 if(!vote&&cmd.evidence.length)throw conflict();
 const result=await gateway(root+"/"+reference+"/"+(vote?"decision":cmd.choice),"POST",
  {version:cmd.version,reason:cmd.reason,...(vote?{level:cmd.level,outcome:cmd.choice==="approve"?"APPROVED":"REJECTED",evidence:cmd.evidence}:{})},
  scope.access_token,{idempotencyKey:cmd.intent});
 return checked(snapshot.refine(r=>valid(r)&&r.approval.id===reference&&r.version>cmd.version),result);
}
