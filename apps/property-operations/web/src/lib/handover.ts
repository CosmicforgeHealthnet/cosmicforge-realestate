import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";
import {roomData} from "./room-data";
import {mandateData} from "./mandate-data";

const revision=z.number().int().positive();
const draft=z.strictObject({
 workspaceId:id,mandateId:id,version:revision,intent:id,
 successor:id,successorVersion:revision,lead:id,reason:z.string().trim().min(5).max(1000),
 documents:z.array(z.object({id,version:revision,sha256:z.string().length(64)})).max(200),
 reports:z.array(id).max(100)
}).refine(v=>v.mandateId!==v.successor&&v.documents.length+v.reports.length>0&&
 new Set(v.documents.map(d=>d.id)).size===v.documents.length&&new Set(v.reports).size===v.reports.length);
const proof=z.object({id,from_mandate:id,to_mandate:id,evidence_ids:z.array(id),report_ids:z.array(id),created_at:z.iso.datetime({offset:true})});
export type HandoverReceipt=z.infer<typeof proof>;
export async function handOver(value:unknown,path:string,bearer:string){
 const {workspaceId,mandateId,version,successor,successorVersion,lead,documents,reports,reason,intent}=draft.parse(value);
 const read=(id:string)=>mandateData("mandate",{workspaceId,mandateId:id},path,bearer);
 const [from,to]=await Promise.all([read(mandateId),read(successor)]);
 const conflict=()=>new GatewayError(409,"VERSION_CONFLICT");
 if(!("provider_accepted_at" in from)||!from.provider_accepted_at||!["TERMINATED","COMPLETED","CLOSED","EXPIRED"].includes(from.state)||
    from.version!==version||!("lead_id" in to)||to.state!=="ACTIVE"||to.version!==successorVersion||to.lead_id!==lead)throw conflict();
 if(documents.length){
  const files=await roomData("room-documents",{workspaceId,mandateId},path,bearer);
  if(!("items" in files)||!documents.every(d=>files.items.some(v=>d.id===v.id&&d.version===v.version&&v.sha256===d.sha256&&!!v.media_id&&["PROVIDED","ACCEPTED"].includes(v.state))))throw conflict();
 }
 const evidence_ids=documents.map(v=>v.id);
 const same=(a:string[],b:string[])=>a.length===b.length&&a.every((v,i)=>v===b[i]);
 return checked(proof.refine(v=>v.from_mandate===mandateId&&v.to_mandate===successor&&same(v.evidence_ids,evidence_ids)&&same(v.report_ids,reports)),
  await gateway(path+"/mandates/"+mandateId+"/handover","POST",{to_mandate:successor,evidence_ids,report_ids:reports,reason},bearer,{idempotencyKey:intent}));
}
