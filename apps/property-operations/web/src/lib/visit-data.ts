import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";
import {visitStages,viewing,visitInputs,type ViewingAction} from "./viewing-contracts";

export const visitActions=new Set(["viewings","viewing",...Object.keys(visitInputs).map(k=>"viewing-"+k)]);
const path="/api/v1/owner/viewings";
const scope=z.strictObject({workspaceId:id,viewingId:id});
const invalid=()=>new GatewayError(502,"INVALID_GATEWAY_RESPONSE");
export async function visitData(action:string,payload:unknown,bearer:string){
  if(action==="viewings"){
    const input=z.strictObject({workspaceId:id,status:visitStages.optional(),cursor:z.string().min(1).max(512).optional()}).parse(payload);
    const query=new URLSearchParams({limit:"20"});
    if(input.status)query.set("status",input.status);
    if(input.cursor)query.set("cursor",input.cursor);
    const {data,page}=checked(z.object({data:z.array(viewing).max(20),page:z.object({has_more:z.boolean(),next_cursor:z.string().nullish()})}),
      await gateway(path+"?"+query,"GET",undefined,bearer,{paginated:true}));
    if((page.has_more&&(!page.next_cursor||page.next_cursor===input.cursor))||data.some(v=>input.status&&v.status!==input.status))throw invalid();
    return {items:data,cursor:page.has_more?page.next_cursor:null};
  }
  const {viewingId}=scope.strip().parse(payload);
  const target=path+"/"+viewingId;
  let raw;
  if(action==="viewing"){
    scope.parse(payload);
    raw=await gateway(target,"GET",undefined,bearer);
  }else if(action==="viewing-notes"){
    const {change,version}=scope.extend({change:visitInputs.notes,version:z.number().int().positive()}).parse(payload);
    raw=await gateway(target,"PATCH",change,bearer,{version});
  }else{
    const command=action.slice("viewing-".length) as ViewingAction;
    if(!Object.hasOwn(visitInputs,command))throw invalid();
    const {change,intent}=scope.extend({change:visitInputs[command],intent:id}).parse(payload);
    raw=await gateway(target+"/"+command,"POST",change,bearer,{idempotencyKey:intent});
  }
  // Drop the one-time access code. Only the attendee supplies it at arrival.
  const result=checked(viewing,raw);
  if(result.id!==viewingId)throw invalid();
  return result;
}
