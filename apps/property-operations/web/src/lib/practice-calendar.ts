import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";

const text=z.string(),time=z.iso.datetime({offset:true}),amount=z.number().int(),version=amount.positive();
const booking=z.object({
 id,version,state:text,account_id:id,mandate_id:id.nullable(),request_id:id.nullable(),
 kind:z.enum(["CONSULTATION","DOCUMENT_REVIEW","SITE_VISIT","REGISTRY_VISIT","CLOSING"]),
 mode:z.enum(["REMOTE","IN_PERSON"]),title:text,starts_at:time,ends_at:time,timezone:text,
 directions:text,access_requirements:text,attendee_name:text,attendee_authority:text,representative_id:id.nullable(),
 reschedules:amount.nonnegative(),reason:text,
}).refine(v=>(v.mandate_id||v.request_id)&&Date.parse(v.ends_at)>Date.parse(v.starts_at));
const work=z.object({id,title:text,practice:text,state:text,service:text,property_ref:id.nullable(),project_ref:id.nullable()});
const step=z.object({id,mandate_id:id,title:text,kind:text,state:text,at:time,timezone:text,remote:z.boolean(),action:text,currency:text,amount_minor:amount});
const totals=z.object({currency:text.regex(/^[A-Z]{3}$/),awaiting_approval_minor:amount,approved_minor:amount,paid_minor:amount,refunded_minor:amount,disputed_minor:amount});
const view=z.object({mandates:z.array(work).max(200).nullable().transform(v=>v??[]),steps:z.array(step).max(300).nullable().transform(v=>v??[]),
 money:z.array(totals).nullable().transform(v=>v??[]),more:z.boolean(),decisions:text});
export type Booking=z.infer<typeof booking>;
export type WorkTimeline=z.infer<typeof view>;
export const calendarActions=new Set(["practice-calendar","practice-answer","practice-timeline"]);
const scoped=z.strictObject({workspaceId:id});
const paged=scoped.extend({cursor:text.min(1).max(512).optional()});

export async function calendarData(action:string,value:unknown,path:string,bearer:string){
 const params=new URLSearchParams();
 if(action==="practice-timeline"){
  const {property,project}=scoped.extend({property:id.optional(),project:id.optional()}).parse(value);
  if(property)params.set("property_ref",property);
  if(project)params.set("project_ref",project);
  return checked(view.refine(v=>{
   const ids=new Set(v.mandates.map(m=>m.id));
   return v.mandates.every(m=>(!property||m.property_ref===property.toLowerCase())&&(!project||m.project_ref===project.toLowerCase()))&&v.steps.every(s=>ids.has(s.mandate_id));
  }),await gateway(path+"/timeline?"+params,"GET",undefined,bearer));
 }
 const {cursor}=paged.strip().parse(value);
 params.set("limit","20");
 if(cursor)params.set("cursor",cursor);
 const page=checked(z.object({items:z.array(booking).max(20),next_cursor:text.min(1).max(512).nullable()}).refine(p=>!p.next_cursor||p.next_cursor!==cursor),
 await gateway(path+"/bookings?"+params,"GET",undefined,bearer));
 if(action==="practice-calendar")return page;
 const {intent,record,decision,scope,reason,access}=paged.extend({intent:id,record:booking,decision:z.enum(["CONFIRMED","CANCELLED"]),
 scope:text.trim().max(500),reason:text.trim().max(500),access:z.boolean()}).parse(value);
 const current=page.items.find(b=>b.id===record.id&&b.version===record.version);
 const cancelled=decision==="CANCELLED";
 if(!current||JSON.stringify(current)!==JSON.stringify(record)||
 !(current.state==="PROPOSED"||cancelled&&["CONFIRMED","IN_PROGRESS"].includes(current.state))||
 (access?(cancelled||current.kind!=="SITE_VISIT"||scope.length<3):scope!=="")||!cancelled&&reason!=="")
 throw new GatewayError(409,"VERSION_CONFLICT");
 return checked(booking.refine(v=>v.id===record.id&&v.state===decision&&v.version>record.version&&v.mandate_id===record.mandate_id&&v.request_id===record.request_id),
 await gateway(path+"/bookings/"+record.id+"/answer","POST",{version:record.version,state:decision,allows_access:access,scope,reason},bearer,{idempotencyKey:intent}));
}
