import {z} from "zod";
import {id} from "./contracts";
import {checked,GatewayError} from "./gateway";
import {safeAttachment} from "./customer-data";

const tick=z.iso.datetime({offset:true}),rev=z.int().positive(),money=z.int().nonnegative(),sha=z.string().regex(/^[a-f0-9]{64}$/),str=z.string();
const milestone=z.strictObject({development_id:id,milestone_id:id,certification_id:id,development_version:rev,milestone_version:rev,certification_version:rev});
const invoice=z.object({invoice_id:id,order_id:id,amount_minor:money,quantity:str,digest:sha,receipt_digest:sha});
const result=z.object({line_id:id,request_id:id,amount_minor:money,evidence_digest:sha,booking_id:id.optional(),
 received_orders:rev.optional(),consumed:str.optional(),waste:str.optional(),loss:str.optional(),returned:str.optional(),
 invoice_matches:z.array(invoice).optional(),workmanship:z.object({warranty_id:id,booking_id:id,terms:str,starts_at:tick,ends_at:tick}).optional(),
 hire:z.object({agreement_digest:sha,invoice_digest:sha,usage_minutes:money,refunded_deposit_minor:money}).optional()});
const outcome=z.object({grant_id:id,contract_id:id,schedule_digest:sha,design_digest:sha.optional(),lines:z.array(result).min(1).max(100),
 supply_total_minor:money.max(9000000000000000),currency:z.literal("NGN"),digest:sha}).refine(o=>o.lines.reduce((a,l)=>a+l.amount_minor,0)===o.supply_total_minor&&
 new Set(o.lines.map(l=>l.line_id)).size===o.lines.length);
const report=z.object({id,version:rev,state:z.literal("APPROVED"),contractor_account_id:id,inspector_account_id:id,summary:str,finding:str,outcome,digest:sha});
const receipt=z.object({handover:report,acceptance_id:id.optional(),accepted_at:tick.optional(),development_milestone:milestone.optional()})
.refine(r=>!!r.acceptance_id===!!r.accepted_at&&r.handover.contractor_account_id!==r.handover.inspector_account_id);
const link=z.object({cleaning_id:id,schedule_id:id,acceptance_id:id,digest:sha});
const aftercare=z.object({project_authorization_id:id,property_id:id,linked_at:tick,work:link,cleaning_state:str,schedule_state:str,
 interval_days:rev,next_due_on:str,latest_occurrence_id:id.optional(),latest_occurrence_state:str.optional(),latest_due_on:str.optional()});
const defects=z.object({scope:z.object({grant_id:id,contract_id:id,grant_digest:sha,schedule_digest:sha,acceptance_id:id,handover_digest:sha}),
 items:z.array(z.object({report:z.object({reference:id,acceptance_id:id,handover_digest:sha,issue:str}),version:rev,digest:sha,state:str,remedy:str.optional(),finding:str.optional()})).max(100)});
export type SiteReceipt=z.infer<typeof receipt>;
export type SiteCare=z.infer<typeof aftercare>;
export type SiteDefects=z.infer<typeof defects>;
export const handoverActions=new Set(["project-handover","project-close","project-photo","project-care","project-link","project-defects","project-defect"]);
const target=z.strictObject({workspaceId:id,propertyId:id,sourceId:id,reference:id});
const accepted=target.extend({acceptance_id:id,digest:sha});
const text=z.string().trim().min(3).refine(t=>Buffer.byteLength(t)<=1500);
export async function handoverData(action:string,value:unknown,company:boolean,request:(suffix:string,data?:object,intent?:string)=>Promise<unknown>){
 const {reference,sourceId}=target.strip().parse(value);
 const route="/"+reference+"/handover";
 const matches=(r:SiteReceipt)=>r.handover.outcome.grant_id===reference;
 const read=async()=>checked(receipt.refine(matches),await request(route));
 if(action==="project-handover"){target.parse(value);return read();}
 if(action==="project-close"){
  const {intent,reason,version,digest,approval_id,development_milestone}=target.extend({intent:id,reason:text.refine(t=>Buffer.byteLength(t)<=1000),version:rev,digest:sha,approval_id:id.optional(),development_milestone:milestone.optional()}).parse(value);
  if(company!==!!approval_id||!company&&development_milestone)throw new GatewayError(403,"PERMISSION_DENIED");
  return checked(receipt.refine(r=>matches(r)&&!!r.acceptance_id&&r.handover.version===version&&r.handover.digest===digest&&(!approval_id||r.acceptance_id===approval_id)),
   await request(route,{reason,version,digest,approval_id,development_milestone},intent));
 }
 if(action==="project-photo"){
  const {request_id,booking_id,report_digest,phase,index}=target.extend({request_id:id,booking_id:id,report_digest:sha,phase:z.enum(["BEFORE","AFTER"]),index:z.int().min(0).max(7)}).parse(value);
  const photo=checked(z.object({url:z.url(),expires_at:tick}),await request(route+"/evidence",{request_id,booking_id,report_digest,phase,index}));
  return safeAttachment({...photo,method:"GET"});
 }
 const {acceptance_id,digest}=accepted.strip().parse(value);
 if(action==="project-link"||action==="project-care"){
  const input=action==="project-link"?accepted.extend({cleaning_id:id,schedule_id:id,intent:id}).refine(r=>r.cleaning_id!==r.schedule_id).parse(value):undefined;
  if(!input)accepted.parse(value);
  return checked(aftercare.refine(r=>r.project_authorization_id===reference&&r.property_id===sourceId&&r.work.acceptance_id===acceptance_id&&r.work.digest===digest&&
   (!input||r.work.cleaning_id===input.cleaning_id&&r.work.schedule_id===input.schedule_id)),await request(route+"/aftercare",input?{acceptance_id,digest,cleaning_id:input.cleaning_id,schedule_id:input.schedule_id}:undefined,input?.intent));
 }
 const input=action==="project-defect"?accepted.extend({issue:text,intent:id}).parse(value):undefined;
 const before=input?undefined:accepted.extend({before:id.optional()}).parse(value).before;
 return checked(defects.refine(r=>r.scope.grant_id===reference&&r.scope.acceptance_id===acceptance_id&&r.scope.handover_digest===digest&&
  (!input||r.items.length===1&&r.items[0].report.reference===input.intent&&r.items[0].report.issue===input.issue)&&r.items.every((d,i)=>d.report.acceptance_id===acceptance_id&&d.report.handover_digest===digest&&
   (i?d.report.reference<r.items[i-1].report.reference:!before||d.report.reference<before))),
  await request(route+"/defects"+(before?"?before="+before:""),input?{acceptance_id,handover_digest:digest,reference:input.intent,issue:input.issue}:undefined,input?.intent));
}
