import {z} from "zod";
import {checked,gateway,GatewayError} from "./gateway";
import {id} from "./contracts";
import {delegable} from "./owner-grants";

export const rightsActions=new Set(["rights-parties","rights-invites","rights-mine","rights-history","rights-add","rights-remove","rights-respond","rights-request","rights-decide"]);
const role=z.enum(["CO_OWNER","AUTHORIZED_REPRESENTATIVE","ESTATE_EXECUTOR","BENEFICIAL_OWNER"]);
const capability=z.enum(delegable);
const time=z.iso.datetime({offset:true}),share=z.int().min(1).max(9999);
const scope=z.strictObject({workspaceId:id}),site=scope.extend({propertyId:id}),write=site.extend({intent:id});
const party=z.object({id,party_role:z.union([role,z.literal("OWNER")]),status:z.string(),linked:z.boolean(),invite_email:z.string().nullish(),
 display_name:z.string(),share_bps:z.int().min(0).max(10000).nullish(),capabilities:z.array(z.string()),valid_until:time.nullish(),created_at:time});
const invite=z.object({party_id:id,property_id:id,property_title:z.string(),party_role:role,share_bps:share.nullish(),capabilities:z.array(z.string()),valid_until:time.nullish(),created_at:time});
const change=z.strictObject({party_role:role,display_name:z.string().trim().min(1).max(160),email:z.email().optional(),share_bps:share.optional(),
 capabilities:z.array(capability).max(30).refine(a=>a.length===new Set(a).size),valid_until:time.optional(),evidence_media_id:id.optional()}).refine(r=>{
 const representative=["AUTHORIZED_REPRESENTATIVE","ESTATE_EXECUTOR"].includes(r.party_role);
 return !!(r.email||r.party_role==="BENEFICIAL_OWNER")&&(representative?!r.share_bps:r.capabilities.length===0)
  &&(r.party_role!=="AUTHORIZED_REPRESENTATIVE"||!!r.valid_until)&&(!r.valid_until||Date.parse(r.valid_until)>Date.now());
});
const purpose=z.enum(["LISTING_PUBLISH","SALE","MANAGER_ASSIGNMENT","OWNERSHIP_TRANSFER","PRICE_CHANGE","LEASE"]);
const target=z.enum(["property","listing","sale_transaction","manager_assignment","agreement","price_schedule"]);
const consent=z.object({id,property_id:id,party_id:id,action_type:z.string(),target_type:z.string(),target_id:id,decision:z.string(),
 property_title:z.string().optional(),expires_at:time,created_at:time,decision_note:z.string().nullish(),decided_at:time.nullish()});
const proposal=z.strictObject({action_type:purpose,target_type:target,target_id:id});
const status=z.object({action_type:purpose,target_id:id,threshold:z.string(),satisfied:z.boolean(),consents:z.array(consent)});
const ownership=z.object({property_id:id,primary:z.object({status:z.string()}),parties:z.array(party)});
export type OwnerParty=z.infer<typeof party>;
export type Invitation=z.infer<typeof invite>;
export type Consent=z.infer<typeof consent>;
export type ConsentStatus=z.infer<typeof status>;
export type Parties=z.infer<typeof ownership>;
const changed=()=>new GatewayError(409,"VERSION_CONFLICT");
export async function rightsData(action:string,payload:unknown,bearer:string){
 const owner="/api/v1/owner",asks=owner+"/consents",invitations=owner+"/co-owner-invitations";
 async function list<T extends z.ZodType>(path:string,model:T){
  return checked(z.object({data:z.array(model),page:z.object({has_more:z.literal(false)})}),
   await gateway(path,"GET",undefined,bearer,{paginated:true})).data;
 }
 if(action==="rights-invites"){scope.parse(payload);return list(invitations,invite);}
 if(action==="rights-mine"){scope.parse(payload);return list(asks,consent);}
 const {propertyId}=site.loose().parse(payload);
 const path=owner+"/properties/"+propertyId;
 async function read(){return checked(ownership.refine(r=>r.property_id===propertyId),await gateway(path+"/ownership","GET",undefined,bearer));}
 if(action==="rights-parties"){site.parse(payload);return read();}
 if(action==="rights-history"){site.parse(payload);return list(path+"/consents",consent.refine(c=>c.property_id===propertyId));}
 const {intent}=write.loose().parse(payload),headers={idempotencyKey:intent};
 if(action==="rights-add"){
  const {input,reviewedStatus}=write.extend({input:change,reviewedStatus:z.string()}).parse(payload);
  const record=await read();
  if(record.primary.status!==reviewedStatus||["UNDER_VERIFICATION","TRANSFER_PENDING","TRANSFERRED","REJECTED"].includes(reviewedStatus))throw changed();
  const expected=input.email?"INVITED":"ACTIVE";
  return checked(party.refine(r=>r.party_role===input.party_role&&r.status===expected&&r.display_name===input.display_name&&
    r.invite_email?.toLowerCase()===input.email?.toLowerCase()&&r.share_bps==input.share_bps&&
    r.capabilities.length===input.capabilities.length&&input.capabilities.every(c=>r.capabilities.includes(c))),
    await gateway(path+"/co-owners","POST",input,bearer,headers));
 }
 if(action==="rights-remove"){
  const {partyId,role,status}=write.extend({partyId:id,role:z.string(),status:z.enum(["ACTIVE","INVITED"])}).parse(payload);
  if(!(await read()).parties.some(p=>p.id===partyId&&p.party_role!=="OWNER"&&p.party_role===role&&p.status===status))throw changed();
  return checked(party.refine(p=>p.id===partyId&&p.status==="REVOKED"),await gateway(path+"/co-owners/"+partyId,"DELETE",undefined,bearer,headers));
 }
 if(action==="rights-respond"){
  const {partyId,accept}=write.extend({partyId:id,accept:z.boolean()}).parse(payload);
  const selected=(await list(invitations,invite)).find(r=>r.party_id===partyId&&r.property_id===propertyId);
  if(!selected||accept&&selected.valid_until&&Date.parse(selected.valid_until)<=Date.now())throw changed();
  return checked(party.refine(p=>p.id===partyId&&p.party_role===selected.party_role&&(accept?p.status==="ACTIVE"&&p.linked:p.status==="REVOKED")),
    await gateway(invitations+"/"+partyId+(accept?"/accept":"/decline"),"POST",{},bearer,headers));
 }
 if(action==="rights-request"){
  const {input}=write.extend({input:proposal}).parse(payload);
  if(input.target_type==="property"&&input.target_id!==propertyId)throw changed();
  return checked(status.refine(r=>r.target_id===input.target_id&&r.action_type===input.action_type&&r.consents.every(c=>c.property_id===propertyId&&c.target_id===input.target_id&&c.action_type===input.action_type)),
    await gateway(path+"/consents","POST",input,bearer,headers));
 }
 const {consentId,targetId,input}=write.extend({consentId:id,targetId:id,input:z.strictObject({decision:z.enum(["APPROVED","REJECTED"]),note:z.string().max(1000).optional()})}).parse(payload);
 if(!(await list(asks,consent)).some(c=>c.id===consentId&&c.target_id===targetId&&c.property_id===propertyId&&c.decision==="PENDING"&&Date.parse(c.expires_at)>Date.now()))throw changed();
 return checked(consent.refine(r=>r.id===consentId&&r.target_id===targetId&&r.property_id===propertyId&&r.decision===input.decision),
    await gateway(asks+"/"+consentId+"/decision","POST",input,bearer,headers));
}
