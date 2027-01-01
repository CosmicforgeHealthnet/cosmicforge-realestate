import {z} from "zod";
import {id,type Workspace} from "./contracts";
import {checked,gateway,GatewayError,prefix} from "./gateway";
import {governance,type Authority} from "./governance";
import {customerRecords,recordActions} from "./customer-records";
import {identityData} from "./verification-data";

const attachments=["customer-upload","customer-upload-complete","customer-file"];
import {stayDesk} from "./stay-desk";
export const customerActions=new Set(["guest-queue","guest-answer",...recordActions,"deal-upload","deal-upload-complete","deal-file",...attachments,"tenant-works","tenant-works-file","tenant-works-answer","customer-properties","customer-conversations","customer-reviews","customer-answer","customer-thread","customer-change","customer-download"]);
const time=z.iso.datetime({offset:true}),rev=z.number().int().positive();
const thread=z.object({
 id,record_id:id,property_id:id,title:z.string(),customer_name:z.string(),kind:z.string(),unread:z.int().nonnegative(),
 i_shared_contact:z.boolean(),they_shared_contact:z.boolean(),their_contact:z.string().nullish(),
 open:z.boolean(),version:rev,created_at:time,updated_at:time,
}).transform(t=>({...t,their_contact:t.i_shared_contact&&t.they_shared_contact?t.their_contact:null}));
const side=z.enum(["CUSTOMER","HOLDER"]),mode=z.enum(["VOICE","VIDEO"]);
const page=z.object({conversation:thread,next_before:id.nullish(),
 messages:z.array(z.object({id,side,mine:z.boolean(),body:z.string(),files:z.int().min(0).max(5),warnings:z.array(z.string()),created_at:time})
  .refine(m=>m.mine===(m.side==="HOLDER"))).max(20),
 calls:z.array(z.object({id,mode,asked_by:side,starts_at:time,topic:z.string(),state:z.enum(["ASKED","AGREED","DECLINED","CANCELLED"]),version:rev})).max(20)
}).refine(p=>!p.next_before||p.next_before===p.messages.at(-1)?.id);
const stars=z.int().min(1).max(5),score=stars.nullish();
const review=z.object({id,property_id:id,record_id:id,kind:z.string(),overall:stars,accuracy:score,communication:score,cleanliness:score,maintenance:score,safety:score,value:score,service:score,
 body:z.string(),benefit:z.string(),state:z.string(),response:z.string(),challenge:z.string(),challenge_note:z.string(),decision_reason:z.string(),version:rev,created_at:time});
const base=z.strictObject({workspaceId:id});
const property=base.extend({propertyId:id});
const one=property.extend({threadId:id,before:id.optional()});
const source=z.object({origin:z.enum(["OWNER","BUSINESS"]),source_property_id:id,property_id:id.optional(),name:z.string().optional()});
export type InboxProperties={items:(z.infer<typeof source>&{chat:boolean;reviews:boolean;records:boolean})[];next_cursor?:string};
export type Conversation=z.infer<typeof thread>;
export type ConversationPage=z.infer<typeof page>;
export type CustomerReview=z.infer<typeof review>;
const text=(min:number,max:number)=>z.string().trim().refine(v=>Buffer.byteLength(v)>=min&&Buffer.byteLength(v)<=max);
const change=z.discriminatedUnion("step",[
 z.strictObject({step:z.literal("messages"),text:text(1,4000),files:z.array(id).max(5)}),
 z.strictObject({step:z.literal("read"),message_id:id}),
 z.strictObject({step:z.literal("contact"),contact:z.union([z.literal(""),text(5,200)])}),
 z.strictObject({step:z.literal("calls"),mode,topic:text(3,300),starts_at:time}),
 z.strictObject({step:z.literal("answer"),call_id:id,version:rev,decision:z.enum(["AGREE","DECLINE","CANCEL"])}),
]);
export function permits(me:Authority|null,code:string,place?:string){
 if(!me)return true;
 const allowed=me.grants.filter(g=>g.capability===code&&(!place||g.scope_kind==="PROPERTY"&&g.scope_id===place||
  g.scope_kind==="COMPANY"&&g.scope_id===me.org&&g.inherit));
 return (!place||!allowed.some(g=>g.deny))&&allowed.some(g=>!g.deny&&g.amount_limit_minor==null);
}

const works=z.object({
 id,source_domain:z.enum(["individual-owner","business-operations"]),property_id:id,unit_id:id.nullish(),tenancy_id:id,title:z.string(),
 works:z.string(),state:z.enum(["REQUESTED","GRANTED","REFUSED","REVOKED","WITHDRAWN"]),conditions:z.string(),
 until:time.nullish(),answered_at:time.nullish(),created_at:time,version:rev,files:z.int().min(0).max(20)
}).refine(r=>r.state!=="GRANTED"||!!r.until);
export type WorksRequest=z.infer<typeof works>;

export function safeAttachment(value:unknown){
  const link=checked(z.object({url:z.url(),method:z.literal("GET"),expires_at:time}),value);
  const url=new URL(link.url);
  const loop=(s:string)=>["localhost","127.0.0.1","[::1]"].includes(s);
  if(url.username||url.password||url.hash||Date.parse(link.expires_at)<=Date.now()||
    url.protocol!=="https:"&&!(url.protocol==="http:"&&loop(url.hostname)&&loop(new URL(process.env.PO_GATEWAY_URL!).hostname))){
    throw new GatewayError(502,"INVALID_GATEWAY_RESPONSE");
  }
  return link;
}

export async function customerData(action:string,value:unknown,scope:{workspace:Workspace;access_token:string},
 account:(path:string,method:string,data?:unknown)=>Promise<unknown>){
 const w=scope.workspace;
 const root=prefix+"/workspaces/"+w.id;
 const get=(url:string)=>gateway(root+url,"GET",undefined,scope.access_token);
 const post=(url:string,body:unknown,intent:string)=>gateway(root+url,"POST",body,scope.access_token,{idempotencyKey:intent});
 const deny=()=>new GatewayError(403,"PERMISSION_DENIED");
 const stale=()=>new GatewayError(409,"VERSION_CONFLICT");
 if(action.startsWith("tenant-works")){
   if(w.role!==(w.kind==="INDIVIDUAL"?"OWNER":"REPRESENTATIVE"))throw deny();
   const schema=works.refine(r=>r.source_domain===(w.kind==="INDIVIDUAL"?"individual-owner":"business-operations"));
   const path="/works-permissions";
   const list=checked(z.object({items:z.array(schema).max(200)}),await get(path));
   if(action==="tenant-works")return list;
   const lookup=base.extend({requestId:id,version:rev,propertyId:id,tenancyId:id});
   const key=lookup.strip().parse(value);
   const item=list.items.find(r=>r.id===key.requestId&&r.property_id===key.propertyId&&r.tenancy_id===key.tenancyId&&r.version===key.version);
   if(!item)throw stale();
   if(action==="tenant-works-file"){
     const {position}=lookup.extend({position:z.int().min(0).lt(item.files)}).parse(value);
     return safeAttachment(await get(path+"/"+item.id+"/files/"+position));
   }
   const {decision,conditions,until,intent}=lookup.extend({decision:z.enum(["GRANT","REFUSE","REVOKE"]),
      conditions:text(0,2000),until:z.union([z.literal(""),z.iso.date()]),intent:id}).parse(value);
   const grant=decision==="GRANT";
   if(item.state!==(decision==="REVOKE"?"GRANTED":"REQUESTED"))throw stale();
   if(grant?(!until||Date.parse(until)<=Date.now()):conditions.length<3||!!until)throw new GatewayError(400,"INVALID_REQUEST");
   const next={GRANT:"GRANTED",REFUSE:"REFUSED",REVOKE:"REVOKED"}[decision];
   return checked(schema.refine(r=>r.id===item.id&&r.property_id===item.property_id&&r.tenancy_id===item.tenancy_id&&
    r.version===item.version+1&&r.state===next),await post(path+"/"+item.id+"/answer",{decision,conditions,until,version:item.version},intent));
 }
 const member=w.kind==="BUSINESS"?await governance("my-authority",{workspaceId:w.id},scope,account) as Authority:null;
 if(!member&&w.role!=="OWNER")throw deny();
 if(action==="customer-properties"){
   if(!permits(member,"support:read")&&!permits(member,"reviews:read")&&!permits(member,"pms:read"))throw deny();
   const {after}=base.extend({after:id.optional()}).parse(value);
   const p=checked(z.object({items:z.array(source.refine(s=>s.origin===(member?"BUSINESS":"OWNER"))).max(50),next_cursor:id.optional()})
     .refine(p=>!p.next_cursor||p.next_cursor!==after&&p.next_cursor===p.items.at(-1)?.source_property_id),
     await get("/properties/origins"+(after?"?after="+after:"")));
   return {...p,items:p.items.map(r=>({...r,name:w.role==="STAFF"?undefined:r.name,
     records:permits(member,"pms:read",r.source_property_id),chat:permits(member,"support:read",r.source_property_id),reviews:permits(member,"reviews:read",r.source_property_id)}))};
 }
 const {propertyId}=property.strip().parse(value);
 if(action==="guest-queue"||action==="guest-answer"){
   if(!member||!permits(member,"pms:read",propertyId))throw deny();
   return stayDesk(action,value,scope.access_token,permits(member,"pms:write",propertyId));
 }
 if(recordActions.has(action)||action.startsWith("deal-")){
   if(!permits(member,"pms:read",propertyId))throw deny();
   const write=permits(member,"pms:write",propertyId);
   if(recordActions.has(action))return customerRecords(action,value,!!member,write,get,post);
   if(!write)throw deny();
   const origin=member?"BUSINESS":"OWNER";
   const proof=checked(z.object({access_token:z.string().min(1),origin:z.literal(origin),organisation_id:id.optional()}),
     await account(prefix+"/auth/origin-access","POST",{origin,organisation_id:member?.org}));
   if(proof.organisation_id!==member?.org)throw deny();
   const data=Object.fromEntries(Object.entries(property.loose().parse(value)).filter(([k])=>!(k in property.shape)));
   return identityData(action.replace("deal-","identity-"),data,proof.access_token,z.literal("SALE_EVIDENCE"),"DOCUMENT");
 }
 const query="?property_id="+propertyId;
 if(action==="customer-reviews"||action==="customer-answer"){
   if(!permits(member,"reviews:read",propertyId))throw deny();
   const schema=review.refine(r=>r.property_id===propertyId);
   const list=checked(z.object({items:z.array(schema).max(200)}),await get("/customer-reviews"+query));
   const write=permits(member,"reviews:write",propertyId);
   if(action==="customer-reviews")return {...list,write};
   if(!write)throw deny();
   const {reviewId,intent,reply}=property.extend({reviewId:id,intent:id,reply:z.strictObject({
     version:rev,action:z.enum(["RESPOND","CHALLENGE"]),reason:z.enum(["","FACTUALLY_WRONG","NOT_THIS_PLACE","ABUSIVE","PRIVATE_DATA","FRAUDULENT"]),text:text(3,2000)
   })}).parse(value);
   const r=list.items.find(v=>v.id===reviewId);
   if(!r||r.version!==reply.version||!(reply.action==="RESPOND"?!r.response&&["PUBLISHED","CHALLENGED"].includes(r.state)&&!reply.reason:
     !!reply.reason&&!r.challenge&&r.state==="PUBLISHED"))throw stale();
   return checked(schema.refine(v=>v.id===r.id&&v.version===r.version+1),await post("/customer-reviews/"+r.id+"/answer",reply,intent));
 }
 if(!permits(member,"support:read",propertyId))throw deny();
 const write=permits(member,"support:write",propertyId);
 if(action==="customer-conversations"){
  return {...checked(z.object({items:z.array(thread.refine(t=>t.property_id===propertyId)).max(200)}),await get("/conversations"+query)),write};
 }
 const {threadId,before}=one.strip().parse(value);
 const path="/conversations/"+threadId;
 const schema=page.refine(p=>p.conversation.id===threadId&&p.conversation.property_id===propertyId);
 const current=checked(schema,await get(path+"?limit=20"+(before?"&before="+before:"")));
 if(action==="customer-thread")return {...current,write};
 if(action==="customer-download"){
   const {messageId,position}=one.extend({messageId:id,position:z.int().min(0).max(4)}).parse(value);
   if(!current.messages.some(m=>m.id===messageId&&m.files>position))throw deny();
   return safeAttachment(await get(path+"/messages/"+messageId+"/files/"+position));
 }
 if(!write)throw deny();
 if(attachments.includes(action)){
   if(!current.conversation.open)throw deny();
   const origin=member?"BUSINESS":"OWNER";
   const proof=checked(z.object({access_token:z.string().min(1),origin:z.literal(origin),organisation_id:id.optional()}),
     await account(prefix+"/auth/origin-access","POST",{origin,organisation_id:member?.org}));
   if(proof.organisation_id!==member?.org)throw deny();
   const data=Object.fromEntries(Object.entries(one.loose().parse(value)).filter(([k])=>!(k in one.shape)));
   return identityData(action.replace("customer-","identity-"),data,proof.access_token,z.literal("CONVERSATION"),"DOCUMENT");
 }
 const {update,intent}=one.extend({update:change,intent:id}).parse(value);
 if(!current.conversation.open&&update.step!=="read"&&!(update.step==="contact"&&!update.contact))throw stale();
 if(update.step==="read"&&!current.messages.some(m=>m.id===update.message_id&&!m.mine))throw stale();
 if(update.step==="answer"&&!current.calls.some(c=>c.id===update.call_id&&c.version===update.version))throw stale();
 const suffix=update.step==="answer"?"calls/"+update.call_id+"/answer":update.step;
 const body=Object.fromEntries(Object.entries(update).filter(([k])=>k!=="step"&&k!=="call_id"));
 return {...checked(schema,await post(path+"/"+suffix,body,intent)),write};
}
