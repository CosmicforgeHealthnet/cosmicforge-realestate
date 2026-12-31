import {z} from "zod";
import {id} from "./contracts";
import {personalProperty} from "./portfolio-contracts";
import {checked,gateway,GatewayError,prefix} from "./gateway";

export const saleActions=new Set(["sales-transfer","sales-offer","sales-milestone","sales-advance","sales-room","sales-room-open","sales-room-document","sales-room-grant","sales-room-remove","sales-room-revoke","sales-list","sales-read","sales-open","sales-end","sales-add-check","sales-update-check"]);
const base=prefix+"/personal/transactions/sales",origin="/api/v1/owner/transactions/sales";
const stage=z.enum(["INQUIRY","OFFERING","OFFER_ACCEPTED","DUE_DILIGENCE","CONTRACTING","CONDITIONS_PENDING","CLOSING","COMPLETED","CANCELLED","FAILED","DISPUTED"]);
const currency=z.string().regex(/^[A-Z]{3}$/),amount=z.int().positive(),version=z.int().positive();
const time=z.iso.datetime({offset:true}),short=z.string().trim().min(1).max(200);
const checkState=z.enum(["OPEN","IN_PROGRESS","ISSUE_FOUND","RESOLVED","WAIVED"]);
const category=z.enum(["LEGAL","SURVEY","VALUATION","INSPECTION","TITLE_SEARCH","CHARTING","ENCUMBRANCE","PLANNING","OTHER"]);
const diligence=z.object({id,category,title:z.string(),raised_by:z.string(),status:checkState,blocking:z.boolean(),finding:z.string().nullish(),
 evidence_media_ids:z.array(id),professional_appointment_ref:id.nullish(),resolution_note:z.string().nullish(),version,created_at:time});
const offer=z.object({id,buyer_ref_id:id,buyer_display_name:z.string(),parent_offer_id:id.nullish(),made_by:z.string(),amount_minor:amount,currency,
 financing:z.string(),conditions:z.array(z.string()),status:z.string(),expires_at:time,decline_reason:z.string().nullish(),created_at:time});
const milestone=z.object({id,code:z.string(),title:z.string(),kind:z.string(),required_for_completion:z.boolean(),settlement:z.string().nullish(),
 amount_minor:amount.nullish(),paid_minor:z.int().nonnegative(),status:z.string(),evidence_media_ids:z.array(id),buyer_confirmed_at:time.nullish(),
 satisfied_at:time.nullish(),waived_reason:z.string().nullish(),due_date:z.iso.date().nullish(),version});
const sale=z.object({id,property_id:id,unit_id:id.nullish(),listing_id:id.nullish(),sale_kind:z.enum(["PROPERTY","LAND","COMMERCIAL"]),status:stage,
 currency,asking_price_minor:amount.nullish(),agreed_price_minor:amount.nullish(),accepted_offer_id:id.nullish(),target_closing_date:z.iso.date().nullish(),
 end_reason:z.string().nullish(),completed_at:time.nullish(),version,created_at:time,offers:z.array(offer).default([]),
 milestones:z.array(milestone).default([]),due_diligence:z.array(diligence).default([])});
export type Sale=z.infer<typeof sale>;
export type SaleCheck=z.infer<typeof diligence>;
const request=z.strictObject({workspaceId:id}),ref=request.extend({saleId:id,propertyId:id});
const write=ref.extend({intent:id,version});
const details={blocking:z.boolean(),finding:z.string().trim().min(1).max(4000).optional(),evidence_media_ids:z.array(id).max(20).optional()};
const add=z.strictObject({...details,title:short,category,professional_appointment_ref:id.optional()});
const update=z.strictObject({...details,status:checkState,resolution_note:z.string().trim().min(1).max(2000).optional()})
 .refine(v=>!["RESOLVED","WAIVED"].includes(v.status)||!!v.resolution_note);
const reason=z.strictObject({action:z.enum(["CANCEL","FAIL","DISPUTE","RESUME"]),reason_code:z.string().regex(/^[A-Z][A-Z0-9_]{1,63}$/)});
const start=z.strictObject({currency,asking_price_minor:amount.optional(),property_id:id,listing_id:id.optional(),unit_id:id.optional()});
const conflict=()=>new GatewayError(409,"VERSION_CONFLICT");

export async function saleData(action:string,value:unknown,token:string,owner:()=>Promise<string>){
 if(action==="sales-list"){
   const {cursor,status}=request.extend({cursor:z.string().min(1).max(1024).optional(),status:stage.optional()}).parse(value);
   const query=new URLSearchParams({limit:"20"});
   if(status)query.set("status",status);
   if(cursor)query.set("cursor",cursor);
   const page=checked(z.object({data:z.array(sale).max(20),page:z.object({next_cursor:z.string().nullable(),has_more:z.boolean()})})
    .refine(p=>(!status||p.data.every(r=>r.status===status))&&(!p.page.has_more||!!p.page.next_cursor&&p.page.next_cursor!==cursor)),
    await gateway(base+"?"+query,"GET",undefined,token,{paginated:true}));
   return {items:page.data,cursor:page.page.has_more?page.page.next_cursor:null};
 }
 if(action==="sales-open"){
   const {input,intent,propertyVersion}=request.extend({input:start,intent:id,propertyVersion:version}).parse(value);
   const bearer=await owner();
   const property=checked(personalProperty,await gateway("/api/v1/owner/properties/"+input.property_id,"GET",undefined,bearer));
   if(property.id!==input.property_id||property.version!==propertyVersion||property.status!=="ACTIVE")throw conflict();
   return checked(sale.refine(s=>s.property_id===input.property_id&&s.currency===input.currency&&s.status==="INQUIRY"&&
     s.unit_id==input.unit_id&&s.listing_id==input.listing_id&&s.asking_price_minor==input.asking_price_minor),
    await gateway(origin,"POST",input,bearer,{idempotencyKey:intent}));
 }
 const {saleId,propertyId}=ref.loose().parse(value);
 const path=base+"/"+saleId,exact=sale.refine(s=>s.id===saleId&&s.property_id===propertyId);
 const current=checked(exact,await gateway(path,"GET",undefined,token));
 if(action==="sales-read")return current;
 if(["sales-transfer","sales-offer","sales-milestone","sales-advance"].includes(action))return closeSale(action,value,current,owner);
 if(action.startsWith("sales-room"))return roomAction(action,value,current,token);
 const {intent,version:reviewed}=write.loose().parse(value);
 if(reviewed!==current.version||["COMPLETED","CANCELLED","FAILED"].includes(current.status))throw conflict();
 if(action==="sales-end"){
   const {input}=write.extend({input:reason}).parse(value);
   if(input.action==="RESUME"&&current.status!=="DISPUTED"||input.action==="DISPUTE"&&current.status==="DISPUTED")throw conflict();
   const expected={CANCEL:"CANCELLED",FAIL:"FAILED",DISPUTE:"DISPUTED",RESUME:null}[input.action];
   return checked(exact.refine(s=>expected?s.status===expected:s.status!=="DISPUTED"),
     await gateway(origin+"/"+saleId+"/end","POST",input,await owner(),{idempotencyKey:intent}));
 }
 if(action==="sales-add-check"){
   const {input}=write.extend({input:add}).parse(value);
   return checked(diligence.refine(d=>d.title===input.title&&d.category===input.category&&d.blocking===input.blocking),
    await gateway(path+"/due-diligence","POST",input,token,{idempotencyKey:intent}));
 }
 if(action!=="sales-update-check")throw new GatewayError(403,"PERMISSION_DENIED");
 const {input,itemId,itemVersion}=write.extend({input:update,itemId:id,itemVersion:version}).parse(value);
 const item=current.due_diligence.find(d=>d.id===itemId);
 if(!item||item.version!==itemVersion)throw conflict();
 return checked(diligence.refine(d=>d.id===item.id&&d.version===item.version+1&&d.status===input.status&&d.blocking===input.blocking),
   await gateway(path+"/due-diligence/"+item.id,"PATCH",input,token,{idempotencyKey:intent,version:item.version}));
}
const docCategory=z.enum(["TITLE","SURVEY","PLANNING","VALUATION","INSPECTION","TAX","LEGAL","FINANCIAL","OTHER"]);
const document=z.object({id,media_id:id,category:docCategory,title:short,created_at:time});
const access=z.object({id,grantee_domain:z.enum(["marketplace","professional-services"]),grantee_label:z.string(),grantee_ref_id:id,
 purpose:z.string(),categories:z.array(docCategory),expires_at:time,revoked_at:time.nullable(),last_accessed_at:time.nullable(),access_count:z.int().nonnegative()});
const dataRoom=z.object({id,sale_id:id,status:z.enum(["OPEN","CLOSED"]),documents:z.array(document),grants:z.array(access).default([]),created_at:time,closed_at:time.nullable()});
export type SaleRoom=z.infer<typeof dataRoom>;
const grant=access.pick({grantee_domain:true,grantee_ref_id:true}).extend({grantee_label:short.max(120),purpose:z.string().regex(/^[a-z][a-z0-9_.:-]{2,99}$/),
 categories:z.array(docCategory).min(1).max(9).refine(a=>a.length===new Set(a).size),expires_in_days:z.int().min(1).max(30)}).strict();
const roomRef=write.extend({roomId:id});
const entry=roomRef.extend({reference:id});
async function roomAction(action:string,value:unknown,s:Sale,token:string){
 const path=base+"/"+s.id+"/data-room",schema=dataRoom.refine(d=>d.sale_id===s.id);
 async function read(){return checked(schema,await gateway(path,"GET",undefined,token));}
 if(action==="sales-room"){
  try{return {room:await read()};}
  catch(e){if(e instanceof GatewayError&&e.status===404&&e.code==="DATA_ROOM_NOT_FOUND")return {room:null};throw e;}
 }
 const {intent,version}=write.loose().parse(value);
 if(s.version!==version||["COMPLETED","CANCELLED","FAILED"].includes(s.status))throw conflict();
 const headers={idempotencyKey:intent};
 if(action==="sales-room-open"){
  write.parse(value);
  return checked(schema.refine(r=>r.status==="OPEN"),await gateway(path,"POST",{},token,headers));
 }
 const {roomId}=roomRef.loose().parse(value);
 const room=await read();
 if(room.id!==roomId||room.status!=="OPEN")throw conflict();
 const same=schema.refine(r=>r.id===roomId);
 if(action==="sales-room-document"){
  const {input}=roomRef.extend({input:z.strictObject({media_id:id,title:short,category:docCategory})}).parse(value);
  return checked(same.refine(r=>r.documents.some(d=>d.media_id===input.media_id&&d.category===input.category)),
   await gateway(path+"/documents","POST",input,token,headers));
 }
 if(action==="sales-room-grant"){
  const {input}=roomRef.extend({input:grant}).parse(value);
  return checked(same.refine(r=>r.grants.some(g=>!g.revoked_at&&g.grantee_ref_id===input.grantee_ref_id&&g.purpose===input.purpose&&
    g.grantee_domain===input.grantee_domain&&g.categories.length===input.categories.length&&input.categories.every(c=>g.categories.includes(c)))),
   await gateway(path+"/grants","POST",input,token,headers));
 }
 const {reference}=entry.parse(value);
 if(action==="sales-room-remove"&&room.documents.some(d=>d.id===reference))
  return checked(same.refine(r=>!r.documents.some(d=>d.id===reference)),await gateway(path+"/documents/"+reference,"DELETE",{},token,headers));
 if(action==="sales-room-revoke"&&room.grants.some(g=>g.id===reference&&!g.revoked_at))
  return checked(same.refine(r=>r.grants.some(g=>g.id===reference&&g.revoked_at)),await gateway(path+"/grants/"+reference+"/revoke","POST",{},token,headers));
 throw conflict();
}
const code=z.string().regex(/^[A-Z][A-Z0-9_]{1,63}$/);
const respond=z.discriminatedUnion("decision",[
 z.strictObject({decision:z.literal("DECLINE"),reason_code:code.optional()}),
 z.strictObject({decision:z.literal("ACCEPT"),settlement:z.enum(["PLATFORM","OFF_PLATFORM"]),target_closing_date:z.iso.date().optional(),reservation_minor:amount.optional()}),
 z.strictObject({decision:z.literal("COUNTER"),counter_amount_minor:amount,counter_conditions:z.array(short).max(10)})
]);
const marker=z.discriminatedUnion("action",[
 z.strictObject({action:z.literal("ADD"),code,title:short,kind:z.enum(["DOCUMENT","CONSENT","HANDOVER","PERFECTION","OTHER"]),required_for_completion:z.boolean()}),
 z.strictObject({action:z.literal("WAIVE"),code,reason_code:code}),
 z.strictObject({action:z.literal("EVIDENCE"),code,evidence_media_ids:z.array(id).min(1).max(20),attestation:z.enum(["OWNER","PROFESSIONAL","PROVIDER"])})
]);
const transfer=z.object({id,property_id:id,sale_id:id,case_type:z.literal("SALE"),status:z.string(),to_email:z.email(),recipient_accepted:z.boolean(),version});
export type Transfer=z.infer<typeof transfer>;
const stages=["OFFER_ACCEPTED","DUE_DILIGENCE","CONTRACTING","CONDITIONS_PENDING","CLOSING","COMPLETED"];
async function closeSale(action:string,value:unknown,s:Sale,owner:()=>Promise<string>){
 const path=origin+"/"+s.id;
 const {intent,version:reviewed}=write.loose().parse(value);
 if(s.version!==reviewed)throw conflict();
 const headers={idempotencyKey:intent};
 const exact=sale.refine(row=>row.id===s.id&&row.property_id===s.property_id&&row.currency===s.currency);
 if(action==="sales-transfer"){
  const {input}=write.extend({input:z.strictObject({to_email:z.email(),reason:z.string().max(2000).optional()})}).parse(value);
  if(s.status!=="COMPLETED"||s.unit_id)throw conflict();
  return checked(transfer.refine(t=>t.sale_id===s.id&&t.property_id===s.property_id&&t.to_email.toLowerCase()===input.to_email.toLowerCase()),
    await gateway(path+"/ownership-transfer","POST",input,await owner(),headers));
 }
 if(["COMPLETED","CANCELLED","FAILED","DISPUTED"].includes(s.status))throw conflict();
 if(action==="sales-offer"){
   const {input,offerId,reviewedAmount,reviewedCurrency}=write.extend({input:respond,offerId:id,reviewedAmount:amount,reviewedCurrency:currency}).parse(value);
   const o=s.offers.find(v=>v.id===offerId&&v.status==="SUBMITTED"&&v.made_by==="BUYER");
   if(s.status!=="OFFERING"||!o||o.amount_minor!==reviewedAmount||o.currency!==reviewedCurrency||o.currency!==s.currency||Date.parse(o.expires_at)<=Date.now())throw conflict();
   if(input.decision==="ACCEPT"&&(input.reservation_minor??0)>=o.amount_minor)throw new GatewayError(400,"INVALID_RESERVATION");
   const status={DECLINE:"DECLINED",COUNTER:"COUNTERED",ACCEPT:"ACCEPTED"}[input.decision];
   return checked(exact.refine(row=>row.offers.some(v=>v.id===o.id&&v.status===status)&&
    (input.decision!=="ACCEPT"||row.accepted_offer_id===o.id&&row.agreed_price_minor===o.amount_minor&&row.status==="OFFER_ACCEPTED")&&
    (input.decision!=="COUNTER"||row.offers.some(v=>v.parent_offer_id===o.id&&v.made_by==="OWNER"&&v.amount_minor===input.counter_amount_minor))),
    await gateway(path+"/offers/"+o.id+"/decision","POST",input,await owner(),headers));
 }
 if(action==="sales-advance"){
  const {input}=write.extend({input:z.strictObject({to:stage})}).parse(value);
  const position=stages.indexOf(s.status);
  if(position<0||stages[position+1]!==input.to)throw conflict();
  return checked(exact.refine(row=>row.status===input.to),await gateway(path+"/advance","POST",input,await owner(),headers));
 }
 const {input,itemVersion}=write.extend({input:marker,itemVersion:version.optional()}).parse(value);
 const current=s.milestones.find(m=>m.code===input.code);
 if(!s.accepted_offer_id||action!=="sales-milestone")throw conflict();
 if(input.action==="ADD"){if(current)throw conflict();}
 else if(!current||current.version!==itemVersion||!["PENDING","AWAITING_CONFIRMATION"].includes(current.status)||
   current.kind==="PAYMENT"&&(input.action==="WAIVE"||current.settlement==="PLATFORM"))throw conflict();
 return checked(exact.refine(r=>r.milestones.some(m=>m.code===input.code&&
  (input.action==="ADD"?m.title===input.title&&m.kind===input.kind:input.action==="WAIVE"?m.status==="WAIVED":
   input.evidence_media_ids.every(i=>m.evidence_media_ids.includes(i))&&m.status===(m.kind==="PAYMENT"?"AWAITING_CONFIRMATION":"SATISFIED")))),
  await gateway(path+"/milestones","POST",input,await owner(),headers));
}
