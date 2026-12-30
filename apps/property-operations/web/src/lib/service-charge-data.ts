import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";
import {draft,budget,item,record} from "./service-charges";

export const chargeActions=new Set(["budgets","budget","budget-create","budget-edit","budget-approve","budget-close","charge-items","charge-record"]);
const property=z.strictObject({workspaceId:id,propertyId:id});
const target=property.extend({budgetId:id});
const version=z.number().int().positive();
const conflict=()=>new GatewayError(409,"BUDGET_CHANGED");

export async function chargeData(action:string,value:unknown,bearer:string){
 const {propertyId}=property.strip().parse(value);
 const list="/api/v1/owner/properties/"+propertyId+"/service-charge-budgets";
 const scoped=budget.refine(v=>v.property_id===propertyId);
 if(action==="budgets")return checked(z.array(scoped),await gateway(list,"GET",undefined,bearer));
 if(action==="budget-create"){
  const input=property.extend({intent:id,draft}).parse(value);
  return checked(scoped.refine(b=>b.status==="DRAFT"&&b.currency===input.draft.currency),await gateway(list,"POST",input.draft,bearer,{idempotencyKey:input.intent}));
 }
 const {budgetId}=target.strip().parse(value);
 const path="/api/v1/owner/service-charge-budgets/"+budgetId;
 const bound=scoped.refine(v=>v.id===budgetId);
 const current=checked(bound,await gateway(path,"GET",undefined,bearer));
 if(action==="budget")return current;
 const items=async()=>checked(z.array(item),await gateway(path+"/items","GET",undefined,bearer));
 if(action==="charge-items")return items();
 const base=target.extend({version});
 if(current.version!==base.strip().parse(value).version||current.status==="CLOSED")throw conflict();
 if(action==="charge-record"){
  const {intent,entry}=base.extend({intent:id,entry:record}).parse(value);
  if(current.status!=="APPROVED"||!current.lines.some(l=>l.category===entry.category))throw conflict();
  if(entry.adjusts_id&&!(await items()).some(r=>r.id===entry.adjusts_id))throw conflict();
  return checked(item.refine(r=>r.category===entry.category&&r.item_type===entry.item_type&&r.amount_minor===entry.amount_minor&&
   (r.adjusts_id??undefined)===entry.adjusts_id),await gateway(path+"/items","POST",entry,bearer,{idempotencyKey:intent}));
 }
 const edit=action==="budget-edit",close=action==="budget-close";
 if(current.status!==(close?"APPROVED":"DRAFT"))throw conflict();
 const status=close?"CLOSED":edit?"DRAFT":"APPROVED";
 const data=edit?base.extend({draft}).parse(value).draft:{
   period_start:current.period_start,period_end:current.period_end,currency:current.currency,
   categories:current.lines.map(({category,expected_minor})=>({category,expected_minor}))};
 if(data.period_start!==current.period_start||data.currency!==current.currency)throw conflict();
 return checked(bound.refine(v=>v.version>current.version&&v.status===status&&v.currency===current.currency),
   await gateway(path,"PATCH",{...data,status},bearer,{version:current.version}));
}
