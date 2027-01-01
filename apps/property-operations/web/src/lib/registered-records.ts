import {z} from "zod";
import {id,type Workspace} from "./contracts";
import {checked,gateway,GatewayError,prefix} from "./gateway";

const section=z.enum(["ownership","history","parcels","assets","units","utilities","utility-bills","meter-readings","observations","preventive-schedules"]);
const search=z.strictObject({workspaceId:id,propertyId:id,sourceId:id,section,cursor:z.string().min(1).max(512).optional(),
 archived:z.boolean().optional(),account:id.optional()});
const str=z.string().min(1),date=z.iso.date(),stamp=z.iso.datetime({offset:true});
const child=z.object({id,property_id:id,status:str});
const claim=z.object({id,claim_type:str,status:str,verified_at:stamp.nullish(),expires_at:stamp.nullish()});
const owner=z.object({property_id:id,primary:claim.nullable(),previous_records:z.array(claim)});
const page=z.object({has_more:z.boolean(),next_cursor:str.nullish()});
export type RegisterSection=z.infer<typeof section>;
export type RegisterLine={id:string;title:string;notes:(string|undefined|null)[];state:string;minor?:number;currency?:string};
export type RegisterPage={items:RegisterLine[];next?:string};
const size=(n?:number|null)=>n==null?undefined:n+" m²";
const when=(time:string)=>new Date(time).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short",timeZone:"Africa/Lagos"})+" WAT";

function line(key:RegisterSection,raw:unknown):RegisterLine{
 switch(key){
  case "ownership":{
   const r=claim.parse(raw);
   return {id:r.id,title:r.claim_type,state:r.status,notes:[r.verified_at&&"Reviewed "+when(r.verified_at),r.expires_at&&"Expires "+when(r.expires_at)]};
  }
  case "history":{
   const r=z.object({id,event_type:str,summary:z.string(),occurred_at:stamp}).parse(raw);
   return {id:r.id,title:r.summary||r.event_type,state:r.event_type,notes:[when(r.occurred_at)]};
  }
  case "parcels":{
   const r=child.extend({parcel_ref:str,title_type:str.nullish(),zoning:str.nullish(),area_sqm:z.int().nullish()}).parse(raw);
   return {id:r.id,title:r.parcel_ref,state:r.status,notes:[r.title_type,r.zoning,size(r.area_sqm)]};
  }
  case "assets":{
   const r=child.extend({name:str,asset_type:str,warranty_until:date.nullish(),next_service_due:date.nullish()}).parse(raw);
   return {id:r.id,title:r.name,state:r.status,notes:[r.asset_type,r.next_service_due&&"Service due "+r.next_service_due,r.warranty_until&&"Warranty to "+r.warranty_until]};
  }
  case "units":{
   const r=child.extend({label:str,unit_type:str,floor_number:z.int().nullish(),floor_area_sqm:z.int().nullish()}).parse(raw);
   return {id:r.id,title:r.label,state:r.status,notes:[r.unit_type,r.floor_number!=null?"Floor "+r.floor_number:undefined,size(r.floor_area_sqm)]};
  }
  case "utilities":{
   const r=child.extend({provider_name:str,utility_type:str,meter_type:str,responsibility:str}).parse(raw);
   return {id:r.id,title:r.provider_name,state:r.status,notes:[r.utility_type,r.meter_type,r.responsibility]};
  }
  case "utility-bills":{
   const r=z.object({id,utility_account_id:id,status:str,amount_minor:z.int(),currency:z.string().regex(/^[A-Z]{3}$/),period_start:date,period_end:date}).parse(raw);
   return {id:r.id,title:r.period_start+" – "+r.period_end,state:r.status,notes:["Account …"+r.utility_account_id.slice(-8)],minor:r.amount_minor,currency:r.currency};
  }
  case "meter-readings":{
   const r=z.object({id,utility_account_id:id,reading_type:str,unit:str,value:z.number(),read_at:stamp}).parse(raw);
   return {id:r.id,title:r.value+" "+r.unit,state:r.reading_type,notes:[when(r.read_at),"Account …"+r.utility_account_id.slice(-8)]};
  }
  case "observations":{
   const r=child.extend({kind:str,category:str,summary:str,created_at:stamp}).parse(raw);
   return {id:r.id,title:r.summary,state:r.status,notes:[r.kind,r.category,when(r.created_at)]};
  }
  case "preventive-schedules":{
   const r=child.extend({title:str,priority:str,next_due_on:date,interval_days:z.int().positive()}).parse(raw);
   return {id:r.id,title:r.title,state:r.status,notes:[r.priority,"Due "+r.next_due_on,"Every "+r.interval_days+" days"]};
  }
 }
}
export async function registerData(value:unknown,scope:{workspace:Workspace;access_token:string}):Promise<RegisterPage>{
 const {workspaceId,propertyId,sourceId,section:key,cursor,archived,account}=search.parse(value);
 if(scope.workspace.kind!=="INDIVIDUAL"||scope.workspace.role!=="OWNER"||scope.workspace.id!==workspaceId)throw new GatewayError(403,"PERMISSION_DENIED");
 if(cursor&&key!=="history"||archived&&key!=="units"&&key!=="assets"||account&&key!=="utility-bills"&&key!=="meter-readings")throw new GatewayError(400,"INVALID_REQUEST");
 const url=prefix+"/personal/properties/"+propertyId;
 const get=(path:string,paginated=false)=>gateway(url+path,"GET",undefined,scope.access_token,{canonicalProperty:propertyId,paginated});
 checked(z.object({id:z.literal(sourceId)}),await get(""));
 const invalid=()=>new GatewayError(502,"INVALID_GATEWAY_RESPONSE");
 try{
   if(key==="ownership"){
    const r=owner.parse(await get("/ownership"));
    if(r.property_id!==sourceId)throw invalid();
    const previous=r.previous_records.map(v=>({...line(key,v),title:"Previous · "+v.claim_type}));
    return {items:r.primary?[{...line(key,r.primary),title:"Primary · "+r.primary.claim_type},...previous]:previous};
   }
   const params=new URLSearchParams();
   if(key==="history")params.set("limit","20");
   if(cursor)params.set("cursor",cursor);
   if(archived)params.set(key==="units"?"include_archived":"include_retired","true");
   if(account)params.set("utility_account_id",account);
   const v=z.object({data:z.array(z.object({id,property_id:id.optional(),utility_account_id:id.optional()}).passthrough()),page}).parse(await get("/"+key+(params.size?"?"+params:""),true));
   if(v.data.some(r=>r.property_id&&r.property_id!==sourceId||account&&r.utility_account_id!==account)||new Set(v.data.map(r=>r.id)).size!==v.data.length)throw invalid();
   const next=v.page.next_cursor;
   if(v.page.has_more&&(key!=="history"||!next||next===cursor||!v.data.length))throw invalid();
   return {items:v.data.map(v=>line(key,v)),next:v.page.has_more?next??undefined:undefined};
 }catch(e){if(e instanceof z.ZodError)throw invalid();throw e;}
}
