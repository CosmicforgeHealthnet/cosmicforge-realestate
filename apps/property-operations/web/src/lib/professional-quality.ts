import {z} from "zod";
import {id} from "./contracts";
import {checked,gateway,GatewayError} from "./gateway";
import {mandateData} from "./mandate-data";
import {roomData} from "./room-data";

const revision=z.number().int().positive(),score=revision.max(5),time=z.iso.datetime({offset:true});
const scores={communication:score,timeliness:score,clarity:score,professionalism:score,quality:score,comment:z.string().trim().max(2000),show_comment:z.boolean()};
const complaintKind=z.enum(["SERVICE","DELAY","BILLING","CONDUCT","CONFLICT_OF_INTEREST","CONFIDENTIALITY","REPORT_QUALITY","OTHER"]);
const reason=z.enum(["FACTUALLY_WRONG","CONFIDENTIAL","ABUSIVE","NOT_A_CLIENT","WRONG_DECISION","NEW_EVIDENCE"]);
const base=z.object({id,version:revision,state:z.string()});
const complaint=base.extend({mandate_id:id,kind:complaintKind,statement:z.string(),wanted:z.string(),evidence_ids:z.array(id).nullable(),
 respond_by:time,response:z.string(),proposal:z.string(),resolution:z.string(),closed_at:time.nullable()});
const review=base.extend({...scores,mandate_id:id,revision});
const challenge=base.extend({subject_id:id,subject_type:z.enum(["REVIEW","COMPLAINT"]),side:z.literal("CLIENT")});
const input=z.strictObject({workspaceId:id});
const write=input.extend({intent:id,mandateId:id});
const objection={reason,statement:z.string().trim().min(20).max(3000)};
const resolution={ACCEPT:"RESOLVED",WITHDRAW:"WITHDRAWN",ESCALATE:"ESCALATED"};
export type CaseRecord=z.infer<typeof complaint>;
export type ClientReview=z.infer<typeof review>;
export const qualityActions=new Set(["client-complaints","client-complain","client-review","client-withdraw","client-object","client-settle","client-appeal"]);

export async function qualityData(action:string,value:unknown,path:string,bearer:string){
 const list=async(cursor?:string)=>{
  const params=new URLSearchParams({limit:"20"});
  if(cursor)params.set("cursor",cursor);
  return checked(z.object({items:z.array(complaint).max(20),next_cursor:z.string().nullable()}).refine(v=>!v.next_cursor||v.next_cursor!==cursor),
    await gateway(path+"/complaints?"+params,"GET",undefined,bearer));
 };
 const cursor=z.string().min(1).max(512).optional();
 if(action==="client-complaints")return list(input.extend({cursor}).parse(value).cursor);
 const {workspaceId,mandateId,intent}=write.strip().parse(value);
 const post=(route:string,data:unknown)=>gateway(path+route,"POST",data,bearer,{idempotencyKey:intent});
 const changed=()=>new GatewayError(409,"VERSION_CONFLICT");
 if(action==="client-settle"||action==="client-appeal"){
  const command=write.extend({complaintId:id,version:revision,cursor});
  const args=command.strip().parse(value);
  const c=(await list(args.cursor)).items.find(v=>v.id===args.complaintId&&v.mandate_id===mandateId&&v.version===args.version);
  if(!c)throw changed();
  const root="/complaints/"+c.id;
  if(action==="client-appeal"){
    const {reason,statement}=command.extend(objection).parse(value);
    if(c.state!=="DISMISSED")throw changed();
    return checked(challenge.refine(x=>x.subject_id===c.id&&x.subject_type==="COMPLAINT"&&x.state==="OPEN"),await post(root+"/appeal",{reason,statement}));
  }
  const {decision,note}=command.extend({decision:z.enum(["ACCEPT","WITHDRAW","ESCALATE"]),note:z.string().trim().max(2000)}).parse(value);
  if(!["OPEN","ANSWERED"].includes(c.state)||decision==="ACCEPT"&&(c.state!=="ANSWERED"||!c.proposal.trim())||
    decision==="ESCALATE"&&c.state==="OPEN"&&Date.parse(c.respond_by)>Date.now())throw changed();
  return checked(complaint.refine(v=>v.id===c.id&&v.mandate_id===mandateId&&v.version>c.version&&v.state===resolution[decision]),
    await post(root+"/settle",{version:c.version,action:decision,note}));
 }
 const m=await mandateData("mandate",{workspaceId,mandateId},path,bearer);
 if(!("provider_accepted_at" in m)||!m.provider_accepted_at)throw changed();
 const root="/mandates/"+mandateId;
 if(action==="client-complain"){
  const {kind,statement,wanted,evidence_ids}=write.extend({kind:complaintKind,statement:z.string().trim().min(20).max(5000),
   wanted:z.string().trim().min(5).max(1000),evidence_ids:z.array(id).max(30)}).parse(value);
  if(evidence_ids.length){
   const files=await roomData("room-documents",{workspaceId,mandateId},path,bearer);
   if(!("items" in files)||!evidence_ids.every(id=>files.items.some(v=>v.id===id&&!!v.media_id&&v.state!=="QUARANTINED")))throw changed();
  }
  return checked(complaint.refine(v=>v.mandate_id===mandateId&&v.state==="OPEN"),await post(root+"/complaints",{kind,statement,wanted,evidence_ids}));
 }
 if(!["COMPLETED","CLOSED","TERMINATED","EXPIRED"].includes(m.state))throw changed();
 if(action==="client-object"){
  const {reason,statement}=write.extend(objection).parse(value);
  return checked(challenge.refine(v=>v.subject_type==="REVIEW"&&v.state==="OPEN"),await post(root+"/review/object",{reason,statement}));
 }
 if(action==="client-withdraw"){
  write.parse(value);
  return checked(review.refine(v=>v.mandate_id===mandateId&&v.state==="WITHDRAWN"),await post(root+"/review/withdraw",{}));
 }
 const data=z.object(scores).parse(write.extend(scores).parse(value));
 return checked(review.refine(v=>v.mandate_id===mandateId&&v.state==="PUBLISHED"),await post(root+"/review",data));
}
