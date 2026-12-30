import { randomUUID } from "node:crypto";
import { z } from "zod";
import { id } from "./contracts";
import { checked, gateway, GatewayError, prefix } from "./gateway";
import { openRecovery, sealRecovery } from "./browser-session";

export const recoveryCookie = "ownesto-recovery";
export const evidenceKind = z.enum(["IDENTITY_DOCUMENT","PHOTO_WITH_DOCUMENT"]);
const proof = z.object({
  recovery_token:z.string().min(40).max(60), expires_at:z.iso.datetime({offset:true}),
  evidence_required:z.array(evidenceKind).min(1).max(2),
});
const ticket = proof.extend({
  recovery_id:z.uuid(), remember:z.boolean(), completed:z.array(evidenceKind).max(2),
  pending:z.object({ media_id:id, kind:evidenceKind }).optional(),
});
type Ticket = z.infer<typeof ticket>;
const status = z.object({
  status:z.enum(["EVIDENCE_NEEDED","IN_REVIEW","REFUSED","APPROVED","CANCELLED","COMPLETED","EXPIRED"]),
  ready_at:z.string().nullish(),
});
export function recoverySummary(value:Ticket) {
  return { recovery_id:value.recovery_id, expires_at:value.expires_at, evidence_required:value.evidence_required,
    completed:value.completed, remember:value.remember };
}

export function readTicket(value?:string) {
  if(!value) return;
  const parsed = ticket.safeParse(openRecovery(value));
  if(parsed.success && Date.parse(parsed.data.expires_at)>Date.now()) return parsed.data;
}

type ResponseData = { data:unknown; cookie?:string; expires?:Date };
function remember(data:unknown,value:Ticket):ResponseData {
  return { data, cookie:sealRecovery(value), expires:value.remember?new Date(value.expires_at):undefined };
}
const changed = () => new GatewayError(409,"RECOVERY_CHANGED");
export async function recoveryRequest(action:string, path:string, input:unknown, cookie?:string):Promise<ResponseData> {
  const url=prefix+"/auth/"+path;
  if(action==="recovery-verify"){
    const {remember:save,...body}=z.object({challenge_id:id,code:z.string(),remember:z.boolean()}).parse(input);
    const result=checked(proof,await gateway(url,"POST",body));
    const value={...result,recovery_id:randomUUID(),remember:save,completed:[]};
    return remember(recoverySummary(value),value);
  }
  if(action==="recovery-cancel" && z.object({cancel_code:z.string()}).safeParse(input).success){
    await gateway(url,"POST",input);
    return {data:null};
  }
  const value=readTicket(cookie);
  const { recovery_id, ...args }=z.looseObject({recovery_id:z.uuid()}).parse(input);
  if(!value || value.recovery_id!==recovery_id)throw changed();
  if(action==="recovery-forget")return {data:null,cookie:""};
  if(action==="recovery-uploaded" && (!value.pending || args.media_id!==value.pending.media_id))throw changed();
  if(action==="recovery-evidence" && !value.evidence_required.includes(evidenceKind.parse(args.evidence_type)))throw changed();
  const result=await gateway(url,"POST",{...args,recovery_token:value.recovery_token});
  if(action==="recovery-cancel")return {data:null,cookie:""};
  if(action==="recovery-evidence"){
    const receipt=checked(z.object({media_id:id,upload:z.unknown()}),result);
    const kind=evidenceKind.parse(args.evidence_type);
    return remember(receipt,{...value,completed:value.completed.filter(k=>k!==kind),pending:{media_id:receipt.media_id,kind}});
  }
  if(action==="recovery-uploaded" && value.pending){
    const completed=[...new Set([...value.completed,value.pending.kind])];
    return remember(null,{...value,completed,pending:undefined});
  }
  const state=checked(status,result);
  return ["REFUSED","CANCELLED","COMPLETED","EXPIRED"].includes(state.status) ? {data:state,cookie:""} : {data:state};
}
