import {z} from "zod";
import {id} from "./contracts";
import {gateway,checked,GatewayError} from "./gateway";

const root="/api/v1/owner/me/";
const date=z.iso.datetime({offset:true});
const active=z.object({
  session_id:id,current:z.boolean(),device_id:id.nullish(),device_name:z.string().nullish(),
  device_platform:z.string().nullish(),auth_method:z.string(),mfa_method:z.string().nullish(),
  created_at:date,last_refreshed_at:date,expires_at:date,
});
const known=z.object({
  device_id:id,name:z.string().nullish(),platform:z.string(),trusted:z.boolean(),
  trusted_at:date.nullish(),first_seen_at:date,last_seen_at:date,
});
const event=z.object({event_id:id,event_type:z.string(),occurred_at:date});
const methods=z.object({
  totp_enabled:z.boolean(),recovery_codes_remaining:z.int().nonnegative(),fallback_methods:z.array(z.string()),
});
export type AccountSession=z.infer<typeof active>;
export type SignInDevice=z.infer<typeof known> & {current:boolean};
export type SecurityEvents={items:z.infer<typeof event>[];cursor:string|null};
export type Factors=z.infer<typeof methods>;
export const securityActions=new Set(["security-sessions","security-devices","security-events","security-methods",
  "security-end-session","security-trust","security-remove"]);

export async function securityData(action:string,value:unknown,bearer:string){
 const get=(path:string)=>gateway(root+path,"GET",undefined,bearer);
 const sessions=async()=>checked(z.array(active).max(100),await get("sessions"));
 const devices=async()=>{
   const [list,signed]=await Promise.all([get("devices"),sessions()]);
   const current=signed.find(s=>s.current);
   return checked(z.array(known).max(100),list).map(d=>({...d,current:current?.device_id===d.device_id}));
 };
 switch(action){
   case "security-sessions":
   case "security-devices":
   case "security-methods":{
     z.strictObject({}).parse(value);
     if(action==="security-methods")return checked(methods,await get("mfa"));
     if(action==="security-sessions")return sessions();
     return devices();
   }
   case "security-events":{
     const {cursor}=z.strictObject({cursor:z.string().min(1).max(512).optional()}).parse(value);
     const query=new URLSearchParams({limit:"20"});
     if(cursor)query.set("cursor",cursor);
     const response=checked(z.object({data:z.array(event).max(20),
       page:z.object({has_more:z.boolean(),next_cursor:z.string().nullish()}).refine(
         x=>!x.has_more||!!x.next_cursor&&x.next_cursor!==cursor)}),
       await gateway(root+"security-events?"+query,"GET",undefined,bearer,{paginated:true}));
     return {items:response.data,cursor:response.page.has_more?response.page.next_cursor:null};
   }
   case "security-end-session":{
     const input=z.strictObject({sessionId:id,refreshed:date}).parse(value);
     const target=(await sessions()).find(s=>s.session_id===input.sessionId);
     if(!target||target.current||target.last_refreshed_at!==input.refreshed)throw new GatewayError(409,"SESSION_REVIEW_CHANGED");
     checked(z.null(),await gateway(root+"sessions/"+input.sessionId,"DELETE",undefined,bearer));
     return null;
   }
   case "security-trust":
   case "security-remove":{
     const {deviceId,lastSeen,trusted}=z.strictObject({deviceId:id,lastSeen:date,trusted:z.boolean()}).parse(value);
     const target=(await devices()).find(d=>d.device_id===deviceId);
     const trust=action==="security-trust";
     if(!target||target.last_seen_at!==lastSeen||target.trusted!==trusted||(trust?target.trusted:target.current)){
       throw new GatewayError(409,"DEVICE_CHANGED");
     }
     if(trust){
       checked(known.refine(d=>d.device_id===deviceId&&d.trusted),await gateway(root+"devices/"+deviceId+"/trust","POST",undefined,bearer));
     }else{
       checked(z.null(),await gateway(root+"devices/"+deviceId,"DELETE",undefined,bearer));
     }
     return null;
   }
   default:throw new GatewayError(404,"NOT_FOUND");
 }
}
