import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";
import {identityData} from "./verification-data";
import {agreement,agreementStates,template,revision,commands,createAgreement,kinds,type Action} from "./agreement-contracts";

const files=["agreement-upload","agreement-upload-complete","agreement-file"];
export const agreementActions=new Set(["agreements","agreement","agreement-create","agreement-templates","agreement-versions",...files,...Object.keys(commands).map(v=>"agreement-"+v)]);
const scope=z.strictObject({workspaceId:id});
const target=scope.extend({agreementId:id});
const base="/api/v1/owner/agreements";
const mismatch=()=>new GatewayError(502,"INVALID_GATEWAY_RESPONSE");
export async function agreementData(action:string,value:unknown,bearer:string){
 if(files.includes(action)){
   const input=scope.loose().parse(value);
   const payload=Object.fromEntries(Object.entries(input).filter(([k])=>k!=="workspaceId"));
   return identityData(action.replace("agreement-","identity-"),payload,bearer,z.enum(["DISPUTE_EVIDENCE","SALE_EVIDENCE","AGREEMENT","TENANCY","STAY_PHOTO","STAY_RECEIPT","REPAIR_PHOTO","MAINTENANCE","SERVICE_CHARGE","UTILITY_BILL","METER_READING"]),payload.evidence_type==="STAY_PHOTO"||payload.evidence_type==="METER_READING"||payload.evidence_type==="REPAIR_PHOTO"?"IMAGE":"DOCUMENT");
 }
 if(action==="agreements"){
   const input=scope.extend({cursor:z.string().min(1).max(512).optional(),status:agreementStates.optional(),propertyId:id.optional()}).parse(value);
   const query=new URLSearchParams({limit:"20"});
   if(input.status)query.set("status",input.status);
   if(input.cursor)query.set("cursor",input.cursor);
   if(input.propertyId)query.set("property_id",input.propertyId);
   const {data,page}=checked(z.object({data:z.array(agreement).max(20),page:z.object({has_more:z.boolean(),next_cursor:z.string().nullish()})}),
     await gateway(base+"?"+query,"GET",undefined,bearer,{paginated:true}));
   if(page.has_more&&(!page.next_cursor||page.next_cursor===input.cursor)||data.some(r=>input.status&&r.status!==input.status||input.propertyId&&r.property_id!==input.propertyId))throw mismatch();
   return {items:data,cursor:page.has_more?page.next_cursor:null};
 }
 if(action==="agreement-templates"){
   const {kind,country}=scope.extend({kind:kinds,country:z.string().regex(/^[A-Z]{2}$/)}).parse(value);
   const items=checked(z.array(template),await gateway("/api/v1/owner/agreement-templates?"+new URLSearchParams({agreement_kind:kind,country}),"GET",undefined,bearer));
   if(items.some(t=>t.country!==country||t.agreement_kind!==kind||t.status!=="ACTIVE"))throw mismatch();
   return items;
 }
 if(action==="agreement-create"){
   const {intent,change}=scope.extend({intent:id,change:createAgreement}).parse(value);
   const result=checked(agreement,await gateway(base,"POST",change,bearer,{idempotencyKey:intent}));
   if(result.property_id!==change.property_id||result.agreement_kind!==change.agreement_kind)throw mismatch();
   return result;
 }
 const {agreementId}=target.strip().parse(value);
 const route=base+"/"+agreementId;
 let reply;
 if(action==="agreement-versions"){
   target.parse(value);
   return checked(z.array(revision),await gateway(route+"/versions","GET",undefined,bearer));
 }
 if(action==="agreement"){
   target.parse(value);
   reply=await gateway(route,"GET",undefined,bearer);
 }else if(action==="agreement-edit"){
   const {version,change}=target.extend({version:z.number().int().positive(),change:commands.edit}).parse(value);
   reply=await gateway(route,"PATCH",change,bearer,{version});
 }else{
   const kind=action.slice("agreement-".length) as Action;
   if(!Object.hasOwn(commands,kind))throw mismatch();
   const {intent,change}=target.extend({intent:id,change:commands[kind]}).parse(value);
   reply=await gateway(route+"/"+kind,"POST",change,bearer,{idempotencyKey:intent});
 }
 const result=checked(agreement,reply);
 if(result.id!==agreementId)throw mismatch();
 return result;
}
