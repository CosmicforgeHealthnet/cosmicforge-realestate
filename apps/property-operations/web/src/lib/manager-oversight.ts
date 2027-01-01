import {z} from "zod";
import {canCollect,disputeAllowed} from "./fee-eligibility";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";

export const oversightActions=new Set(["pm-reports","pm-report","pm-comment","pm-pdf","pm-rate","pm-complain","pm-fees","pm-invoice","pm-dispute","pm-decision","pm-checkout"]);
const txt=z.string().trim().min(1),date=z.iso.date(),time=z.iso.datetime({offset:true}),currency=z.string().regex(/^[A-Z]{3}$/),amount=z.int().nonnegative();
const scope=z.strictObject({workspaceId:id}), property=scope.extend({propertyId:id}), reference=property.extend({reportId:id}), feedback=scope.extend({assignmentId:id,intent:id});
const agreement=scope.extend({agreementId:id}),invoiceRef=agreement.extend({obligationId:id});
const link=z.url().refine(value=>{
 const u=new URL(value);return u.protocol==="https:"&&!u.username&&!u.password&&!u.hash;
});
const obligation=z.object({id,agreement_id:id,agreement_version_id:id,charge_type:txt,period_start:date,period_end:date,due_on:date,
 currency,amount_minor:amount,state:txt,version:z.int().positive(),reason_code:txt.nullish(),description:z.string().nullish()});
const payment=z.object({id,obligation_id:id,agreement_id:id,intent_id:id,amount_minor:amount,currency,state:txt,created_at:time,
 reason_code:z.string().nullish(),checkout_url:link.nullish()});
const invoice=z.object({obligation,component_ref:txt,payable:z.boolean(),reason:txt.optional(),
 beneficiary:z.object({role:txt,account_id:id,wallet_id:id,state:txt}).nullish(),payments:z.array(payment).nullish()});
const report=z.object({id,property_id:id,kind:txt,window_start:time,window_end:time,currency:currency.nullish(),
 freshness:txt,state:z.enum(["SUBMITTED","ACKNOWLEDGED","ESCALATED"]),summary:z.string(),content:z.unknown(),content_digest:txt,
 evidence_media:z.array(id).nullish(),document_media_id:id.nullish(),submitted_at:time,version:z.int().positive(),
 comments:z.array(z.object({author_party:txt,kind:txt,body:txt,created_at:time})).nullish()});
const download=z.object({state:z.literal("READY"),report_id:id,media_id:id,download:z.object({media_id:id,method:z.literal("GET"),url:link,expires_at:time})});
const review=invoiceRef.extend({intent:id,version:z.int().positive(),amount:amount,currency,agreementVersion:id,state:txt});
const result=z.object({id,state:txt,score:z.int().optional(),category:txt.optional()});
export type ManagerFee=z.infer<typeof obligation>;
export type ManagerInvoice=z.infer<typeof invoice>;
export type ManagerReport=z.infer<typeof report>;
export type ManagerPDF=z.infer<typeof download>;
export type ManagerFeedback=z.infer<typeof result>;
export type ManagerPayment=z.infer<typeof payment>;

export async function managerOversight(action:string,value:unknown,bearer:string){
 const owner="/api/v1/owner",read=(p:string)=>gateway(owner+p,"GET",undefined,bearer);
 const post=(p:string,b:unknown,k:string)=>gateway(owner+p,"POST",b,bearer,{idempotencyKey:k});
 const changed=()=>new GatewayError(409,"VERSION_CONFLICT");
 if(action==="pm-rate"){
  const {assignmentId,intent,score,comment}=feedback.extend({score:z.int().min(1).max(5),comment:z.string().trim().max(2000)}).parse(value);
  return checked(result.refine(r=>r.score===score&&r.state==="PUBLISHED"),await post("/manager-assignments/"+assignmentId+"/rating",{score,comment},intent));
 }
 if(action==="pm-complain"){
  const {assignmentId,intent,category,description}=feedback.extend({category:z.enum(["SERVICE_QUALITY","CONDUCT","FINANCIAL","SAFETY","DATA_PRIVACY","OTHER"]),description:txt.min(10).max(4000)}).parse(value);
  return checked(result.refine(r=>r.category===category&&r.state==="OPEN"),await post("/manager-assignments/"+assignmentId+"/complaints",{category,description},intent));
 }
 if(action==="pm-reports"){
  const {propertyId}=property.parse(value);
  return checked(z.object({items:z.array(report.refine(r=>r.property_id===propertyId))}),await read("/properties/"+propertyId+"/manager-reports")).items;
 }
 if(["pm-report","pm-comment","pm-pdf"].includes(action)){
  const {propertyId,reportId}=reference.strip().parse(value),path="/properties/"+propertyId+"/manager-reports/"+reportId;
  const schema=report.refine(r=>r.property_id===propertyId&&r.id===reportId);
  const current=checked(schema,await read(path));
  if(action==="pm-report"){reference.parse(value);return current;}
  if(action==="pm-pdf"){
   reference.parse(value);
   return checked(download.refine(r=>r.report_id===reportId&&r.state==="READY"&&r.media_id===r.download.media_id&&Date.parse(r.download.expires_at)>Date.now()),await read(path+"/document"));
  }
  const {version,digest,intent,kind,body}=reference.extend({version:z.int().positive(),digest:txt,intent:id,kind:z.enum(["COMMENT","ACKNOWLEDGEMENT","ESCALATION"]),body:txt.max(4000)}).parse(value);
  if(current.version!==version||current.content_digest!==digest)throw changed();
  return checked(schema.refine(r=>r.content_digest===digest&&r.comments?.some(c=>c.kind===kind&&c.body===body&&c.author_party==="OWNER")===true),await post(path+"/comments",{kind,body},intent));
 }
 if(action==="pm-fees"){
  const {agreementId}=agreement.parse(value);
  return checked(z.object({items:z.array(obligation.refine(f=>f.agreement_id===agreementId))}),await read("/manager-agreements/"+agreementId+"/fees")).items;
 }
 const {obligationId,agreementId}=invoiceRef.strip().parse(value),path="/manager-fees/"+obligationId;
 const matches=(p:{obligation_id:string;agreement_id:string})=>p.obligation_id===obligationId&&p.agreement_id===agreementId;
 const current=checked(invoice.refine(i=>i.obligation.id===obligationId&&i.obligation.agreement_id===agreementId&&(!i.payments||i.payments.every(p=>matches(p)&&p.amount_minor===i.obligation.amount_minor&&p.currency===i.obligation.currency))),await read(path));
 if(action==="pm-invoice"){invoiceRef.parse(value);return current;}
 const ref=review.strip().parse(value),fee=current.obligation;
 if(fee.amount_minor!==ref.amount||fee.currency!==ref.currency||fee.version!==ref.version||fee.agreement_version_id!==ref.agreementVersion||fee.state!==ref.state)throw changed();
 if(action==="pm-checkout"){
  const {account,wallet,email}=review.extend({account:id,wallet:id,email:z.email().max(254)}).parse(value);
  if(!canCollect(current)||current.beneficiary?.account_id!==account||current.beneficiary.wallet_id!==wallet)throw changed();
  return checked(payment.refine(p=>matches(p)&&p.amount_minor===fee.amount_minor&&p.currency===fee.currency),await post(path+"/checkout",{payer_email:email},ref.intent));
 }
 const resultMatches=(r:ManagerFee)=>r.id===fee.id&&r.agreement_id===agreementId&&r.amount_minor===fee.amount_minor&&r.currency===fee.currency;
 if(action==="pm-dispute"){
  const {reason}=review.extend({reason:txt.min(3).max(500)}).parse(value);
  if(!disputeAllowed(fee.state))throw changed();
  return checked(obligation.refine(r=>resultMatches(r)&&r.state==="DISPUTED"),await post(path+"/dispute",{reason},ref.intent));
 }
 const {decision,reason_code}=review.extend({decision:z.enum(["APPROVE","REJECT"]),reason_code:z.string().regex(/^[A-Z][A-Z0-9_]{1,63}$/).optional()}).parse(value);
 if(action!=="pm-decision"||fee.state!=="AWAITING_APPROVAL")throw changed();
 return checked(obligation.refine(r=>resultMatches(r)&&r.state===(decision==="APPROVE"?"DUE":"CANCELLED")),await post(path+"/service-decision",{decision,reason_code},ref.intent));
}
