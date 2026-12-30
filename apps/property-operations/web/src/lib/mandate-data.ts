import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";

const instant=z.iso.datetime({offset:true}).nullable();
const amount=z.number().int().nonnegative();
const record={id,state:z.string(),version:z.number().int().positive()};
const base=z.object({...record,lead_id:id.optional(),request_id:id.nullable(),title:z.string(),service:z.string(),jurisdiction:z.string(),
 property_ref:id.nullable(),property_label:z.string(),currency:z.string().regex(/^[A-Z]{3}$/),
 fee_minor:amount,expense_cap_minor:amount,source_fee:z.boolean(),client_accepted_by:z.string(),
 client_accepted_at:instant,provider_accepted_at:instant,starts_on:instant,ends_on:instant,
 end_reason:z.string(),completed_at:instant});
const member=z.object({mandate_id:id,account_id:id,role:z.string(),discipline:z.string(),active:z.boolean()});
const change=z.object({...record,mandate_id:id,kind:z.string(),description:z.string(),amount_minor:amount,
 ends_on:instant,digest:z.string().length(64),answered_at:instant});
const mandate=base.extend({members:z.array(member).max(100).nullable(),changes:z.array(change).max(100).nullable()})
 .refine(m=>[...m.members??[],...m.changes??[]].every(x=>x.mandate_id===m.id));
export type Mandate=z.infer<typeof mandate>;
export type MandateRow=z.infer<typeof base>;
export type Revision=z.infer<typeof change>;
export const mandateActions=new Set(["mandates","mandate","mandate-answer","mandate-end"]);
export async function mandateData(action:string,value:unknown,path:string,bearer:string){
 const root=path+"/mandates";
 if(action==="mandates"){
   const {cursor}=z.strictObject({workspaceId:id,cursor:z.string().min(1).max(512).optional()}).parse(value);
   const filters=new URLSearchParams({limit:"20"});
   if(cursor)filters.set("cursor",cursor);
   return checked(z.object({items:z.array(base).max(20),next_cursor:z.string().nullable()}).refine(v=>!v.next_cursor||v.next_cursor!==cursor),await gateway(root+"?"+filters,"GET",undefined,bearer));
 }
 const ref=z.object({workspaceId:id,mandateId:id});
 const {mandateId}=ref.parse(value);
 const route=root+"/"+mandateId;
 const m=checked(mandate.refine(m=>m.id===mandateId),await gateway(route,"GET",undefined,bearer));
 if(action==="mandate")return m;
 const expected=ref.extend({intent:id,version:z.number().int().positive()});
 const {intent,version}=expected.parse(value);
 const changed=()=>new GatewayError(409,"VERSION_CONFLICT");
 if(m.version!==version)throw changed();
 const post=(part:string,body:object)=>gateway(route+part,"POST",body,bearer,{idempotencyKey:intent});
 if(action==="mandate-end"){
   const {reason}=expected.extend({reason:z.string().trim().min(5).max(500)}).strict().parse(value);
   if(!["PENDING","ACTIVE","PAUSED"].includes(m.state))throw changed();
   return checked(base.refine(v=>v.id===mandateId&&v.state==="TERMINATED"),await post("/terminate",{reason}));
 }
 const {changeId,digest,accept}=expected.extend({changeId:id,digest:z.string().length(64),accept:z.boolean()}).strict().parse(value);
 const x=m.changes?.find(v=>v.id===changeId&&v.state==="PROPOSED"&&v.digest===digest);
 if(!x||!(["ACTIVE","PAUSED"].includes(m.state)||m.state==="EXPIRED"&&x.kind==="EXTENSION"))throw changed();
 return checked(change.refine(v=>v.mandate_id===mandateId&&v.id===changeId&&v.digest===digest&&v.state===(accept?"ACCEPTED":"DECLINED")),
   await post("/changes/"+changeId+"/answer",{digest,accept}));
}
