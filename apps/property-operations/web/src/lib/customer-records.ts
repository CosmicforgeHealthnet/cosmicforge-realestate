import {z} from "zod";
import {id} from "./contracts";
import {checked,GatewayError} from "./gateway";

export const recordActions=new Set(["holder-passes","holder-pass","holder-issue","holder-step","holder-financing","holder-files","holder-share","holder-withdraw","holder-remedies","holder-answer"]);
const time=z.iso.datetime({offset:true}),rev=z.int().positive(),text=z.string(),scope=z.strictObject({workspaceId:id,propertyId:id});
const entry=z.object({by:text,action:text,note:text,at:time});
const deal=z.object({source_domain:text,kind:text,record_id:id});
const record=deal.extend({property_id:id});
const method=z.enum(["CODE","LOCKBOX","DIGITAL_KEY","KEY","CARD","IN_PERSON"]);
const purpose=z.enum(["VIEWING","CHECK_IN","OCCUPANCY","MAINTENANCE","MOVE_IN","MOVE_OUT"]);
const details={purpose,method,device:text.trim().max(200),manual_fallback:text.trim().max(1000),one_time:z.boolean(),starts_at:time,ends_at:time};
const pass=record.extend({id,...details,title:text,has_code:z.boolean(),reset_due:z.boolean(),device_failed_at:time.nullish(),
 state:z.enum(["NOT_YET","VALID","ENDED","COMPROMISED","USED","REVOKED"]),version:rev,created_at:time,history:z.array(entry).nullish()});
const finance=record.extend({request_id:id,status:z.enum(["PENDING","MET","NOT_MET","NO_LONGER_SHARED"]),updated_at:time});
const paper={category:z.enum(["TITLE","SURVEY","PLANNING","VALUATION","INSPECTION","TAX","LEGAL","FINANCIAL","SPECIFICATION","PROGRESS","OTHER"]),title:text.trim().min(3).max(200),expires_at:time};
const document=z.object({id,...paper,deal,property_id:id,withdrawn_at:time.nullish(),last_read_at:time.nullish(),reads:z.int().nonnegative(),created_at:time});
const remedy=record.extend({id,title:text,reason:text,wanted:text,statement:text,facts:z.unknown(),facts_support_it:z.boolean(),state:text,answer:text,
 amount_minor:rev.nullish(),currency:text.nullish(),due_on:time.nullish(),reference:text,answer_by:time,version:rev,updated_at:time,history:z.array(entry).nullish()});
export type AccessPass=z.infer<typeof pass>;
export type Financing=z.infer<typeof finance>;
export type SharedFile=z.infer<typeof document>;
export type Remedy=z.infer<typeof remedy>;
type Get=(path:string)=>Promise<unknown>;
type Post=(path:string,body:unknown,intent:string)=>Promise<unknown>;

export async function customerRecords(action:string,value:unknown,business:boolean,write:boolean,get:Get,post:Post){
 const {propertyId}=scope.strip().parse(value),source=business?"business-operations":"individual-owner";
 const suffix="?property_id="+propertyId,invalid=()=>new GatewayError(400,"INVALID_REQUEST"),stale=()=>new GatewayError(409,"VERSION_CONFLICT");
 const related=(v:{source_domain:string;property_id:string})=>v.source_domain===source&&v.property_id===propertyId;
 const grant=pass.refine(related),file=document.refine(v=>v.deal.source_domain===source&&v.property_id===propertyId),caseRow=remedy.refine(related);
 const list=async<T>(url:string,row:z.ZodType<T>)=>({...checked(z.object({items:z.array(row).max(200)}),await get(url+suffix)),write});
 const lookup=scope.extend({passId:id});
 const readPass=async(passId:string)=>checked(grant.refine(v=>v.id===passId),await get("/customer-access/"+passId));
 switch(action){
  case "holder-financing":return list("/financing-statuses",finance.refine(related));
  case "holder-files":return list("/customer-files",file);
  case "holder-remedies":return list("/remedies",caseRow);
  case "holder-passes":return list("/customer-access",grant);
  case "holder-pass":return {items:[await readPass(lookup.parse(value).passId)],write};
 }
 if(!write)throw new GatewayError(403,"PERMISSION_DENIED");
 const change=scope.extend({intent:id});
 if(action==="holder-issue"){
  const {intent,request:b}=change.extend({request:z.strictObject({...details,kind:z.enum(["viewing","tenancy","shortlet"]),record_id:id,code:text.trim().max(64)})}).parse(value);
  const start=new Date(b.starts_at),end=new Date(b.ends_at),limit=new Date(start);
  if(["VIEWING","MAINTENANCE","MOVE_IN","MOVE_OUT"].includes(b.purpose))limit.setUTCDate(start.getUTCDate()+1);
  else limit.setUTCFullYear(start.getUTCFullYear()+1);
  if(end<=start||end<=new Date()||end>limit||business&&b.kind==="shortlet"||
    ["CODE","LOCKBOX"].includes(b.method)!==!!b.code||["CODE","LOCKBOX","DIGITAL_KEY"].includes(b.method)&&b.manual_fallback.length<5)throw invalid();
  return checked(grant.refine(v=>v.record_id===b.record_id&&v.kind===b.kind&&v.method===b.method&&v.purpose===b.purpose&&v.has_code===!!b.code&&
   v.one_time===b.one_time&&Date.parse(v.starts_at)===+start&&Date.parse(v.ends_at)===+end),await post("/customer-access",{...b,property_id:propertyId},intent));
 }
 if(action==="holder-step"){
  const {intent,passId,step:b}=change.extend({passId:id,step:z.strictObject({version:rev,action:z.enum(["HANDED_OVER","RETURNED","COMPROMISED","DEVICE_FAILED","MANUAL_ACCESS","DEVICE_WORKS","REVOKE","RESET_DONE"]),note:text.trim().max(1000)})}).parse(value);
  const old=await readPass(passId);
  if(old.version!==b.version)throw stale();
  if(b.action==="REVOKE"&&b.note.length<5)throw invalid();
  return checked(grant.refine(v=>v.id===passId&&v.version===b.version+1&&v.record_id===old.record_id),await post("/customer-access/"+passId+"/steps",b,intent));
 }
 if(action==="holder-share"){
  const {intent,request:b}=change.extend({request:z.strictObject({...paper,kind:text,record_id:id,media_id:id})}).parse(value);
  const max=new Date();max.setUTCFullYear(max.getUTCFullYear()+1);
  if(!(business?["tenancy","sale_transaction","land_transaction","development_allocation"]:["tenancy","sale","shortlet"]).includes(b.kind)||
    Date.parse(b.expires_at)<=Date.now()||Date.parse(b.expires_at)>+max)throw invalid();
  return checked(file.refine(v=>v.deal.record_id===b.record_id&&v.deal.kind===b.kind&&!v.withdrawn_at&&v.category===b.category),await post("/customer-files",{...b,property_id:propertyId},intent));
 }
 if(action==="holder-withdraw"){
  const {intent,fileId}=change.extend({fileId:id}).parse(value);
  if(!(await list("/customer-files",file)).items.some(v=>v.id===fileId&&!v.withdrawn_at))throw stale();
  return checked(file.refine(v=>v.id===fileId&&!!v.withdrawn_at),await post("/customer-files/"+fileId+"/withdraw",{},intent));
 }
 if(action!=="holder-answer")throw invalid();
 const {intent,remedyId,step:b}=change.extend({remedyId:id,step:z.strictObject({version:rev,action:z.enum(["OFFER","REFUSE","DONE"]),note:text.trim().max(2000),
  amount_minor:rev.optional(),currency:z.string().regex(/^[A-Z]{3}$/).optional(),due_on:z.iso.date().optional(),reference:text.trim().max(200).optional()})}).parse(value);
 const old=(await list("/remedies",caseRow)).items.find(v=>v.id===remedyId);
 if(!old||old.version!==b.version||!(b.action==="DONE"?old.state==="ACCEPTED":["ASKED","OFFERED"].includes(old.state)))throw stale();
 if((b.action==="DONE"?(b.reference?.length??0)<3:b.note.length<10)||!!b.amount_minor!==!!b.currency||
  b.action!=="OFFER"&&(b.amount_minor||b.due_on)||b.action==="OFFER"&&!b.amount_minor&&!b.due_on&&["REFUND","COMPENSATION","CANCEL_WITH_REFUND"].includes(old.wanted))throw invalid();
 const state={OFFER:"OFFERED",REFUSE:"REFUSED",DONE:"DONE"}[b.action];
 return checked(caseRow.refine(v=>v.id===remedyId&&v.version===b.version+1&&v.state===state),await post("/remedies/"+remedyId+"/steps",b,intent));
}
