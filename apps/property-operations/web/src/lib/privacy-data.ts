import {z} from "zod";
import {checked,gateway,GatewayError} from "./gateway";
import {id} from "./contracts";
import {reportData} from "./report-data";
import {reportDetail} from "./report-contracts";

export const privacyActions=new Set(["privacy-preferences","privacy-consent","privacy-list","privacy-open","privacy-read","privacy-verify","privacy-report"]);
const purpose=z.enum(["MARKETING_EMAIL","MARKETING_SMS","MARKETING_PUSH","PRODUCT_ANALYTICS","AI_INSIGHTS","PARTNER_FINANCING","PARTNER_INSURANCE","PUBLIC_OWNER_PROFILE"]);
const requestType=z.enum(["ACCESS","EXPORT","CORRECTION","DELETION","OBJECTION","RESTRICTION"]);
const time=z.iso.datetime({offset:true}),version=z.string().trim().min(1).max(40);
const consent=z.object({purpose,decision:z.enum(["GRANTED","WITHDRAWN","EXPIRED"]),policy_version:version,expires_at:time.nullish(),decided_at:time});
const privacy=z.object({id,request_type:requestType,status:z.enum(["SUBMITTED","VERIFIED_REQUESTER","PROCESSING","PARTIALLY_FULFILLED","FULFILLED","DENIED_WITH_REASON","CLOSED"]),
 details:z.string().nullish(),verified_at:time.nullish(),due_at:time,report_id:id.nullish(),decision_reason:z.string().nullish(),retained_categories:z.array(z.string()),decided_at:time.nullish(),version:z.int().positive(),created_at:time});
export type PrivacyCase=z.infer<typeof privacy>;
export type PrivacyPreferences={notice:{version:string;text:string}|null;items:z.infer<typeof consent>[]};
const conflict=()=>new GatewayError(409,"VERSION_CONFLICT");
const notice=()=>{
 const parsed=z.object({version,text:z.string().trim().min(1).max(50000)}).safeParse({
   version:process.env.OWNESTO_PRIVACY_VERSION,text:process.env.OWNESTO_PRIVACY_NOTICE
 });
 return parsed.success?parsed.data:null;
};

export async function privacyData(action:string,value:unknown,bearer:string){
 const root="/api/v1/owner/privacy/",path=root+"requests";
 async function list<T extends z.ZodType>(url:string,model:T){
  return checked(z.object({data:z.array(model),page:z.object({has_more:z.literal(false)})}),
    await gateway(url,"GET",undefined,bearer,{paginated:true})).data;
 }
 if(action==="privacy-preferences"){
   z.strictObject({}).parse(value);
   return {notice:notice(),items:await list(root+"consents",consent)};
 }
 if(action==="privacy-consent"){
   const {intent,previous,input}=z.strictObject({intent:id,previous:time.nullable(),input:z.strictObject({
     purpose,decision:z.enum(["GRANTED","WITHDRAWN"]),policy_version:version,expires_at:time.optional()
   })}).parse(value);
   const existing=(await list(root+"consents",consent)).find(c=>c.purpose===input.purpose);
   if((existing?.decided_at??null)!==previous)throw conflict();
   if(input.decision==="GRANTED"){
    if(!notice()||notice()!.version!==input.policy_version||input.expires_at&&Date.parse(input.expires_at)<=Date.now())throw conflict();
   }else if(!existing||existing.decision!=="GRANTED"||input.expires_at||input.policy_version!==existing.policy_version)throw conflict();
   return checked(consent.refine(c=>c.purpose===input.purpose&&c.decision===input.decision&&c.policy_version===input.policy_version&&
     (input.expires_at?!!c.expires_at&&Date.parse(input.expires_at)===Date.parse(c.expires_at):!c.expires_at)),
     await gateway(root+"consents","POST",input,bearer,{idempotencyKey:intent}));
 }
 if(action==="privacy-list"){z.strictObject({}).parse(value);return list(path,privacy);}
 if(action==="privacy-open"){
   const {intent,input}=z.strictObject({intent:id,input:z.strictObject({request_type:requestType,details:z.string().trim().max(4000).optional()})}).parse(value);
   return checked(privacy.refine(r=>r.request_type===input.request_type&&["SUBMITTED","VERIFIED_REQUESTER"].includes(r.status)),
     await gateway(path,"POST",input,bearer,{idempotencyKey:intent}));
 }
 const key=z.strictObject({requestId:id});
 const {requestId}=key.loose().parse(value);
 const route=path+"/"+requestId;
 const current=checked(privacy.refine(r=>r.id===requestId),await gateway(route,"GET",undefined,bearer));
 if(action==="privacy-read"){key.parse(value);return current;}
 if(action==="privacy-report"){
   const {reportId}=key.extend({reportId:id}).parse(value);
   if(current.report_id!==reportId||!["ACCESS","EXPORT"].includes(current.request_type))throw conflict();
   return checked(reportDetail.refine(r=>r.report_type==="PRIVACY_EXPORT"&&r.id===reportId),await reportData("owner-report",{reportId},bearer));
 }
 const {intent,revision}=key.extend({intent:id,revision:z.int().positive()}).parse(value);
 if(current.status!=="SUBMITTED"||current.version!==revision)throw conflict();
 return checked(privacy.refine(r=>r.id===requestId&&r.status==="VERIFIED_REQUESTER"&&!!r.verified_at),
   await gateway(route+"/verify","POST",{},bearer,{idempotencyKey:intent}));
}
