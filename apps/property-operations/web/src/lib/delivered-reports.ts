import {createHash} from "node:crypto";
import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";

const time=z.iso.datetime({offset:true}),digest=z.string().regex(/^[a-f0-9]{64}$/i);
const row=z.object({id,mandate_id:id,revision:z.number().int().positive(),kind:z.string(),title:z.string(),
 state:z.string(),manifest_digest:digest,valid_until:time.nullable(),delivered_at:time,signed_at:time});
const proof=z.object({content_intact:z.boolean(),manifest_intact:z.boolean(),signatures_valid:z.boolean(),current:z.boolean(),
 signature_class:z.string(),legal_equivalence:z.string()});
const signed=z.object({title:z.string(),kind:z.string(),language:z.string(),outcome:z.string(),blocking:z.boolean(),valid_until:time.nullable(),
 mandate:z.object({id,title:z.string(),property_label:z.string(),property_ref:id.nullable()}),
 body:z.object({summary:z.string(),plain_summary:z.string(),methodology:z.string(),assumptions:z.array(z.string()).nullable(),
 findings:z.array(z.object({title:z.string(),detail:z.string(),severity:z.string(),recommendation:z.string()})).nullable(),
 conclusion:z.string(),limitations:z.string(),reliance:z.string()})});
const manifest=z.object({report_id:id,mandate_id:id,revision:z.number().int(),content_sha256:digest,
 attachments:z.array(z.object({evidence_id:id,label:z.string(),mime_type:z.string(),sha256:digest,size_bytes:z.number().int().nonnegative()})).nullable()});
const record=row.extend({content:z.string(),manifest:z.string(),acknowledged_at:time.nullable(),integrity:proof.nullable(),
 signatures:z.array(z.object({id,report_id:id,account_id:id,discipline:z.string(),manifest_digest:digest,created_at:time})).nullable(),
 reviews:z.array(z.object({id,report_id:id,side:z.literal("CLIENT"),outcome:z.string(),notes:z.string(),created_at:time})).nullable()});
const base=z.strictObject({workspaceId:id});
const read=base.extend({reportId:id,mandateId:id,digest});
const ref=z.object({id,state:z.string()});
const command=read.extend({intent:id});
const link=z.object({url:z.url(),method:z.literal("GET"),expires_at:time,sha256:digest,watermark:z.string(),access_id:id});
const hash=(v:string)=>createHash("sha256").update(v).digest("hex");
export type DeliveredRow=z.infer<typeof row>;
export type Delivered=Omit<z.infer<typeof record>,"content"|"manifest">&{content:z.infer<typeof signed>;files:NonNullable<z.infer<typeof manifest>["attachments"]>;intact:boolean};
export type FileGrant=z.infer<typeof link>;
export const deliveredActions=new Set(["delivered-reports","delivered-report","report-receipt","report-question","report-attachment"]);

export async function deliveredData(action:string,value:unknown,path:string,bearer:string){
 const root=path+"/reports";
 if(action==="delivered-reports"){
  const {cursor}=base.extend({cursor:z.string().min(1).max(512).optional()}).parse(value);
  const filters=new URLSearchParams({limit:"20"});
  if(cursor)filters.set("cursor",cursor);
  return checked(z.object({items:z.array(row).max(20),next_cursor:z.string().nullable()}).refine(r=>!r.next_cursor||r.next_cursor!==cursor),
   await gateway(root+"?"+filters,"GET",undefined,bearer));
 }
 const input=read.strip().parse(value);
 const route=root+"/"+input.reportId;
 const report=readSignedReport(await gateway(route,"GET",undefined,bearer),input);
 const {intact,...r}=report;
 if(action==="delivered-report"){
  read.parse(value);
  return report;
 }
 const current=intact&&r.integrity?.current&&r.state==="SIGNED";
 if(action!=="report-question"&&!current)throw new GatewayError(409,"REPORT_CHANGED");
 if(action==="report-attachment"){
  const {fileId,purpose,intent}=command.extend({fileId:id,purpose:z.string().trim().min(3).max(100)}).parse(value);
  const file=r.files.find(f=>f.evidence_id===fileId);
  if(!file)throw new GatewayError(403,"PERMISSION_DENIED");
  const result=checked(link,await gateway(route+"/files/"+fileId+"/download","POST",{purpose},bearer,{idempotencyKey:intent}));
  const url=new URL(result.url);
  const local=(u:URL)=>["127.0.0.1","localhost","[::1]"].includes(u.hostname);
  if(result.sha256!==file.sha256||Date.parse(result.expires_at)<=Date.now()||url.username||url.password||url.hash||
    (url.protocol!=="https:"&&!(url.protocol==="http:"&&local(url)&&local(new URL(process.env.PO_GATEWAY_URL!)))))throw new GatewayError(502,"INVALID_GATEWAY_RESPONSE");
  return result;
 }
 const query=action==="report-question";
 const cmd=query?command.extend({notes:z.string().trim().min(5).max(3000)}).parse(value):command.parse(value);
 if(!query&&r.acknowledged_at)throw new GatewayError(409,"REPORT_CHANGED");
 return checked(ref.refine(x=>x.id===r.id),await gateway(route+(query?"/query":"/acknowledge"),"POST",
   "notes" in cmd?{notes:cmd.notes}:{manifest_digest:r.manifest_digest},bearer,{idempotencyKey:cmd.intent}));
}

export function readSignedReport(response:unknown,input:{reportId:string;mandateId?:string;digest:string}):Delivered{
 const {content,manifest:raw,...r}=checked(record,response);
 if(r.id!==input.reportId||(input.mandateId!==undefined&&r.mandate_id!==input.mandateId)||r.manifest_digest!==input.digest)throw new GatewayError(409,"REPORT_CHANGED");
 const data=checked(signed,JSON.parse(content)),m=checked(manifest,JSON.parse(raw));
 if(m.report_id!==r.id||m.mandate_id!==r.mandate_id||data.mandate.id!==r.mandate_id||m.revision!==r.revision||
    r.reviews?.some(v=>v.report_id!==r.id)||r.signatures?.some(v=>v.report_id!==r.id))throw new GatewayError(502,"INVALID_GATEWAY_RESPONSE");
 const intact=!!(r.integrity?.content_intact&&r.integrity.manifest_intact&&r.integrity.signatures_valid&&
   hash(raw)===r.manifest_digest&&hash(content)===m.content_sha256&&r.signatures?.length&&r.signatures.every(s=>s.manifest_digest===r.manifest_digest));
 return {...r,content:data,files:m.attachments??[],intact};
}
