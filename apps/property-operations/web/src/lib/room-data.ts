import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";
import {mandateData} from "./mandate-data";

const time=z.iso.datetime({offset:true}),natural=z.number().int().nonnegative(),positive=z.number().int().positive();
const item=z.object({id,mandate_id:id,label:z.string(),category:z.string(),state:z.string(),version:positive,
 revision:natural,client_visible:z.literal(true),confidentiality:z.literal("STANDARD"),required:z.boolean(),requested_from:z.string(),
 media_id:id.nullable(),mime_type:z.string(),size_bytes:natural,sha256:z.string(),due_on:time.nullable(),reason:z.string(),provenance:z.string()});
const upload=z.object({method:z.literal("PUT"),url:z.url(),headers:z.record(z.string(),z.string()).nullish()});
const parts=z.object({part_size_bytes:positive,part_count:positive,received:z.array(positive).nullable(),next:z.array(upload.extend({number:positive,size_bytes:positive,expires_at:time})),expires_at:time});
const base=z.strictObject({workspaceId:id,mandateId:id});
const read=base.extend({documentId:id,version:positive});
const write=read.extend({intent:id});
const file=base.extend({mediaId:id});
const initiation=write.extend({filename:z.string().min(1).max(200).regex(/^[^/\\\x00-\x1f]+$/),size_bytes:positive.max(15*1024*1024),mime_type:z.enum(["application/pdf","image/jpeg","image/png"]),checksum_sha256:z.string().regex(/^[a-f0-9]{64}$/)});
const media=z.object({media_id:id,status:z.string()});
const grant=z.object({access_id:id,method:z.literal("GET"),expires_at:time,url:z.url(),watermark:z.string(),sha256:z.string().length(64)});
export type SharedItem=z.infer<typeof item>;
export type Parts=z.infer<typeof parts>;
export type FileLink=z.infer<typeof grant>;
export const documentActions=new Set(["room-documents","room-upload","room-parts","room-complete","room-scan","room-attach","room-file"]);
export async function roomData(action:string,value:unknown,path:string,bearer:string){
 const {mandateId,workspaceId}=base.strip().parse(value);
 const get=(route:string)=>gateway(path+route,"GET",undefined,bearer);
 const post=(route:string,body:unknown,intent:string)=>gateway(path+route,"POST",body,bearer,{idempotencyKey:intent});
 if(["room-scan","room-complete","room-parts"].includes(action)){
  const {mediaId}=file.strip().parse(value);
  const target="/files/"+mediaId;
  if(action==="room-parts"){file.parse(value);return checked(parts,await get(target+"/parts"));}
  if(action==="room-scan")file.parse(value);
  return checked(media.refine(m=>m.media_id===mediaId),action==="room-scan"?await get(target):
    await post(target+"/complete",{},file.extend({intent:id}).parse(value).intent));
 }
 const result=checked(z.object({items:z.array(item.refine(v=>v.mandate_id===mandateId)).max(500).nullable()}),await get("/mandates/"+mandateId+"/evidence"));
 if(action==="room-documents"){base.parse(value);return {items:result.items??[]};}
 const {documentId,version,intent}=write.strip().parse(value);
 const target=result.items?.find(v=>v.id===documentId&&v.version===version);
 const conflict=()=>new GatewayError(409,"VERSION_CONFLICT");
 if(!target)throw conflict();
 const route="/evidence/"+documentId;
 if(action==="room-file"){
  const {purpose}=write.extend({purpose:z.string().trim().min(3).max(100)}).parse(value);
  if(!target.media_id||target.state==="QUARANTINED")throw conflict();
  const link=checked(grant,await post(route+"/download",{purpose},intent));
  const url=new URL(link.url),local=(u:URL)=>["127.0.0.1","localhost","[::1]"].includes(u.hostname);
  if(link.sha256!==target.sha256||Date.parse(link.expires_at)<=Date.now()||url.username||url.password||url.hash||
    (url.protocol!=="https:"&&!(url.protocol==="http:"&&local(url)&&local(new URL(process.env.PO_GATEWAY_URL!)))))throw new GatewayError(502,"INVALID_GATEWAY_RESPONSE");
  return link;
 }
 if(target.requested_from!=="CLIENT")throw conflict();
 const mandate=await mandateData("mandate",{workspaceId,mandateId},path,bearer);
 if(!("state" in mandate)||!["ACTIVE","PAUSED"].includes(mandate.state))throw conflict();
 if(action==="room-upload"){
  const {filename,mime_type,size_bytes,checksum_sha256}=initiation.parse(value);
  return checked(z.object({media_id:id,parts:z.object({part_size_bytes:positive,part_count:positive})}),await post("/files",
    {filename,mime_type,size_bytes,checksum_sha256,resumable:true},intent));
 }
 const {mediaId,provenance}=write.extend({mediaId:id,provenance:z.string().trim().min(3).max(500)}).parse(value);
 const status=checked(media,await get("/files/"+mediaId));
 if(status.media_id!==mediaId||status.status!=="READY")throw conflict();
 return checked(item.refine(v=>v.id===documentId&&v.media_id===mediaId&&v.mandate_id===mandateId&&v.revision>target.revision&&v.state==="PROVIDED"),
    await post(route+"/file",{media_id:mediaId,provenance},intent));
}
