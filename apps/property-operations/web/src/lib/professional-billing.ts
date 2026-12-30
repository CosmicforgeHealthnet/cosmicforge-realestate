import {consentActions,reviewCharge} from "./charge-approval";
import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";

const stamp=z.iso.datetime({offset:true});
const currency=z.string().regex(/^[A-Z]{3}$/);
const amount=z.number().int().nonnegative();
const digest=z.string().regex(/^[0-9a-f]{64}$/i);
const version=z.number().int().positive();
const base={id,state:z.string(),version};
const line=z.object({description:z.string(),component:z.string(),amount_minor:amount,tax_code:z.string(),tax_bps:amount,tax_minor:amount});
const schedule=z.object({label:z.string(),amount_minor:amount,due_on:z.iso.date()});
const invoice=z.object({...base,mandate_id:id,number:z.string().min(1),currency,lines:z.array(line),instalments:z.array(schedule),
 fee_minor:amount,expense_minor:amount,tax_minor:amount,total_minor:amount,credited_minor:amount,notes:z.string(),digest,issued_at:stamp,reason:z.string()})
 .refine(i=>i.fee_minor+i.expense_minor===i.total_minor&&i.instalments.reduce((n,x)=>n+x.amount_minor,0)===i.total_minor);
const charge=z.object({...base,invoice_id:id,mandate_id:id,sequence:version,label:z.string(),component:z.string(),amount_minor:amount,currency,
 due_on:stamp,digest,approved_at:stamp.nullable(),reason:z.string(),intent_id:id.nullable(),line_state:z.string(),checked_at:stamp.nullable(),
 net_minor:amount,released_minor:amount,reserved_minor:amount,paid_out_minor:amount,refunded_minor:amount,disputed_at:stamp.nullable(),dispute:z.string()});
const entry={id,charge_id:id,amount_minor:amount,currency,state:z.string()};
const external=z.object({...entry,version,method:z.string(),reference:z.string(),paid_on:stamp,reason:z.string(),decided_at:stamp.nullable(),media_id:id,sha256:digest});
const detail=invoice.safeExtend({charges:z.array(charge).nullable(),external_payments:z.array(external).nullable(),
 credit_notes:z.array(z.object({...entry,number:z.string(),invoice_id:id,reason:z.string(),refund_needed:z.boolean()})).nullable(),
 refunds:z.array(z.object({...entry,checked_at:stamp})).nullable()})
 .refine(i=>i.charges?.every(c=>c.invoice_id===i.id&&c.currency===i.currency&&c.mandate_id===i.mandate_id)
   &&i.credit_notes?.every(x=>x.invoice_id===i.id&&x.state==="ISSUED")!==false
   &&[...i.credit_notes??[],...i.refunds??[],...i.external_payments??[]].every(x=>x.currency===i.currency&&i.charges?.some(c=>c.id===x.charge_id)));
export type Invoice=z.infer<typeof invoice>;
export type InvoiceDetail=z.infer<typeof detail>;
export type ProfessionalCharge=z.infer<typeof charge>;
export type ExternalRecord=z.infer<typeof external>;
export const billingActions=new Set([...consentActions,"professional-invoices","professional-invoice","professional-charge","professional-consent","professional-dispute","professional-external","professional-sync"]);

export async function billingData(action:string,value:unknown,path:string,bearer:string){
 const reference=z.strictObject({workspaceId:id,mandateId:id});
 const {mandateId}=reference.strip().parse(value);
 const read=(route:string)=>gateway(path+route,"GET",undefined,bearer);
 if(action==="professional-invoices"){
   const {cursor}=reference.extend({cursor:z.string().min(1).max(512).optional()}).parse(value);
   const p=new URLSearchParams({limit:"20"});
   if(cursor)p.set("cursor",cursor);
   return checked(z.object({items:z.array(invoice).max(20),next_cursor:z.string().min(1).max(512).nullable()})
     .refine(r=>r.items.every(i=>i.mandate_id===mandateId)&&(!r.next_cursor||r.next_cursor!==cursor)),await read("/mandates/"+mandateId+"/invoices?"+p));
 }
 const ref=reference.extend({invoiceId:id});
 const {invoiceId}=ref.strip().parse(value);
 const bill=async()=>checked(detail.refine(i=>i.id===invoiceId&&i.mandate_id===mandateId),await read("/invoices/"+invoiceId));
 if(action==="professional-invoice")return bill();
 const target=ref.extend({chargeId:id});
 const {chargeId}=target.strip().parse(value);
 const route="/charges/"+chargeId;
 const c=checked(charge.refine(v=>v.id===chargeId&&v.invoice_id===invoiceId&&v.mandate_id===mandateId),await read(route));
 if(action==="professional-charge")return c;
 if(consentActions.has(action))return reviewCharge(action,value,path,bearer,c);
 const write=target.extend({intent:id,version,digest,amount:amount,currency});
 const request=write.strip().parse(value);
 const conflict=()=>new GatewayError(409,"VERSION_CONFLICT");
 if(c.version!==request.version||c.amount_minor!==request.amount||c.currency!==request.currency||c.digest!==request.digest)throw conflict();
 const post=(part:string,body?:object)=>gateway(path+part,"POST",body,bearer,{idempotencyKey:request.intent});
 if(action==="professional-sync"){
   write.parse(value);
   if(!["UNKNOWN","COLLECTING"].includes(c.state))throw conflict();
   return checked(z.object({charge_id:id,state:z.string(),amount_minor:amount,currency})
    .refine(v=>v.charge_id===c.id&&v.currency===c.currency&&v.amount_minor===c.amount_minor),await post(route+"/sync-payment"));
 }
 const same=charge.refine(v=>v.id===c.id&&v.invoice_id===invoiceId&&v.mandate_id===mandateId&&v.amount_minor===c.amount_minor&&v.currency===c.currency&&v.digest===c.digest);
 if(action==="professional-dispute"){
    const {open,reason}=write.extend({open:z.boolean(),reason:z.string().trim().min(5).max(2000)}).parse(value);
    if(["CANCELLED","FAILED"].includes(c.state)||!!c.disputed_at===open)throw conflict();
    return checked(same.refine(v=>!!v.disputed_at===open),await post(route+"/dispute",{open,reason}));
 }
 const decision=write.extend({approve:z.boolean(),reason:z.string().trim().max(1000)});
 if(action==="professional-consent"){
    const {approve,reason,approvalId}=decision.extend({approvalId:id.optional()}).parse(value);
    const business=path.endsWith("/business/professional-services");
    if(business&&approve){
      if(!approvalId)throw conflict();
      await reviewCharge(action,value,path,bearer,c);
    }else if(approvalId)throw conflict();
    if(c.state!=="PROPOSED"||approve&&c.disputed_at||!approve&&!reason)throw conflict();
    return checked(same.refine(v=>v.state===(approve?"APPROVED":"DECLINED")),await post(route+"/answer",{approve,digest:c.digest,reason,company_approval_id:approvalId}));
 }
 if(action!=="professional-external")throw conflict();
 const {externalId,revision,approve,reason}=decision.extend({externalId:id,revision:version,reason:z.string().trim().max(500)}).parse(value);
 const e=(await bill()).external_payments?.find(x=>x.id===externalId&&x.charge_id===chargeId);
 if(!e||e.version!==revision||e.state!=="RECORDED"||e.amount_minor!==c.amount_minor||e.currency!==c.currency||
    approve&&(!!c.disputed_at||!["APPROVED","PROPOSED"].includes(c.state))||!approve&&!reason)throw conflict();
 return checked(external.refine(v=>v.id===e.id&&v.charge_id===c.id&&v.amount_minor===e.amount_minor&&v.currency===e.currency&&v.state===(approve?"CONFIRMED":"REJECTED")),
   await post("/external-payments/"+e.id+"/confirm",{version:revision,approve,reason}));
}
