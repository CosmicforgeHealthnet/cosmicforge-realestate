import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";
import {equipment,register,scheduleInput,scheduleEdit,schedule,observation} from "./facilities";

const scope=z.strictObject({workspaceId:id,propertyId:id});
const target={recordId:id,version:z.number().int().positive()};
export const facilityActions=new Set(["equipment","equipment-add","equipment-edit","schedules","schedule-add","schedule-edit","observations","observation-status"]);
export async function facilityData(action:string,value:unknown,bearer:string){
 const {propertyId}=scope.strip().parse(value);
 const root="/api/v1/owner/properties/"+propertyId;
 const assetPath=root+"/assets",schedulePath=root+"/preventive-schedules",reports=root+"/observations";
 const asset=register.refine(r=>r.property_id===propertyId);
 const plan=schedule.refine(r=>r.property_id===propertyId);
 const report=observation.refine(r=>r.property_id===propertyId);
 if(action==="equipment")return checked(z.array(asset),await gateway(assetPath+"?include_retired=true","GET",undefined,bearer));
 if(action==="schedules")return checked(z.array(plan),await gateway(schedulePath,"GET",undefined,bearer));
 if(action==="observations")return checked(z.array(report),await gateway(reports,"GET",undefined,bearer));
 if(action==="equipment-add"){
  const input=scope.extend({intent:id,draft:equipment}).parse(value);
  return checked(asset,await gateway(assetPath,"POST",input.draft,bearer,{idempotencyKey:input.intent}));
 }
 if(action==="schedule-add"){
  const input=scope.extend({intent:id,draft:scheduleInput}).parse(value);
  return checked(plan,await gateway(schedulePath,"POST",input.draft,bearer,{idempotencyKey:input.intent}));
 }
 if(action==="equipment-edit"){
  const {recordId,draft,version}=scope.extend({...target,draft:equipment}).parse(value);
  return checked(asset.refine(r=>r.id===recordId),await gateway(assetPath+"/"+recordId,"PUT",draft,bearer,{version}));
 }
 if(action==="schedule-edit"){
  const {recordId,draft,version}=scope.extend({...target,draft:scheduleEdit}).parse(value);
  const known=checked(z.array(plan),await gateway(schedulePath,"GET",undefined,bearer));
  if(!known.some(r=>r.id===recordId&&r.version===version&&r.status!=="RETIRED"))throw new GatewayError(409,"VERSION_CONFLICT");
  return checked(plan.refine(r=>r.id===recordId),await gateway("/api/v1/owner/preventive-schedules/"+recordId,"PATCH",draft,bearer,{version}));
 }
 const {recordId,version,draft}=scope.extend({...target,draft:z.strictObject({status:z.enum(["ACKNOWLEDGED","CLOSED"])})}).parse(value);
 return checked(report.refine(r=>r.id===recordId&&r.status===draft.status),await gateway(reports+"/"+recordId+"/status","POST",draft,bearer,{version}));
}
