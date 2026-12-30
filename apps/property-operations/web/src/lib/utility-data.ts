import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";
import {readingInput,billInput,bill,reading,billAction,transitions,utilityAccount,accountDraft,accountEdit,shares,rule} from "./utility-contracts";

export const utilityActions=new Set(["utility-bills","utility-readings","utility-act","utility-record","utility-bill","utilities","utility-add","utility-edit","utility-rule"]);
const context=z.strictObject({workspaceId:id,propertyId:id});
const selected=context.extend({accountId:id,version:z.number().int().positive()});
export async function utilityData(action:string,value:unknown,bearer:string){
 const {propertyId}=context.strip().parse(value);
 const root="/api/v1/owner";
 const path=root+"/properties/"+propertyId+"/utilities";
 const account=utilityAccount.refine(v=>v.property_id===propertyId);
 const read=async()=>checked(z.array(account),await gateway(path,"GET",undefined,bearer));
 if(action==="utilities")return read();
 if(action==="utility-add"){
  const {intent,draft}=context.extend({intent:id,draft:accountDraft}).parse(value);
  return checked(account.refine(v=>v.utility_type===draft.utility_type&&(v.unit_id??undefined)===draft.unit_id),
    await gateway(path,"POST",draft,bearer,{idempotencyKey:intent}));
 }
 const {accountId,version}=selected.strip().parse(value);
 const current=(await read()).find(v=>v.id===accountId);
 if(!current||current.version!==version)throw new GatewayError(409,"UTILITY_CHANGED");
 const byAccount=(r:{utility_account_id:string})=>r.utility_account_id===accountId;
 const property=root+"/properties/"+propertyId;
 const bills=property+"/utility-bills",readings=property+"/meter-readings";
 const list=(route:string)=>gateway(route+"?utility_account_id="+accountId,"GET",undefined,bearer);
 const readBills=async()=>checked(z.array(bill.refine(byAccount)),await list(bills));
 const readMeter=async()=>checked(z.array(reading.refine(byAccount)),await list(readings));
 if(action==="utility-bills")return readBills();
 if(action==="utility-readings")return readMeter();
 if(action==="utility-act"){
   const input=selected.extend({billId:id,billVersion:z.number().int().positive(),draft:billAction}).parse(value);
   const target=(await readBills()).find(b=>b.id===input.billId);
   if(!target||target.status==="RESOLVED"||target.version!==input.billVersion||
     transitions[target.status]!==input.draft.action)throw new GatewayError(409,"UTILITY_BILL_CHANGED");
   const next={ALLOCATE:"ALLOCATED",DISPUTE:"DISPUTED",RESOLVE:"RESOLVED"}[input.draft.action];
   return checked(bill.refine(v=>byAccount(v)&&v.id===target.id&&v.version>target.version&&v.status===next&&
      v.currency===target.currency&&v.amount_minor===target.amount_minor),
     await gateway(root+"/utility-bills/"+target.id+"/action","POST",input.draft,bearer,{version:target.version}));
 }
 if(action==="utility-record"){
  const {intent,draft}=selected.extend({intent:id,draft:readingInput.refine(byAccount)}).parse(value);
  if(draft.corrects_id&&!(await readMeter()).some(m=>m.id===draft.corrects_id))throw new GatewayError(409,"READING_CHANGED");
  return checked(reading.refine(v=>byAccount(v)&&v.reading_type===draft.reading_type&&v.unit===draft.unit),
    await gateway(readings,"POST",draft,bearer,{idempotencyKey:intent}));
 }
 if(action==="utility-bill"){
  const {intent,draft}=selected.extend({intent:id,draft:billInput.refine(byAccount)}).parse(value);
  return checked(bill.refine(v=>byAccount(v)&&v.period_start===draft.period_start&&v.period_end===draft.period_end&&
    v.currency===draft.currency&&v.amount_minor===draft.amount_minor),await gateway(bills,"POST",draft,bearer,{idempotencyKey:intent}));
 }
 const url=root+"/utilities/"+accountId;
 if(action==="utility-edit"){
  const {draft}=selected.extend({draft:accountEdit.refine(v=>v.utility_type===current.utility_type)}).parse(value);
  return checked(account.refine(v=>v.id===accountId&&v.version>version&&v.status===draft.status),
    await gateway(url,"PATCH",draft,bearer,{version}));
 }
 if(action==="utility-rule"&&current.status==="ACTIVE"){
  const {intent,draft}=selected.extend({intent:id,draft:shares}).parse(value);
  return checked(rule.refine(v=>v.method===draft.method&&v.version_no>current.allocation_rule_version&&
   JSON.stringify(v.shares)===JSON.stringify(draft.shares)),
    await gateway(url+"/allocation-rule","POST",draft,bearer,{idempotencyKey:intent}));
 }
 throw new GatewayError(409,"UTILITY_CHANGED");
}
