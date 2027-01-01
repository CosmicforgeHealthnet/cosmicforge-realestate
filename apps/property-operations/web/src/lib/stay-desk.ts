import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError,prefix} from "./gateway";

const states=z.enum(["OPEN","ACKNOWLEDGED","DECLINED","DONE","WITHDRAWN"]);
const choice=z.enum(["ACKNOWLEDGED","DECLINED","DONE"]);
const row=z.object({
 id, property_id:id,reservation_id:id,stay_id:id.nullish(),guest_request_id:id.optional(),
 kind:z.string().min(1),state:states,version:z.int().positive(),statement:z.string(),
 details:z.object({date_from:z.iso.date().optional(),date_to:z.iso.date().optional(),rooms:z.int().positive().optional()}).nullish(),
 answer:z.string(),outcome_reference:z.string(),created_at:z.iso.datetime({offset:true}),
});
export type GuestAsk=z.infer<typeof row>;
export type DeskPage={items:GuestAsk[];write:boolean};
const target=z.strictObject({workspaceId:id,propertyId:id,canonical:id,offset:z.int().min(0).max(100000).multipleOf(20),all:z.boolean()});
const writeSchema=target.extend({requestId:id,reservation:id,version:z.int().positive(),intent:id,state:choice,
 answer:z.string().trim().refine(v=>Buffer.byteLength(v)<=2000),outcome:z.string().trim().refine(v=>Buffer.byteLength(v)<=300)
}).refine(v=>v.state==="ACKNOWLEDGED"||v.answer.length>=3);

export async function stayDesk(action:string,value:unknown,token:string,write:boolean){
 const send=action==="guest-answer";
 if(send&&!write)throw new GatewayError(403,"PERMISSION_DENIED");
 const command=send?writeSchema.parse(value):undefined;
 const {propertyId,canonical,offset,all}=command??target.parse(value);
 const root=prefix+"/business/stay-desk/requests";
 const options={canonicalProperty:canonical};
 const scoped=row.refine(v=>v.property_id===propertyId);
 const list=checked(z.object({offset:z.literal(offset),limit:z.literal(20),items:z.array(scoped).max(20)})
   .refine(p=>new Set(p.items.map(v=>v.id)).size===p.items.length&&p.items.every(v=>all||v.state==="OPEN"||v.state==="ACKNOWLEDGED")),
   await gateway(root+"?property_id="+canonical+"&limit=20&offset="+offset+(all?"&view=ALL":""),"GET",undefined,token,options));
 if(!command)return {...list,write};
 const {requestId,reservation,version,state,answer,outcome,intent}=command;
 const item=list.items.find(r=>r.id===requestId&&r.reservation_id===reservation&&r.version===version);
 if(!item||!(item.state==="OPEN"||item.state==="ACKNOWLEDGED"&&state!=="ACKNOWLEDGED"))throw new GatewayError(409,"VERSION_CONFLICT");
 return checked(scoped.refine(r=>r.id===requestId&&r.reservation_id===reservation&&r.version===version+1&&r.state===state),
  await gateway(root+"/"+requestId+"/answer","POST",{version,state,answer,...(outcome?{outcome_reference:outcome}:{})},token,{...options,idempotencyKey:intent}));
}
