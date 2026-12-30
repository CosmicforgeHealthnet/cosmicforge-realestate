import {z} from "zod";
import {id} from "./contracts";
import {checked,GatewayError} from "./gateway";
import type {SupplyOrder} from "./supply-data";
const version=z.int().positive(),digest=z.string().regex(/^[a-f0-9]{64}$/),instant=z.iso.datetime({offset:true});
const context=z.strictObject({workspaceId:id,sourceId:id,reference:id,booking:id});
const source=z.object({command_id:id,request_id:id,booking_id:id,source_digest:digest,version,report_digest:digest.optional()});
const visit=source.extend({state:z.string().min(1),starts_at:instant,ends_at:instant,before_count:z.int().min(0).max(8),after_count:z.int().min(0).max(8),
 report_detail:z.string().optional(),delay:z.object({reason:z.string(),estimated_arrival:instant,version}).optional()});
const photo=z.strictObject({report_digest:digest,phase:z.enum(["BEFORE","AFTER"]),index:z.int().min(0).max(7)});
const history=source.extend({items:z.array(z.object({id,kind:z.enum(["COMPLAINT","REVIEW","RESPONSE","APPEAL"]),state:z.string(),reason:z.string().optional(),
 parent_id:id.optional(),admin_case_id:id.optional(),created_at:instant,decided_at:instant.optional()})).max(100)});
const step=z.enum(["AUTHORIZE","REVOKE","NO_SHOW","REWORK","ACCEPT"]);
const text=z.string().trim().min(3).refine(t=>Buffer.byteLength(t)<=1500);
const decision=z.strictObject({action:step,version,detail:text.optional(),report_digest:digest.optional(),code:z.string().regex(/^[0-9a-f]{16}$/).optional(),
 entry_directions:z.string().trim().regex(/^[\p{L}0-9 ,'-]+$/u).refine(t=>Buffer.byteLength(t)<=220&&(t.match(/\d/g)??[]).length<=3&&(t.match(/\p{L}/gu)??[]).length>=3).optional(),
 contact_role:z.enum(["FRONT_DESK","SITE_OFFICE","SECURITY_POST","DUTY_MANAGER"]).optional()});
const feedback=z.strictObject({kind:z.enum(["REVIEW","COMPLAINT","APPEAL"]),version,report_digest:digest.optional(),detail:text,
 reason:z.enum(["QUALITY","DELIVERY","PAYMENT","WARRANTY","FRAUD","REVIEW","PRIVACY","CONTRACT","UNSAFE_WORK","WORKMANSHIP","ABUSE","COUNTERFEIT"]).optional(),
 parent_id:id.optional(),independent:z.literal(true).optional(),dimensions:z.partialRecord(z.enum(["quality","cost_accuracy","punctuality","communication","safety","warranty","response","cleanliness","workmanship"]),z.int().min(1).max(5)).optional()});
const link=z.object({url:z.url(),expires_at:instant}).refine(l=>{
 const u=new URL(l.url);
 return !u.username&&!u.password&&!u.hash&&u.protocol==="https:"&&Date.parse(l.expires_at)>Date.now();
});
export type Visit=z.infer<typeof visit>;
export type Feedback=z.infer<typeof history>;
export type Photo=z.infer<typeof link>;
export const visitActions=new Set(["supplier-visit","supplier-evidence","supplier-decide","supplier-feedback","supplier-submit"]);
export async function siteVisit(operation:string,value:unknown,o:SupplyOrder,approve:boolean,get:(suffix:string)=>Promise<unknown>,send:(suffix:string,data:object,key:string)=>Promise<unknown>){
 const {booking}=context.strip().parse(value);
 const denied=()=>new GatewayError(403,"PERMISSION_DENIED"),changed=()=>new GatewayError(409,"SUPPLY_CHANGED");
 if(o.pending||o.action!=="SUPPLY_SERVICE"||o.state!=="ACCEPTED"||o.provider?.booking_id!==booking)throw denied();
 const bound=(v:z.infer<typeof source>)=>v.command_id===o.id&&v.request_id===o.provider?.id&&v.booking_id===booking&&v.source_digest===o.digest;
 if(operation==="supplier-feedback"){context.parse(value);return checked(history.refine(bound),await get("/feedback"));}
 const current=checked(visit.refine(v=>bound(v)&&Date.parse(v.ends_at)>Date.parse(v.starts_at)&&(!v.delay||v.delay.version===v.version)),await get(""));
 if(operation==="supplier-visit"){context.parse(value);return current;}
 const write=context.extend({intent:id});
 if(operation==="supplier-evidence"){
  const {data,intent}=write.extend({data:photo}).parse(value);
  if(current.report_digest!==data.report_digest||data.index>=(data.phase==="BEFORE"?current.before_count:current.after_count))throw changed();
  return checked(link,await send("/evidence",data,intent));
 }
 if(operation==="supplier-submit"){
  const {data,intent}=write.extend({data:feedback}).parse(value);
  if(current.version!==data.version||current.report_digest!==data.report_digest)throw changed();
  if(data.kind==="REVIEW"&&(current.state!=="COMPLETED"||!current.report_digest||!data.independent||!data.dimensions?.quality)||
   data.kind==="COMPLAINT"&&!data.reason||data.kind==="APPEAL"&&(!data.parent_id||data.detail.length<10))throw denied();
  return checked(history.refine(h=>bound(h)&&h.items.length===1&&h.version===data.version&&h.report_digest===data.report_digest&&h.items[0].kind===data.kind),await send("/feedback",data,intent));
 }
 const {data,intent}=write.extend({data:decision}).parse(value);
 const report=data.action==="ACCEPT"||data.action==="REWORK",entry=data.action==="AUTHORIZE";
 const ended=Date.now()>=Date.parse(current.ends_at);
 if(report&&!approve)throw denied();
 if(current.version!==data.version||(report?current.state!=="SUBMITTED"||!current.report_digest||current.report_digest!==data.report_digest:
  current.state!=="SCHEDULED"||!!data.report_digest||(data.action==="NO_SHOW"?!ended:entry&&ended)))throw changed();
 if(entry!==!!data.code||!!data.contact_role!==!!data.entry_directions||!entry&&data.contact_role||!!data.detail!==(report||data.action==="NO_SHOW"))throw denied();
 const result={AUTHORIZE:"SCHEDULED",REVOKE:"SCHEDULED",NO_SHOW:"NO_SHOW",ACCEPT:"COMPLETED",REWORK:"REWORK"}[data.action];
 return checked(z.object({id:z.literal(booking),version:z.literal(current.version+1),state:z.literal(result)}),await send("",data,intent));
}
