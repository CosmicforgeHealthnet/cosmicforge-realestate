import {z} from "zod";
import type {Authority} from "./governance";
import {checked,gateway,GatewayError,prefix} from "./gateway";
import {id} from "./contracts";
import {policyActions} from "./approval-actions";

const positive=z.int().positive(),time=z.iso.datetime({offset:true}),currency=z.string().regex(/^[A-Z]{3}$/);
const base=z.strictObject({workspaceId:id}),read=base.extend({reference:id});
const level=z.strictObject({capability:z.string().regex(/^[a-z][a-z0-9_]*:[a-z0-9_]+$/),count:positive.max(20),require_mfa:z.boolean()});
const definition=z.object({action:z.string(),risk:z.enum(["LOW","MEDIUM","HIGH","CRITICAL"]),levels:z.array(level).min(1).max(10),
 channel:z.string().optional(),threshold_minor:z.int().nonnegative().optional(),currency:currency.optional(),
 actor_role_key:id.optional(),effective_at:time,expires_at:time.optional()});
const scope=z.object({kind:z.string(),id,organisation_id:id});
const policy=definition.extend({id,scope,organisation_id:id,version:positive,active:z.boolean(),separation_of_duties:z.boolean(),distinct_across_levels:z.boolean()});
const saved=z.object({policy,policy_key:id});
const command=definition.omit({effective_at:true}).extend({scope_kind:z.enum(["COMPANY","REGION","BRANCH","DEPARTMENT","TEAM","PORTFOLIO","PROPERTY","DEVELOPMENT","UNIT","FACILITY","DEVELOPMENT_PHASE","PARCEL","BUILDING","BLOCK","FLOOR","ROOM_TYPE","ROOM","COMMON_AREA","ASSET"]),
 scope_id:z.uuidv7(),effective_at:time.optional(),risk:z.enum(["HIGH","CRITICAL"]),channel:z.string().trim().max(64).optional()}).strict()
 .refine(v=>Object.hasOwn(policyActions,v.action)&&v.levels.every(l=>l.require_mfa)&&
 (!policyActions[v.action]||v.levels.some(l=>l.capability===policyActions[v.action]))&&
 (v.threshold_minor==null)===(!v.currency)&&(!v.expires_at||Date.parse(v.expires_at)>(v.effective_at?Date.parse(v.effective_at):Date.now())));
export type CompanyPolicy=z.infer<typeof saved>;
export type PolicyPage={items:CompanyPolicy[];offset:number;limit:number};
export const policyOps=new Set(["policy-list","policy-detail","policy-save","policy-status"]);

export async function policyData(action:string,value:unknown,m:Authority,bearer:string,originToken:string){
 const deny=()=>new GatewayError(403,"PERMISSION_DENIED"),changed=()=>new GatewayError(409,"VERSION_CONFLICT");
 const bound=saved.refine(({policy:p})=>p.organisation_id===m.org&&p.scope.organisation_id===m.org&&
   (p.scope.kind!=="COMPANY"||p.scope.id===m.org)&&(p.threshold_minor==null||!!p.currency));
 if(!m.grants.some(g=>g.capability==="policies:read"&&!g.deny))throw deny();
 const root=prefix+"/business/approval-policies";
 if(action==="policy-list"){
   const {offset}=base.extend({offset:z.int().nonnegative()}).parse(value);
   return checked(z.object({items:z.array(bound).max(25),limit:z.literal(25),offset:z.literal(offset)}),
     await gateway(root+"?limit=25&offset="+offset,"GET",undefined,bearer));
 }
 const fetchPolicy=async(id:string)=>checked(bound.refine(r=>r.policy.id===id),await gateway(root+"/"+id,"GET",undefined,bearer));
 if(action==="policy-detail")return fetchPolicy(read.parse(value).reference);
 const writable=(kind:string,target:string)=>{
  const candidates=m.grants.filter(g=>g.capability==="policies:write"&&
    (g.scope_kind===kind&&g.scope_id===target||g.scope_kind==="COMPANY"&&g.scope_id===m.org&&g.inherit));
  return candidates.some(g=>!g.deny&&g.amount_limit_minor==null)&&!candidates.some(g=>g.deny);
 };
 if(action==="policy-status"){
   const {reference,active,version,intent}=read.extend({active:z.boolean(),version:positive,intent:id}).parse(value);
   if(!writable("COMPANY",m.org))throw deny();
   const old=await fetchPolicy(reference);
   if(old.policy.version!==version||old.policy.active===active)throw changed();
   checked(z.object({policy_id:z.literal(reference),active:z.literal(active)}),
    await gateway(root+"/"+reference+"/activation","POST",{active,version},bearer,{idempotencyKey:intent}));
   return fetchPolicy(reference);
 }
 const {reference,version,input,intent}=base.extend({reference:id.optional(),version:positive.optional(),input:command,intent:id}).parse(value);
 if(!writable(input.scope_kind,input.scope_id)||input.scope_kind==="COMPANY"&&input.scope_id!==m.org)throw deny();
 const previous=reference?await fetchPolicy(reference):null;
 if(previous?.policy.version!==version||previous&&(previous.policy.scope.kind!==input.scope_kind||previous.policy.scope.id!==input.scope_id||previous.policy.action!==input.action))throw changed();
 // Stored policy scopes contain company origin IDs. Only these four kinds
 // can be passed through unchanged by the canonical workspace adapter.
 const canonical=["COMPANY","BRANCH","DEPARTMENT","TEAM"].includes(input.scope_kind);
 const path=(canonical?root:"/api/v1/business/approval-policies")+(reference?"/"+reference:"");
 const result=await gateway(path,reference?"PATCH":"POST",{...input,version},canonical?bearer:originToken,{idempotencyKey:intent});
 return checked(bound.refine(({policy:p,policy_key:key})=>p.scope.kind===input.scope_kind&&p.scope.id===input.scope_id&&p.action===input.action&&
   p.version===(version??0)+1&&p.active&&p.separation_of_duties&&p.distinct_across_levels&&p.levels.every(l=>l.require_mfa)&&
   (!previous||key===previous.policy_key)),result);
}
