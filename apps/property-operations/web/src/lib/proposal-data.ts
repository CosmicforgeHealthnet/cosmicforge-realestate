import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";
import {professionalRequest} from "./professional-contracts";
import {requestDetail,disclosure,note,proposalActions,appointmentReceipt,type ResponseKind} from "./proposal-contracts";

export const reviewActions=new Set(["proposal-detail","proposal-disclosure",...Object.keys(proposalActions).map(k=>"proposal-"+k)]);
export async function reviewData(action:string,value:unknown,path:string,bearer:string){
 const ref=z.object({workspaceId:id,requestId:id});
 const {requestId}=ref.parse(value);
 const route=path+"/requests/"+requestId;
 const detail=async()=>checked(requestDetail.refine(r=>r.id===requestId),await gateway(route,"GET",undefined,bearer));
 const check=async()=>checked(disclosure.refine(r=>r.request_id===requestId),await gateway(route+"/conflict","GET",undefined,bearer));
 if(action==="proposal-detail")return detail();
 if(action==="proposal-disclosure")return check();
 const kind=action.slice("proposal-".length) as ResponseKind;
 if(!Object.hasOwn(proposalActions,kind))throw new GatewayError(400,"INVALID_REQUEST");
 const input=ref.extend({intent:id,quoteId:id.optional(),draft:z.unknown()}).strict().parse(value);
 const body=proposalActions[kind].parse(input.draft);
 const changed=()=>new GatewayError(409,"VERSION_CONFLICT");
 const post=(url:string)=>gateway(url,"POST",body,bearer,{idempotencyKey:input.intent});
 if(kind==="clarify")return checked(note.refine(m=>m.request_id===requestId&&m.side==="CLIENT"),await post(route+"/messages"));
 if(kind==="withdraw")return checked(professionalRequest.refine(r=>r.id===requestId&&r.state==="WITHDRAWN"),await post(route+"/withdraw"));
 if(kind==="waive"){
  const item=await check();
  if(item.outcome!=="WAIVER_REQUIRED"||!("digest" in body)||item.digest!==body.digest||item.findings?.some(f=>!f.waivable))throw changed();
  return checked(disclosure.refine(d=>d.id===item.id&&d.request_id===requestId&&d.outcome==="WAIVED"&&d.digest===item.digest),await post(route+"/conflict/waive"));
 }
 const item=await detail();
 const quote=item.quotes?.find(q=>q.id===input.quoteId&&q.state==="ISSUED");
 if(!quote||item.state!=="QUOTED")throw changed();
 const url=path+"/quotes/"+quote.id;
 if(kind==="decline")return checked(professionalRequest.refine(r=>r.id===requestId&&r.state==="DECLINED"),await post(url+"/decline"));
 if(Date.parse(quote.valid_until)<=Date.now()||!("digest" in body)||quote.digest!==body.digest||!["CLEAR","WAIVED"].includes(item.conflict??""))throw changed();
 return checked(appointmentReceipt.refine(m=>m.request_id===requestId&&m.quote_id===quote.id&&m.terms_digest===quote.digest&&m.currency===quote.currency&&m.fee_minor===quote.amount_minor),await post(url+"/accept"));
}
