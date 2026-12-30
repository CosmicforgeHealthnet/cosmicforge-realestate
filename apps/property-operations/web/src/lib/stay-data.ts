import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";
import {availability,block,datedRate,preferences,staySettings,booking,extension,turnover,claim,stayWrites,type StayCommand} from "./stay-contracts";

export const stayActions=new Set(["host-settings","host-rates","host-calendar","host-settings-save","host-rates-save","host-calendar-save","stay-extensions","stay-jobs","stay-claims",...Object.keys(stayWrites).map(v=>"stay-"+v)]);
const ref=z.object({workspaceId:id,recordId:id,listingId:id});
const version=z.number().int().positive();
export async function stayData(action:string,value:unknown,bearer:string){
 if(action.startsWith("host-"))return hostData(action,value,bearer);
 const {recordId,listingId}=ref.parse(value);
 const root="/api/v1/owner/shortlet",base=root+"/bookings/"+recordId;
 const jobs="/api/v1/owner/listings/"+listingId+"/shortlet/turnover?booking_id="+recordId;
 const work=turnover.refine(v=>v.booking_id===recordId&&v.listing_id===listingId);
 const more=extension.refine(v=>v.booking_id===recordId);
 const damage=claim.refine(v=>v.booking_id===recordId);
 const read=async<T>(url:string,model:z.ZodType<T>)=>checked(z.object({data:z.array(model),page:z.object({has_more:z.literal(false)})}),
  await gateway(url,"GET",undefined,bearer,{paginated:true})).data;
 if(action==="stay-extensions")return read(base+"/extensions",more);
 if(action==="stay-jobs")return read(jobs,work);
 if(action==="stay-claims")return read(base+"/damage-claims",damage);
 const command=action.slice(5) as StayCommand;
 if(!Object.hasOwn(stayWrites,command))throw new GatewayError(400,"INVALID_REQUEST");
 const input=ref.extend({intent:id,child:id.optional(),version,draft:z.unknown()}).strict().parse(value);
 const body=stayWrites[command].parse(input.draft);
 const child=input.child;
 const options={idempotencyKey:input.intent};
 const post=(path:string)=>gateway(path,"POST",body,bearer,options);
 const patch=(path:string)=>gateway(path,"PATCH",body,bearer,{...options,version:input.version});
 const changed=()=>new GatewayError(409,"VERSION_CONFLICT");
 switch(command){
  case "status":return checked(booking.refine(v=>v.id===recordId&&v.listing_id===listingId),await patch(base));
  case "extend":return checked(more,await post(base+"/extensions"));
  case "answer":{
   const all=await read(base+"/extensions",more);
   if(!all.some(e=>e.id===child&&e.awaiting==="OWNER"&&e.status==="REQUESTED"&&e.version===input.version))throw changed();
   return checked(more.refine(v=>v.id===child),await post(root+"/extensions/"+child+"/decision"));
  }
  case "schedule":return checked(work,await post(base+"/turnover"));
  case "progress":{
   const all=await read(jobs,work);
   if(!all.some(j=>j.id===child&&j.version===input.version))throw changed();
   return checked(work.refine(v=>v.id===child),await patch(root+"/turnover/"+child));
  }
  case "damage":return checked(damage,await post(base+"/damage-claims"));
  case "settle":{
   const all=await read(base+"/damage-claims",damage);
   const item=all.find(c=>c.id===child&&c.version===input.version);
   if(!item||("action" in body&&body.action==="RECORD_SETTLEMENT"&&item.settlement!=="OFF_PLATFORM"))throw changed();
   return checked(damage.refine(v=>v.id===child),await post(root+"/damage-claims/"+child+"/action"));
  }
 }
}

const listing=z.strictObject({workspaceId:id,listingId:id});
async function hostData(action:string,value:unknown,bearer:string){
 const {listingId}=listing.strip().parse(value);
 const root="/api/v1/owner/listings/"+listingId+"/shortlet/";
 const model=staySettings.refine(s=>s.listing_id===listingId);
 if(action==="host-settings"){
  try{return {current:checked(model,await gateway(root+"settings","GET",undefined,bearer))};}
  catch(e){if(e instanceof GatewayError&&e.code==="SHORTLET_NOT_CONFIGURED")return {current:null};throw e;}
 }
 if(action==="host-settings-save"){
  const input=listing.extend({version:z.number().int().nonnegative(),draft:preferences}).parse(value);
  return checked(model,await gateway(root+"settings","PUT",input.draft,bearer,{version:input.version}));
 }
 const complete=async<T>(url:string,schema:z.ZodType<T>)=>checked(z.object({data:z.array(schema),page:z.object({has_more:z.literal(false)})}),
  await gateway(url,"GET",undefined,bearer,{paginated:true})).data;
 if(action==="host-rates")return complete(root+"rates",datedRate);
 if(action==="host-rates-save"){
  const input=listing.extend({intent:id,rates:z.array(datedRate).max(200)}).parse(value);
  return checked(z.array(datedRate),await gateway(root+"rates","PUT",{rates:input.rates},bearer,{idempotencyKey:input.intent}));
 }
 if(action==="host-calendar"){
  const input=listing.extend({from:z.iso.date(),to:z.iso.date()}).parse(value);
  return complete(root+"calendar?from="+input.from+"&to="+input.to,availability);
 }
 const input=listing.extend({intent:id,range:block}).parse(value);
 return checked(z.array(availability),await gateway(root+"calendar","PUT",{ranges:[input.range]},bearer,{idempotencyKey:input.intent}));
}
