import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";
import {allocation,repair,repairDrafts,serviceHistory,variation,type RepairCommand} from "./maintenance";

export const repairActions=new Set(["repair-history","repair-split","repair-changes",...Object.keys(repairDrafts).map(k=>"repair-"+k)]);
const ref=z.object({workspaceId:id,recordId:id});
const version=z.number().int().positive();
function match(valid:boolean){
 if(!valid)throw new GatewayError(502,"INVALID_GATEWAY_RESPONSE");
}
export async function repairData(action:string,value:unknown,bearer:string){
 const {recordId}=ref.parse(value);
 const root="/api/v1/owner/maintenance/"+recordId;
 if(action==="repair-history"){
  const row=checked(serviceHistory,await gateway(root+"/asset-service","GET",undefined,bearer));
  match(row.request_id===recordId);
  return row;
 }
 if(action==="repair-changes"){
  const rows=checked(z.array(variation),await gateway(root+"/change-orders","GET",undefined,bearer));
  match(rows.every(v=>v.request_id===recordId));
  return rows;
 }
 if(action==="repair-split"){
  const row=checked(allocation,await gateway(root+"/cost-share","GET",undefined,bearer));
  match(row.request_id===recordId);
  return row;
 }
 const command=action.slice(7) as RepairCommand;
 if(!Object.hasOwn(repairDrafts,command))throw new GatewayError(400,"INVALID_REQUEST");
 const input=ref.extend({intent:id,version,draft:z.unknown(),change:id.optional(),revision:version.optional()}).strict().parse(value);
 const body=repairDrafts[command].parse(input.draft);
 const route=command==="triage"?"":command==="decision"?"/change-orders/"+id.parse(input.change)+"/decision":"/"+command;
 const ifMatch=command==="triage"?input.version:command==="decision"?version.parse(input.revision):undefined;
 if(command==="completion" && "decision" in body && body.decision==="ACCEPT"){
  const current=checked(repair,await gateway(root,"GET",undefined,bearer));
  if(current.id!==recordId||current.version!==input.version||current.job?.payment_collection!=="OFF_PLATFORM")
   throw new GatewayError(409,"REVIEW_PAYMENT_REQUIRED");
 }
 const raw=await gateway(root+route,command==="triage"?"PATCH":"POST",
  command==="job-events"?{...body,event_id:input.intent}:body,bearer,{idempotencyKey:input.intent,version:ifMatch});
 if(command==="decision"||command==="change-orders"){
  const row=checked(variation,raw);
  match(row.request_id===recordId&&(command!=="decision"||row.id===input.change));
  return row;
 }
 if(command==="cost-share"){
  const row=checked(allocation,raw);
  match(row.request_id===recordId&&"quote_id" in body&&body.quote_id===row.quote_id);
  return row;
 }
 const row=checked(repair,raw);
 match(command==="warranty-claim"?row.warranty_of_request_id===recordId:row.id===recordId);
 return row;
}
