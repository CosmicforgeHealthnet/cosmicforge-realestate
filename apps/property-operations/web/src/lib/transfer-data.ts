import {z} from "zod";
import {id} from "./contracts";
import {personalProperty} from "./portfolio-contracts";
import {checked,gateway,GatewayError} from "./gateway";

export const transferActions=new Set(["transfer-incoming","transfer-current","transfer-open","transfer-accept","transfer-submit","transfer-cancel"]);
const scope=z.strictObject({workspaceId:id});
const site=scope.extend({propertyId:id});
const version=z.int().positive(),time=z.iso.datetime({offset:true});
const kind=z.enum(["TRANSFER","SUCCESSION","INCAPACITY"]);
const linked=z.object({
 id,property_id:id,case_type:z.union([kind,z.literal("SALE")]),version,
 status:z.enum(["OPEN","EVIDENCE_PENDING","UNDER_REVIEW","CANCELLED","REJECTED","APPROVED","COMPLETED"]),
 recipient_accepted:z.boolean(),to_email:z.string().nullish(),reason:z.string().nullish(),decision_note:z.string().nullish(),
 sale_id:id.nullish(),created_at:time,updated_at:time
}).refine(r=>r.case_type==="SALE"?!!r.sale_id:!r.sale_id);
export type TitleCase=z.infer<typeof linked>;
const review=site.extend({caseId:id,version,intent:id});
const conflict=()=>new GatewayError(409,"VERSION_CONFLICT");
const docs=z.array(z.strictObject({document_type:z.string().regex(/^[A-Z][A-Z0-9_]{1,63}$/),media_id:id})).min(1).max(20)
 .refine(rows=>new Set(rows.map(r=>r.media_id)).size===rows.length);

export async function transferData(action:string,payload:unknown,bearer:string){
 const root="/api/v1/owner",incoming=root+"/ownership-transfers";
 async function list(){
  const page=checked(z.object({data:z.array(linked),page:z.object({has_more:z.literal(false)})}),
    await gateway(incoming+"/incoming","GET",undefined,bearer,{paginated:true}));
  return page.data;
 }
 if(action==="transfer-incoming"){
  scope.parse(payload);
  return list();
 }
 const {propertyId}=site.loose().parse(payload);
 const path=root+"/properties/"+propertyId;
 const base=path+"/ownership-transfer",same=linked.refine(r=>r.property_id===propertyId);
 if(action==="transfer-open"){
  const {input,intent,propertyVersion}=site.extend({propertyVersion:version,intent:id,input:z.strictObject({
   case_type:kind,to_email:z.email(),reason:z.string().max(2000).optional()
  })}).parse(payload);
  const p=checked(personalProperty,await gateway(path,"GET",undefined,bearer));
  if(p.id!==propertyId||p.version!==propertyVersion||p.status!=="ACTIVE")throw conflict();
  return checked(same.refine(r=>r.case_type===input.case_type&&r.to_email?.toLowerCase()===input.to_email.toLowerCase()&&r.status==="OPEN"&&!r.recipient_accepted),
    await gateway(base,"POST",input,bearer,{idempotencyKey:intent}));
 }
 if(action==="transfer-accept"){
  const {caseId,intent,version}=review.parse(payload);
  if(!(await list()).some(r=>r.id===caseId&&r.property_id===propertyId&&r.version===version&&!r.recipient_accepted&&r.status==="OPEN"))throw conflict();
  return checked(same.refine(r=>r.id===caseId&&r.status==="EVIDENCE_PENDING"&&r.recipient_accepted),
    await gateway(incoming+"/"+caseId+"/accept","POST",{},bearer,{idempotencyKey:intent}));
 }
 async function current(){return checked(same,await gateway(base,"GET",undefined,bearer));}
 if(action==="transfer-current"){
  site.parse(payload);
  try{return {item:await current()};}
  catch(e){if(e instanceof GatewayError&&e.status===404&&e.code==="OWNERSHIP_TRANSFER_NOT_FOUND")return {item:null};throw e;}
 }
 const submitted=action==="transfer-submit";
 const {caseId,intent,version:seen,documents}=review.extend({documents:submitted?docs:z.never().optional()}).parse(payload);
 const row=await current();
 if(row.id!==caseId||row.version!==seen||(submitted?row.status!=="EVIDENCE_PENDING"||!row.recipient_accepted:
  action!=="transfer-cancel"||!["OPEN","EVIDENCE_PENDING"].includes(row.status)))throw conflict();
 return checked(same.refine(r=>r.id===caseId&&r.status===(submitted?"UNDER_REVIEW":"CANCELLED")),
  await gateway(base+(submitted?"/submit":"/cancel"),"POST",submitted?{documents}:{},bearer,{idempotencyKey:intent}));
}
