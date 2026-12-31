import {z} from "zod";
import {checked,gateway,GatewayError,prefix} from "./gateway";
import {id} from "./contracts";
import type {Authority} from "./governance";
import type {Tender} from "./tender";
import type {SupplyOrder} from "./supply-data";

const digest=z.string().regex(/^[a-f0-9]{64}$/),version=z.int().positive();
const context=z.strictObject({workspaceId:id,sourceId:id,reference:id,digest,version,reason:z.string().trim().min(3).max(2000),intent:id,
  decision:z.enum(["AUTHORIZE","ACCEPT_QUOTE","PUBLISH"])});
const preview=context.extend({policyId:id,policyVersion:version,operationDigest:digest});
const target=z.object({organisation_id:id,kind:z.literal("COMPANY"),id});
const policy=z.object({id,organisation_id:id,action:z.literal("COMMERCIAL_EXPENSE_APPROVAL"),version,risk:z.literal("HIGH"),
  distinct_across_levels:z.literal(true),separation_of_duties:z.literal(true),
  levels:z.array(z.object({capability:z.string(),count:version,require_mfa:z.literal(true)})).min(1).max(10)})
  .refine(p=>p.levels.some(l=>l.capability==="finance:approve"));
const evaluation=z.object({required:z.literal(true),policy,scope:target,operation_digest:digest});
const receipt=z.object({version,operation_digest:digest,approval:z.object({id,requester_id:id,scope:target,policy,deadline:z.iso.datetime({offset:true}),state:z.string()})});
export type ExpenseCheck=z.infer<typeof evaluation>;
export type ExpenseReceipt=z.infer<typeof receipt>;

export async function expenseRequest(action:string,value:unknown,m:Authority,bearer:string,item:Tender|SupplyOrder){
 const changed=()=>new GatewayError(409,"VERSION_CONFLICT");
 const entries=m.grants.filter(g=>g.capability==="approvals:create"&&g.scope_kind==="COMPANY"&&g.scope_id===m.org);
 if(entries.some(g=>g.deny)||!entries.some(g=>!g.deny&&g.amount_limit_minor==null))throw new GatewayError(403,"PERMISSION_DENIED");
 const creating=action==="supply-expense-create";
 const request=(creating?preview:context).parse(value);
 const {decision,reference,digest:hash,version,reason,intent}=request;
 const tender="grant" in item;
 let amount:number;
 if(item.version!==version)throw changed();
 if(tender){
  const g=item.grant;
  if(g.id!==reference||g.digest!==hash||g.organisation_id!==m.org||decision!=="PUBLISH"||item.state!=="PROPOSED"||Date.parse(g.deadline)<=Date.now())throw changed();
  amount=g.budget_minor;
 }else{
  if(item.id!==reference||item.pending||Date.parse(item.terms.deadline)<=Date.now())throw changed();
  if(decision==="AUTHORIZE"&&item.state==="PENDING"&&item.direct&&hash===item.digest)amount=item.terms.amount_minor;
  else if(decision==="ACCEPT_QUOTE"&&item.state==="QUOTED"&&item.provider?.quote?.digest===hash&&Date.parse(item.provider.quote.valid_until)>Date.now()&&item.provider.quote.total_minor<=item.terms.amount_minor)amount=item.provider.quote.total_minor;
  else throw changed();
 }
 const operation={...(tender?{supply_rfq_id:reference}:{supply_order_id:reference}),decision,digest:hash,version};
 const body={scope_kind:"COMPANY",scope_id:m.org,action:"COMMERCIAL_EXPENSE_APPROVAL",risk:"HIGH",reason,amount_minor:amount,currency:"NGN",operation};
 const ok=(p:z.infer<typeof policy>,s:z.infer<typeof target>)=>p.organisation_id===m.org&&s.id===m.org&&s.organisation_id===m.org;
 const current=checked(evaluation.refine(v=>ok(v.policy,v.scope)),
  await gateway(prefix+"/business/approval-policies/evaluate","POST",body,bearer,{idempotencyKey:intent+"-evaluate"}));
 if(!creating)return current;
 const expected=preview.parse(request);
 if(expected.policyId!==current.policy.id||expected.policyVersion!==current.policy.version||expected.operationDigest!==current.operation_digest)throw changed();
 return checked(receipt.refine(({approval:a,operation_digest:d})=>ok(a.policy,a.scope)&&a.requester_id===m.account_id&&d===expected.operationDigest&&
  a.policy.id===expected.policyId&&a.policy.version===expected.policyVersion),await gateway(prefix+"/business/approvals","POST",body,bearer,{idempotencyKey:intent}));
}
