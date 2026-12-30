import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";

const timestamp=z.iso.datetime({offset:true}).nullable();
const item=z.object({id,mandate_id:id,version:z.number().int().positive(),state:z.string()});
const question=item.extend({
  item_id:id.nullable(),side:z.enum(["PROVIDER","CLIENT"]),question:z.string(),answer:z.string(),answered_at:timestamp,
});
const safety=item.extend({
  title:z.string(),advice:z.string(),case_id:id,acknowledged_at:timestamp,resolution:z.string(),resolved_at:timestamp,
});
const decision=item.extend({
  subject_type:z.string(),subject_id:id,title:z.string(),detail:z.record(z.string(),z.json()),
  digest:z.string().regex(/^[0-9a-f]{64}$/i),amount_minor:z.number().int(),currency:z.string().regex(/^([A-Z]{3})?$/),
  decided_at:timestamp,reason:z.string(),
}).refine(v=>v.currency!==""||v.amount_minor===0);
const formats={questions:question,escalations:safety,approvals:decision};
const page=z.strictObject({workspaceId:id,mandateId:id,section:z.enum(["questions","escalations","approvals"]),cursor:z.string().min(1).max(512).optional()});
const selected=page.extend({intent:id,recordId:id,version:z.number().int().positive()});
export type DeskSection=keyof typeof formats;
export type DeskItem=z.infer<(typeof formats)[DeskSection]>;
export const deskActions=new Set(["mandate-register","mandate-ask","mandate-reply","mandate-acknowledge","mandate-decide"]);

export async function deskData(action:string,value:unknown,path:string,bearer:string){
 const {mandateId,section,cursor}=page.strip().parse(value);
 const root=path+"/mandates/"+mandateId;
 const read=async()=>{
    const params=new URLSearchParams({limit:"20"});
    if(cursor)params.set("cursor",cursor);
    const schema=z.object({items:z.array(formats[section]).max(20),next_cursor:z.string().min(1).max(512).nullable()})
      .refine(v=>v.items.every(x=>x.mandate_id===mandateId)&&(!v.next_cursor||v.next_cursor!==cursor));
    return checked(schema,await gateway(root+"/"+section+"?"+params,"GET",undefined,bearer));
 };
 if(action==="mandate-register"){
   page.parse(value);
   return read();
 }
 if(action==="mandate-ask"){
   const input=page.extend({intent:id,section:z.literal("questions"),text:z.string().trim().min(5).max(3000),itemId:id.optional()}).parse(value);
   return checked(question.refine(x=>x.mandate_id===mandateId&&x.side==="CLIENT"&&x.state==="OPEN"&&x.item_id===(input.itemId??null)),
     await gateway(root+"/questions","POST",{question:input.text,item_id:input.itemId},bearer,{idempotencyKey:input.intent}));
 }
 const {intent,recordId,version}=selected.strip().parse(value);
 const changed=()=>new GatewayError(409,"VERSION_CONFLICT");
 const row=(await read()).items.find(x=>x.id===recordId&&x.version===version);
 if(!row)throw changed();
 const post=(route:string,body:object)=>gateway(route,"POST",body,bearer,{idempotencyKey:intent});
 const matches=(v:DeskItem)=>v.mandate_id===mandateId&&v.id===recordId;
 if(action==="mandate-reply"){
   const {text}=selected.extend({section:z.literal("questions"),text:z.string().trim().min(1).max(5000)}).parse(value);
   if(!("side" in row)||row.side!=="PROVIDER"||row.state!=="OPEN")throw changed();
   return checked(question.refine(v=>matches(v)&&v.state==="ANSWERED"&&v.side==="PROVIDER"),
    await post(root+"/questions/"+recordId+"/answer",{answer:text}));
 }
 if(action==="mandate-acknowledge"){
   selected.extend({section:z.literal("escalations")}).parse(value);
   if(!("advice" in row)||row.state!=="OPEN")throw changed();
   return checked(safety.refine(v=>matches(v)&&v.state==="ACKNOWLEDGED"&&v.acknowledged_at!==null),
    await post(path+"/escalations/"+recordId+"/acknowledge",{}));
 }
 if(action!=="mandate-decide")throw changed();
 const {approve,digest,text}=selected.extend({section:z.literal("approvals"),approve:z.boolean(),digest:z.string().length(64),text:z.string().trim().max(1000)}).parse(value);
 if(!("digest" in row)||row.state!=="PENDING"||row.digest!==digest)throw changed();
 return checked(decision.refine(v=>matches(v)&&v.digest===digest&&v.state===(approve?"APPROVED":"DECLINED")),
    await post(path+"/approvals/"+recordId+"/decide",{approve,digest,reason:text}));
}
