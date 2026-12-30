import {z} from "zod";
import {id} from "./contracts";
import {gateway,checked,GatewayError} from "./gateway";
import {applicationStages,application,applicationCommands,offer,offerCommands} from "./rental-contracts";

export const rentalActions=new Set(["applications","application","application-evidence","offer",...Object.keys(applicationCommands).map(v=>"application-"+v),...Object.keys(offerCommands).map(v=>"offer-"+v)]);
const base="/api/v1/owner/";
const scope=z.strictObject({workspaceId:id,applicationId:id});
const offerScope=scope.extend({offerId:id});
const invalid=()=>new GatewayError(502,"INVALID_GATEWAY_RESPONSE");
export async function rentalData(action:string,value:unknown,bearer:string){
 if(action==="applications"){
   const input=z.strictObject({workspaceId:id,status:applicationStages.optional(),cursor:z.string().min(1).max(512).optional()}).parse(value);
   const query=new URLSearchParams({limit:"20"});
   if(input.status)query.set("status",input.status);
   if(input.cursor)query.set("cursor",input.cursor);
   const {data,page}=checked(z.object({data:z.array(application).max(20),page:z.object({has_more:z.boolean(),next_cursor:z.string().nullish()})}),
     await gateway(base+"applications?"+query,"GET",undefined,bearer,{paginated:true}));
   if(page.has_more&&(!page.next_cursor||page.next_cursor===input.cursor)||data.some(r=>input.status&&r.status!==input.status))throw invalid();
   return {items:data,cursor:page.has_more?page.next_cursor:null};
 }
 if(action==="offer"||action.startsWith("offer-")){
   const {applicationId,offerId}=offerScope.strip().parse(value);
   const path=base+"offers/"+offerId;
   let response;
   if(action==="offer"){
     offerScope.parse(value);
     response=await gateway(path,"GET",undefined,bearer);
   }else if(action==="offer-edit"){
     const {change,version}=offerScope.extend({change:offerCommands.edit,version:z.number().int().positive()}).parse(value);
     response=await gateway(path,"PATCH",change,bearer,{version});
   }else{
     const kind=action==="offer-send"?"send":"withdraw";
     const {change,intent}=offerScope.extend({change:offerCommands[kind],intent:id}).parse(value);
     response=await gateway(path+"/"+kind,"POST",change,bearer,{idempotencyKey:intent});
   }
   const result=checked(offer,response);
   if(result.id!==offerId||result.application_id!==applicationId)throw invalid();
   return result;
 }
 const {applicationId}=scope.strip().parse(value);
 const target=base+"applications/"+applicationId;
 if(action==="application-evidence"){
   const {grantId}=scope.extend({grantId:id}).parse(value);
   const access=checked(z.object({grant_id:id,url:z.url(),expires_at:z.iso.datetime({offset:true})}),
     await gateway(target+"/evidence/"+grantId+"/download-url","POST",{},bearer));
   const url=new URL(access.url);
   if(access.grant_id!==grantId||Date.parse(access.expires_at)<=Date.now()||url.protocol!=="https:"||url.username||url.password)throw invalid();
   return access;
 }
 let response;
 if(action==="application"){
   scope.parse(value);
   response=await gateway(target,"GET",undefined,bearer);
 }else{
   const kind=action.slice("application-".length) as keyof typeof applicationCommands;
   if(!Object.hasOwn(applicationCommands,kind))throw invalid();
   const {intent,change}=scope.extend({intent:id,change:applicationCommands[kind]}).parse(value);
   response=await gateway(target+"/"+kind,"POST",change,bearer,{idempotencyKey:intent});
   if(kind==="offer"){
     const result=checked(offer,response);
     if(result.application_id!==applicationId)throw invalid();
     return result;
   }
 }
 const saved=checked(application,response);
 if(saved.id!==applicationId||saved.offers.some(r=>r.application_id!==applicationId||r.customer_ref_id!==saved.customer_ref_id||r.listing_id!==saved.listing_id))throw invalid();
 return saved;
}
