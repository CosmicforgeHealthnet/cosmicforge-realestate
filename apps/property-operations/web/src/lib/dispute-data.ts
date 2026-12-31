import {z} from "zod";
import {checked,gateway,GatewayError} from "./gateway";
import {id} from "./contracts";
import {disputeTargets,disputeCategories,activeCases,caseStates} from "./dispute-types";

export const disputeActions=new Set(["case-list","case-read","case-open","case-update"]);
const time=z.iso.datetime({offset:true}),scope=z.strictObject({workspaceId:id});
const files=z.array(id).max(20).refine(a=>a.length===new Set(a).size);
const base=z.strictObject({target_type:z.enum(disputeTargets),category:z.enum(disputeCategories),
 summary:z.string().trim().min(1).max(4000),desired_outcome:z.string().trim().min(1).max(1000).optional()});
const opening=base.extend({target_id:id.optional(),evidence_media_ids:files}).refine(r=>r.target_type==="account"?!r.target_id:!!r.target_id);
const update=z.discriminatedUnion("action",[z.strictObject({action:z.literal("WITHDRAW")}),
 z.strictObject({action:z.literal("ADD_INFORMATION"),note:z.string().trim().min(1).max(2000).optional(),evidence_media_ids:files}).refine(r=>!!r.note||!!r.evidence_media_ids.length)]);
const evidence=z.object({media_id:id.nullish(),note:z.string().nullish(),submitted_by:z.string(),created_at:time});
const record=base.extend({id,target_id:id,property_id:id.nullish(),status:z.enum(caseStates),urgent:z.boolean(),version:z.int().positive(),
 desired_outcome:z.string().nullish(),admin_case_ref:z.string().nullish(),information_request:z.string().nullish(),
 resolution_code:z.string().nullish(),resolution_note:z.string().nullish(),resolved_at:time.nullish(),created_at:time,evidence:z.array(evidence)}).strip();
export type OwnerDispute=z.infer<typeof record>;
export async function disputeData(action:string,payload:unknown,bearer:string){
 const root="/api/v1/owner/disputes";
 if(action==="case-list"){
  const {status}=scope.extend({status:z.enum(caseStates).optional()}).parse(payload);
  const path=root+(status?"?status="+status:"");
  return checked(z.object({data:z.array(record.refine(r=>!status||r.status===status)),page:z.object({has_more:z.literal(false)})}),
   await gateway(path,"GET",undefined,bearer,{paginated:true})).data;
 }
 if(action==="case-open"){
  const {intent,input}=scope.extend({intent:id,input:opening}).parse(payload);
  const target=input.target_type==="account"?checked(z.object({account_id:id}),await gateway("/api/v1/owner/profile","GET",undefined,bearer)).account_id:input.target_id;
  return checked(record.refine(r=>r.target_type===input.target_type&&r.target_id===target&&r.category===input.category&&r.status==="OPEN"),
    await gateway(root,"POST",{...input,target_id:target},bearer,{idempotencyKey:intent}));
 }
 const read=scope.extend({caseId:id});
 const {caseId}=read.loose().parse(payload),path=root+"/"+caseId;
 if(action==="case-read")read.parse(payload);
 const before=checked(record.refine(r=>r.id===caseId),await gateway(path,"GET",undefined,bearer));
 if(action==="case-read")return before;
 const {intent,input,version}=read.extend({intent:id,input:update,version:z.int().positive()}).parse(payload);
 if(!activeCases.some(s=>s===before.status)||version!==before.version)throw new GatewayError(409,"VERSION_CONFLICT");
 const status=input.action==="WITHDRAW"?"WITHDRAWN":before.status==="AWAITING_INFORMATION"?"UNDER_REVIEW":before.status;
 return checked(record.refine(r=>r.id===caseId&&r.target_id===before.target_id&&r.version>before.version&&r.status===status),
  await gateway(path+"/updates","POST",input,bearer,{idempotencyKey:intent}));
}
