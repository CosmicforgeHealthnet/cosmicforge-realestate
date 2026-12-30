import {z} from "zod";
import {id} from "./contracts";
import {checked,GatewayError} from "./gateway";

const str=z.string().trim().min(1),hash=z.string().regex(/^[a-f0-9]{64}$/),stamp=z.iso.datetime({offset:true}),money=z.int().nonnegative().max(9000000000000000),amount=money.positive();
const nil="00000000-0000-0000-0000-000000000000";
const reference=z.uuidv7();
const payable=z.object({kind:z.enum(["MATERIAL","TRADE"]),line_id:reference,request_id:reference,reference_id:reference,invoice_id:reference.optional(),
 payee_workspace_id:reference,payee_account_id:reference,category_key:str,amount_minor:amount,currency:z.literal("NGN"),evidence_digest:hash,receipt_digest:hash.optional()
}).refine(p=>!!p.invoice_id===(p.kind==="MATERIAL"));
const common=z.object({charge_id:reference,payer_wallet_id:reference,policy_id:reference,policy_version:str.refine(s=>Buffer.byteLength(s)<=100),
 phase:z.enum(["DEPOSIT","INSTALLMENT","MILESTONE","FINAL"]),mode:z.enum(["IN_APP","EXTERNAL"]),amount_minor:amount,tax_minor:money,fee_minor:money,requires_custody:z.boolean(),expires_at:stamp});
const valid=(c:z.infer<typeof common>)=>c.fee_minor<c.amount_minor-c.tax_minor&&(c.mode!=="EXTERNAL"||c.fee_minor===0&&c.phase!=="DEPOSIT")&&
 (c.phase!=="DEPOSIT"||c.fee_minor+c.tax_minor===0);
const proposal=common.strict().extend({reference_id:reference}).refine(valid);
const charge=common.extend({source_domain:z.enum(["individual-owner","business-operations"]),project_id:reference,property_id:reference,grant_id:reference,
 contract_id:reference,sponsor_id:reference,approved_payer_account_id:reference,approval_id:z.union([reference,z.literal(nil)]),payable,schedule_digest:hash,
 handover_digest:hash.optional(),digest:z.union([hash,z.literal("")])}).refine(c=>valid(c)&&c.amount_minor<=c.payable.amount_minor&&
 (c.phase!=="FINAL"||!!c.handover_digest)&&(!["FINAL","MILESTONE"].includes(c.phase)||!!c.payable.receipt_digest));
const receipt=z.object({intent_id:z.union([reference,z.literal(nil)]),collection_state:z.string(),settlement_state:z.string(),funding_confirmed:z.boolean(),
 remedy_review_required:z.boolean(),refunded_minor:money,reversed_minor:money,refund_pending_minor:money,allocation:z.object({allocation_id:reference,
 quote_id:reference,intent_id:reference,policy_id:reference,version:z.int().positive(),lines:z.array(z.object({line_id:reference,authority_id:id,
 component_ref:str,kind:str,amount_minor:money,released_minor:money}).refine(l=>l.released_minor<=l.amount_minor))}).optional()});
const review=z.object({charge,approval_digest:hash,approval_action:str.optional(),operation:z.object({budget_id:reference,budget_line_no:z.int().positive(),decision:z.literal("PAY_PROJECT_CHARGE"),
 charge_id:reference,project_authorization_id:reference,digest:hash}).optional()});
const status=z.object({charge,payment:receipt.optional(),state:z.literal("AUTHORIZED").optional()}).refine(s=>!!s.payment!==!!s.state);
const checkout=z.object({intent_id:reference,wallet_id:reference,state:str,amount_minor:amount,currency:z.literal("NGN"),checkout_url:z.url().optional()});
const refund=z.object({refund_id:reference,case_id:reference,amount_minor:amount,currency:z.literal("NGN"),state:str,receipt});
const target=z.strictObject({workspaceId:reference,propertyId:reference,sourceId:reference,reference,projectId:reference,contractId:reference});
const lookup=target.extend({chargeId:reference});
const write=lookup.extend({intent:reference,digest:hash});
const preview=target.extend({intent:reference,proposal});
const authorize=preview.extend({approval_digest:hash,approval_id:reference.optional()});
const external=write.extend({provider_account_id:reference,externalRef:str.min(3).refine(t=>Buffer.byteLength(t)<=160)});
export type Payable=z.infer<typeof payable>;
export type ChargeProposal=z.infer<typeof proposal>;
export type ChargeReview=z.infer<typeof review>;
export type ChargeStatus=z.infer<typeof status>;
export type ChargeReceipt=z.infer<typeof receipt>;
export type ChargeCheckout=z.infer<typeof checkout>;
export type ChargeRefund=z.infer<typeof refund>;
export const paymentActions=new Set(["project-payables","project-preview","project-authorize","project-status","project-checkout","project-external","project-allocate","project-release","project-refund"]);
export async function paymentData(action:string,value:unknown,org:string|undefined,request:(suffix:string,data?:object,intent?:string)=>Promise<unknown>){
 const t=target.strip().parse(value),route="/"+t.reference+"/payments";
 const match=(c:ChargeStatus["charge"])=>c.grant_id===t.reference&&c.property_id===t.sourceId&&c.project_id===t.projectId&&c.contract_id===t.contractId&&
   (org?c.source_domain==="business-operations"&&c.sponsor_id===org:c.source_domain==="individual-owner"&&c.sponsor_id===c.approved_payer_account_id);
 const fresh=(c:ChargeStatus["charge"])=>Date.parse(c.expires_at)>Date.now();
 const changed=()=>new GatewayError(409,"PROJECT_CHARGE_CHANGED");
 const validReceipt=(r:ChargeReceipt,c:ChargeStatus["charge"])=>[r.refunded_minor,r.reversed_minor,r.refund_pending_minor].every(n=>n<=c.amount_minor)&&
   (!r.allocation||r.allocation.quote_id===c.charge_id&&r.allocation.policy_id===c.policy_id&&r.allocation.intent_id===r.intent_id);
 if(action==="project-payables"){
  target.parse(value);
  return checked(z.object({items:z.array(payable).nullable().transform(v=>v??[])}).refine(p=>new Set(p.items.map(i=>i.reference_id)).size===p.items.length),await request(route+"/payables"));
 }
 if(action==="project-preview"||action==="project-authorize"){
  const {proposal:p,intent}=preview.strip().parse(value);
  const agrees=(c:ChargeStatus["charge"])=>match(c)&&fresh(c)&&Object.entries(p).every(([k,v])=>k==="reference_id"?v===c.payable.reference_id:
    k==="expires_at"?Date.parse(String(v))===Date.parse(c.expires_at):v===c[k as keyof typeof c]);
  if(action==="project-preview"){
   preview.parse(value);
   return checked(review.refine(r=>agrees(r.charge)&&r.charge.digest===""&&r.charge.approval_id===nil&&(!org||r.operation?.charge_id===p.charge_id&&
    r.operation.project_authorization_id===t.reference&&r.operation.digest===r.approval_digest&&!!r.approval_action)),await request(route+"/preview",p,intent));
  }
  const {approval_id,approval_digest}=authorize.parse(value);
  if(!!approval_id!==!!org)throw changed();
  const c=checked(charge.refine(c=>agrees(c)&&c.approval_id===(approval_id??c.charge_id)&&!!c.digest),
   await request(route+"/authorize",{...p,approval_id,approval_digest},intent));
  return {charge:c,state:"AUTHORIZED"};
 }
 const {chargeId}=lookup.strip().parse(value);
 const path=route+"/"+chargeId;
 const read=async()=>checked(status.refine(s=>match(s.charge)&&s.charge.charge_id===chargeId&&!!s.charge.digest&&s.charge.approval_id!==nil&&
   (!s.payment||validReceipt(s.payment,s.charge))),await request(path));
 if(action==="project-status"){lookup.parse(value);return read();}
 if(action==="project-refund"){
   const {refundId}=lookup.extend({refundId:reference}).parse(value);
   const s=await read();
   return checked(refund.refine(r=>r.refund_id===refundId&&r.receipt.intent_id===s.payment?.intent_id&&validReceipt(r.receipt,s.charge)),await request(path+"/refunds/"+refundId));
 }
 const {intent,digest}=write.strip().parse(value);
 const {charge:c,payment:r}=await read();
 if(c.digest!==digest)throw changed();
 if(action==="project-external"){
  const {provider_account_id,externalRef}=external.parse(value);
  if(!fresh(c)||c.mode!=="EXTERNAL"||r)throw changed();
  await request(path+"/external",{provider_account_id,reference:externalRef},intent);
  return read();
 }
 write.parse(value);
 if(c.mode!=="IN_APP")throw changed();
 if(action==="project-checkout"){
  if(!fresh(c)||r&&(r.funding_confirmed||r.remedy_review_required||r.refund_pending_minor||r.refunded_minor||r.reversed_minor||r.collection_state==="VERIFIED_SUCCESS"))throw changed();
  const out=checked(checkout.refine(o=>o.wallet_id===c.payer_wallet_id&&o.amount_minor===c.amount_minor&&(!r||r.intent_id===nil||r.intent_id===o.intent_id)),await request(path+"/checkout",{},intent));
  if(out.checkout_url){
    const u=new URL(out.checkout_url);
    if(u.protocol!=="https:"||u.username||u.password||u.hash)throw new GatewayError(502,"INVALID_GATEWAY_RESPONSE");
  }
  return out;
 }
 if(!r||r.collection_state!=="VERIFIED_SUCCESS"||!r.funding_confirmed||r.remedy_review_required||r.refund_pending_minor||r.refunded_minor||r.reversed_minor)throw changed();
 const release=action==="project-release";
 if(release?(c.phase==="DEPOSIT"||r.settlement_state!=="SETTLED"||!r.allocation?.lines.some(l=>l.kind==="BENEFICIARY"&&l.released_minor===0)):
    action!=="project-allocate"||r.allocation)throw changed();
 return checked(receipt.refine(v=>validReceipt(v,c)&&v.intent_id===r.intent_id),await request(path+(release?"/release":"/allocate"),{},intent));
}
