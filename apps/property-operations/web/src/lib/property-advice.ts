import {z} from "zod";
import {id,type Workspace} from "./contracts";
import {checked,gateway,GatewayError,prefix} from "./gateway";
import {professionalOffering} from "./professional-contracts";

export const adviceActions=new Set(["advice-list","advice-read","advice-request","advice-act","advice-link"]);
const base=prefix+"/personal/professional-appointments";
const timestamp=z.iso.datetime({offset:true}),currency=z.string().regex(/^[A-Z]{3}$/);
const stage=z.enum(["REQUESTED","QUOTING","APPOINTED","IN_PROGRESS","REPORT_SUBMITTED","ACCEPTED","DISPUTED","CANCELLED"]);
const purpose=z.enum(["VALUATION","SURVEY","LEGAL_DUE_DILIGENCE","TITLE_SEARCH","INSPECTION","TAX_ADVICE","CONVEYANCING","OTHER"]);
const finding=z.object({id,category:z.string(),severity:z.string(),summary:z.string(),media_id:id.nullish(),used_in_type:z.string().nullish(),used_in_id:id.nullish()});
const appointment=z.object({
 id,version:z.int().positive(),property_id:id.nullish(),sale_id:id.nullish(),professional_ref:id,professional_label:z.string(),purpose,status:stage,scope:z.string(),
 currency,quote_amount_minor:z.int().nonnegative().nullish(),paid_minor:z.int().nonnegative(),payment_status:z.string().nullish(),quote_valid_until:timestamp.nullish(),
 licence_ref:z.string().nullish(),conflict_declared:z.boolean().nullish(),conflict_note:z.string().nullish(),due_by:z.iso.date().nullish(),fee_collection:z.string().nullish(),
 report_media_id:id.nullish(),report_signed:z.boolean(),data_room_grant_id:id.nullish(),rating:z.int().min(1).max(5).nullish(),feedback:z.string().nullish(),
 cancel_reason:z.string().nullish(),findings:z.array(finding),created_at:timestamp,
}).refine(a=>!!a.property_id!==!!a.sale_id);
export type Advice=z.infer<typeof appointment>;
const input=z.strictObject({workspaceId:id});
const ref=input.extend({appointmentId:id,professional:id,property:id.nullish(),sale:id.nullish()});
const write=ref.extend({intent:id,version:z.int().positive(),confirmed:z.literal(true)});
const note=z.string().trim().min(1).max(2000);
const decision=z.discriminatedUnion("action",[
 z.strictObject({action:z.literal("APPOINT"),fee_collection:z.enum(["PLATFORM","OFF_PLATFORM"]),acknowledge_conflict:z.boolean()}),
 z.strictObject({action:z.literal("CANCEL"),reason_code:z.string().regex(/^[A-Z][A-Z0-9_]{1,63}$/)}),
 z.strictObject({action:z.literal("DISPUTE_REPORT"),note}),z.strictObject({action:z.literal("ACCEPT_REPORT")}),
 z.strictObject({action:z.literal("GRANT_DATA_ROOM"),categories:z.array(z.enum(["TITLE","SURVEY","PLANNING","VALUATION","INSPECTION","TAX","LEGAL","FINANCIAL","OTHER"])).min(1).max(9),expires_in_days:z.int().min(1).max(30)}),
 z.strictObject({action:z.literal("REVOKE_DATA_ROOM")}),z.strictObject({action:z.literal("RATE"),rating:z.int().min(1).max(5),note:note.optional()}),
]);
const changed=()=>new GatewayError(409,"VERSION_CONFLICT");
export async function adviceData(action:string,value:unknown,workspace:Workspace,token:string){
 if(workspace.kind!=="INDIVIDUAL"||workspace.role!=="OWNER")throw new GatewayError(403,"PERMISSION_DENIED");
 if(action==="advice-list"){
  const {status,cursor}=input.extend({status:stage.optional(),cursor:z.string().min(1).max(1024).optional()}).parse(value);
  const query=new URLSearchParams({limit:"20"});
  if(status)query.set("status",status);
  if(cursor)query.set("cursor",cursor);
  const page=checked(z.object({data:z.array(appointment).max(200),page:z.object({next_cursor:z.string().nullable(),has_more:z.boolean()})})
   .refine(p=>(!status||p.data.every(a=>a.status===status))&&new Set(p.data.map(a=>a.id)).size===p.data.length&&(!p.page.has_more||!!p.page.next_cursor&&p.page.next_cursor!==cursor)),
   await gateway(base+"?"+query,"GET",undefined,token,{paginated:true}));
  return {items:page.data,cursor:page.page.has_more?page.page.next_cursor:null};
 }
 if(action==="advice-request"){
  const q=input.extend({offering:id,professional:id,professionalName:z.string().min(1).max(120),property:id.optional(),sale:id.optional(),purpose,scope:z.string().trim().min(1).max(4000),currency,due:z.iso.date().optional(),intent:id,confirmed:z.literal(true)})
    .refine(x=>!!x.sale!==!!x.property).parse(value);
  const card=checked(professionalOffering,await gateway(prefix+"/personal/professional-services/offerings/"+q.offering,"GET",undefined,token));
  if(!card.accepting||card.id!==q.offering||!card.practitioners.some(p=>p.account_id===q.professional&&p.name===q.professionalName&&Date.parse(p.valid_until)>Date.now()))throw changed();
  const data={property_id:q.property,sale_id:q.sale,professional_ref:q.professional,professional_label:q.professionalName,purpose:q.purpose,scope:q.scope,currency:q.currency,due_by:q.due};
  return checked(appointment.refine(a=>a.status==="REQUESTED"&&a.professional_ref===q.professional&&a.purpose===q.purpose&&a.currency===q.currency&&a.scope===q.scope&&
   (q.sale?a.sale_id===q.sale:!!a.property_id)),await gateway(base,"POST",data,token,{idempotencyKey:q.intent,canonicalProperty:q.property}));
 }
 const q=ref.loose().parse(value),path=base+"/"+q.appointmentId;
 const exact=appointment.refine(a=>a.id===q.appointmentId&&a.professional_ref===q.professional&&a.sale_id==q.sale&&a.property_id==q.property);
 const cur=checked(exact,await gateway(path,"GET",undefined,token));
 if(action==="advice-read")return cur;
 const {intent,version}=write.loose().parse(value);
 if(cur.version!==version)throw changed();
 if(action==="advice-link"){
  const {findingId,target_type,target_id}=write.extend({findingId:id,target_type:z.enum(["maintenance_request","due_diligence_item"]),target_id:id}).parse(value);
  if(!["ACCEPTED","REPORT_SUBMITTED"].includes(cur.status)||!cur.findings.some(f=>f.id===findingId&&!f.used_in_id))throw changed();
  return checked(exact.refine(a=>a.findings.some(f=>f.id===findingId&&f.used_in_type===target_type&&f.used_in_id===target_id)),await gateway(path+"/findings/"+findingId+"/use","POST",{target_type,target_id},token,{idempotencyKey:intent}));
 }
 const {command:c}=write.extend({command:decision}).parse(value);
 if(c.action==="APPOINT"&&(cur.status!=="QUOTING"||!cur.licence_ref||cur.quote_amount_minor==null||cur.conflict_declared&&!c.acknowledge_conflict||cur.quote_valid_until&&Date.parse(cur.quote_valid_until)<=Date.now()))throw changed();
 if(c.action==="ACCEPT_REPORT"&&(!cur.report_signed||!cur.report_media_id))throw changed();
 return checked(exact.refine(a=>{
  switch(c.action){
   case "CANCEL":return a.status==="CANCELLED"&&!a.data_room_grant_id;
   case "APPOINT":return a.status==="APPOINTED"&&a.fee_collection===c.fee_collection;
   case "DISPUTE_REPORT":return a.status==="DISPUTED";
   case "ACCEPT_REPORT":return a.status==="ACCEPTED"&&!a.data_room_grant_id;
   case "RATE":return a.rating===c.rating;
   case "GRANT_DATA_ROOM":return !!a.data_room_grant_id&&a.data_room_grant_id!==cur.data_room_grant_id;
   case "REVOKE_DATA_ROOM":return !a.data_room_grant_id;
  }
 }),await gateway(path,"PATCH",c,token,{idempotencyKey:intent,version}));
}
