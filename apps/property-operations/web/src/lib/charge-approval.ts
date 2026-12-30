import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError,prefix} from "./gateway";
import type {ProfessionalCharge} from "./professional-billing";

const operation=z.strictObject({professional_charge_id:id,decision:z.literal("APPROVE_PROFESSIONAL_CHARGE"),digest:z.string().length(64)});
const expense=z.literal("COMMERCIAL_EXPENSE_APPROVAL");
const preview=z.object({operation,approval_action:expense,scope_kind:z.literal("COMPANY"),scope_id:id,amount_minor:z.number().int().positive(),currency:z.string(),state:z.literal("PROPOSED")});
const view=z.object({id,requester_id:id,scope:z.object({kind:z.literal("COMPANY"),id}),policy:z.object({action:expense,levels:z.array(z.object({capability:z.string(),count:z.number().int().positive()}))}),
 level:z.number().int().nonnegative(),deadline:z.iso.datetime({offset:true}),state:z.string()});
const snapshot=z.object({approval:view,version:z.number().int().positive()});
const record=snapshot.extend({context:z.object({operation,amount_minor:z.number().int().positive(),currency:z.string(),reason:z.string()})});
const base=z.strictObject({workspaceId:id,mandateId:id,invoiceId:id,chargeId:id,digest:z.string().length(64),version:z.number().int().positive()});
const ask=base.extend({intent:id,reason:z.string().trim().min(3).max(2000)});
const root=prefix+"/business/approvals";
export type CompanyApproval=z.infer<typeof snapshot>&{context?:z.infer<typeof record>["context"]};
export const consentActions=new Set(["charge-approval-request","charge-approval-read","charge-approval-vote"]);

export async function reviewCharge(action:string,value:unknown,path:string,bearer:string,c:ProfessionalCharge){
 const request=base.strip().parse(value);
 const changed=()=>new GatewayError(409,"VERSION_CONFLICT");
 if(!path.endsWith("/business/professional-services")||request.version!==c.version||request.digest!==c.digest||c.disputed_at||c.state!=="PROPOSED")throw changed();
 const terms=checked(preview.refine(t=>t.amount_minor===c.amount_minor&&t.currency===c.currency&&t.operation.professional_charge_id===c.id&&t.operation.digest===c.digest),
  await gateway(path+"/charges/"+c.id+"/company-approval","GET",undefined,bearer));
 const matches=(a:z.infer<typeof snapshot>)=>a.approval.scope.id===terms.scope_id;
 if(action==="charge-approval-request"){
   const {reason,intent}=ask.parse(value);
   return checked(snapshot.refine(matches),await gateway(root,"POST",{action:terms.approval_action,operation:terms.operation,scope_id:terms.scope_id,scope_kind:terms.scope_kind,
     amount_minor:c.amount_minor,currency:c.currency,reason},bearer,{idempotencyKey:intent}));
 }
 const {approvalId}=base.extend({approvalId:id}).strip().parse(value);
 const selected=checked(record,await gateway(root+"/"+approvalId,"GET",undefined,bearer));
 if(!matches(selected)||selected.approval.id!==approvalId||selected.context.operation.professional_charge_id!==c.id
   ||selected.context.operation.digest!==c.digest||selected.context.amount_minor!==c.amount_minor||selected.context.currency!==c.currency)throw changed();
 if(action==="charge-approval-read")return selected;
 if(Date.parse(selected.approval.deadline)<=Date.now())throw changed();
 if(action==="professional-consent"){
    if(selected.approval.state!=="APPROVED")throw changed();
    return selected;
 }
 const {reason,intent,approvalVersion,approve}=ask.extend({approvalId:id,approvalVersion:z.number().int().positive(),approve:z.boolean()}).parse(value);
 if(selected.approval.state!=="PENDING"||approvalVersion!==selected.version)throw changed();
 return checked(snapshot.refine(a=>matches(a)&&a.approval.id===approvalId&&a.version>approvalVersion),
   await gateway(root+"/"+approvalId+"/decision","POST",{version:approvalVersion,level:selected.approval.level,outcome:approve?"APPROVED":"REJECTED",reason},bearer,{idempotencyKey:intent}));
}
