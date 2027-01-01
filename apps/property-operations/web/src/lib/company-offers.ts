import {z} from "zod";
import {id,type Workspace} from "./contracts";
import {checked,gateway,GatewayError,prefix} from "./gateway";
import {governance,type Authority} from "./governance";

export const offerActions=new Set(["offer-sites","offer-page","offer-view","offer-draft","offer-move"]);
const scopes=z.enum(["PROPERTY","PARCEL","DEVELOPMENT"]);
const business=prefix+"/business/";
const sale=z.enum(["RENT","SALE","COMMERCIAL_LEASE","LAND_SALE","LAND_LEASE","OFF_PLAN"]);
const state=z.enum(["DRAFT","IN_REVIEW","PUBLISHED","PAUSED","COMPLETED","WITHDRAWN"]);
const move=z.enum(["SUBMIT","RETURN","PUBLISH","PAUSE","RESUME","WITHDRAW","COMPLETE"]);
const transitions={
 SUBMIT:[["DRAFT","PAUSED"],"IN_REVIEW"],PUBLISH:[["IN_REVIEW"],"PUBLISHED"],RETURN:[["IN_REVIEW"],"DRAFT"],
 PAUSE:[["PUBLISHED"],"PAUSED"],RESUME:[["PAUSED"],"PUBLISHED"],WITHDRAW:[["DRAFT","IN_REVIEW","PUBLISHED","PAUSED"],"WITHDRAWN"],
 COMPLETE:[["PUBLISHED","PAUSED"],"COMPLETED"]
} as const;
const includes=(values:readonly string[],v:string)=>values.includes(v);
const number=z.int().min(0).max(1e15),price=number.positive(),ccy=z.string().regex(/^[A-Z]{3}$/);
const txt=z.string().trim(),frequency=z.enum(["MONTHLY","QUARTERLY","BIANNUAL","ANNUAL","ONE_TIME"]);
const terms=z.object({frequency,term_months:z.int().min(0).max(1200).optional(),deposit_minor:number.optional(),service_charge_minor:number.optional(),
 agency_fee_minor:number.optional(),legal_fee_minor:number.optional(),undisclosed_charges:z.array(txt).max(20).optional(),permitted_use:z.array(txt).max(20).optional()});
const fields=z.object({description:txt.max(6000),property_type:txt.min(2).max(60),city:txt.min(2).max(120),state_region:txt.min(2).max(120),
 country_code:txt.regex(/^[A-Z]{2}$/),media:z.array(id).max(40),terms:terms.strict(),area_label:txt.max(120).optional(),features:z.array(txt.max(100)).max(50).optional(),
 land_area_sqm:z.number().positive().optional(),floor_area_sqm:z.number().positive().optional(),bedrooms:z.int().nonnegative().optional(),bathrooms:z.int().nonnegative().optional(),
 completion_on:z.iso.date().optional(),unit_label:txt.max(120).optional(),phase:txt.max(120).optional(),available_from:z.iso.date().optional()}).strict();
const item=z.object({id,scope_id:id,scope_kind:scopes,property_id:id.nullish(),subject_id:id.nullish(),kind:sale,state,title:txt,amount_minor:price,currency:ccy,version:z.int().positive(),
 organisation_id:id.optional(),assigned_to:id.nullish(),last_actor_id:id.nullish(),created_at:z.iso.datetime({offset:true}),external_reference:txt.nullish(),
 attributes:z.looseObject({terms:terms.loose(),media:z.array(id).max(40).optional()})});
const context=z.strictObject({workspaceId:id,scope:scopes});
const offset=z.int().min(0).max(100000).multipleOf(20);
const selection=context.extend({place:id,source:id}),detail=selection.extend({record:id});
const confirmation={reason:txt.min(3).max(2000),confirmed:z.literal(true),intent:id};
const draft=selection.extend({...confirmation,kind:sale,title:txt.min(3).max(200),subject_id:id.optional(),amount_minor:price,currency:ccy,attributes:fields});
const decision=detail.extend({...confirmation,action:move,version:z.int().positive(),reference:txt.min(3).max(300).optional(),attributes:fields.omit({terms:true}).optional()});
export type OfferSite={place:string;source:string;name:string;scope:z.infer<typeof scopes>;write:boolean};
export type OfferSites={items:OfferSite[];next?:string};
export type CompanyOffer=z.infer<typeof item>;
export type OfferDetail={record:CompanyOffer;moves:z.infer<typeof move>[];separated:boolean;history:{action:string;to_state:string;created_at:string}[]};
const denied=()=>new GatewayError(403,"PERMISSION_DENIED"),changed=()=>new GatewayError(409,"VERSION_CONFLICT");
const family=(scope:string,kind:string)=>scope==="PROPERTY"?["SALE","RENT","COMMERCIAL_LEASE"].includes(kind):scope==="PARCEL"?["LAND_SALE","LAND_LEASE"].includes(kind):kind==="OFF_PLAN";
function permits(m:Authority,cap:string,k:string,source:string){
 const grants=m.grants.filter(g=>g.capability===cap&&((g.scope_kind===k&&g.scope_id===source)||(g.inherit&&g.scope_kind==="COMPANY"&&g.scope_id===m.org)));
 return !grants.some(g=>g.deny)&&grants.some(g=>g.amount_limit_minor==null);
}
function content(a:z.infer<typeof fields>,kind:string,submit:boolean){
 const f=a.terms.frequency;
 if(kind!=="LAND_LEASE"&&(["SALE","LAND_SALE","OFF_PLAN"].includes(kind)!==(f==="ONE_TIME")))throw new GatewayError(400,"INVALID_REQUEST");
 if(new Set(a.media).size!==a.media.length||submit&&(a.media.length===0||a.description.length<40||kind.startsWith("LAND_")&&!a.land_area_sqm))throw new GatewayError(422,"OFFER_INCOMPLETE");
}
export async function offers(action:string,value:unknown,scope:{workspace:Workspace;access_token:string},account:(path:string,method:string,data?:unknown)=>Promise<unknown>){
 const w=scope.workspace,t=scope.access_token;
 const member=await governance("my-authority",{workspaceId:w.id},scope,account) as Authority;
 if(action==="offer-sites"){
  const {scope:k,after,start,q}=context.extend({after:id.optional(),start:offset,q:txt.max(120)}).parse(value);
  const items:OfferSite[]=[];
  const add=(source:string,place:string,name:string)=>{
   if(permits(member,"content:read",k,source))items.push({source,place,name,scope:k,write:permits(member,"content:write",k,source)});
  };
  if(!member.grants.some(g=>!g.deny&&g.capability==="content:read"))throw denied();
  if(k==="PROPERTY"){
   const page=checked(z.object({items:z.array(z.object({source_property_id:id,property_id:id.optional(),origin:z.literal("BUSINESS"),name:txt.optional()})).max(50),next_cursor:id.optional()})
     .refine(p=>!p.next_cursor||p.next_cursor!==after&&p.items.at(-1)?.source_property_id===p.next_cursor),
     await gateway(prefix+"/workspaces/"+w.id+"/properties/origins"+(after?"?after="+after:""),"GET",undefined,t));
   for(const p of page.items)if(p.property_id)add(p.source_property_id,p.property_id,w.role==="REPRESENTATIVE"&&p.name?p.name:"Property · "+p.source_property_id.slice(-8));
   return {items,next:page.next_cursor};
  }
  if(!member.grants.some(g=>!g.deny&&g.capability===k.toLowerCase()+":read"))throw denied();
  const proof=checked(z.object({access_token:txt.min(1),organisation_id:z.literal(member.org),origin:z.literal("BUSINESS")}),
    await account(prefix+"/auth/origin-access","POST",{origin:"BUSINESS",organisation_id:member.org}));
  const route=k==="DEVELOPMENT"?"developments":"parcels";
  const page=checked(z.object({limit:z.literal(20),offset:z.literal(start),items:z.array(z.object({id,organisation_id:z.literal(member.org),kind:z.literal(k),name:txt})).max(20)}),
   await gateway("/api/v1/business/"+route+"?limit=20&offset="+start+"&q="+encodeURIComponent(q),"GET",undefined,proof.access_token));
  for(const n of page.items)add(n.id,n.id,n.name);
  return {items};
 }
 const q=selection.loose().parse(value),k=q.scope,property=k==="PROPERTY";
 if(!permits(member,"content:read",k,q.source)||!property&&q.source!==q.place)throw denied();
 const path=business+(k==="DEVELOPMENT"?"development-offers":"market-offers");
 const options={canonicalProperty:property?q.place:undefined};
 const exact=item.refine(r=>r.scope_id===q.source&&r.scope_kind===k&&(property?r.property_id===q.source:r.property_id==null)&&
  family(k,r.kind)&&(!r.organisation_id||r.organisation_id===member.org));
 const write=permits(member,"content:write",k,q.source),publish=permits(member,"publication:approve",k,q.source);
 if(action==="offer-page"){
  const request=selection.extend({offset,state:state.optional()}).parse(value);
  return checked(z.object({items:z.array(exact).max(20),limit:z.literal(20),offset:z.literal(request.offset)})
    .refine(p=>new Set(p.items.map(r=>r.id)).size===p.items.length&&(!request.state||p.items.every(r=>r.state===request.state))),
    await gateway(path+"?scope_id="+q.place+"&offset="+request.offset+"&limit=20"+(request.state?"&state="+request.state:""),"GET",undefined,t,options));
 }
 if(action==="offer-draft"){
  const c=draft.parse(value);
  if(!write||!family(k,c.kind)||(["OFF_PLAN","RENT"].includes(c.kind)&&!c.subject_id)||k==="PARCEL"&&c.subject_id)throw denied();
  content(c.attributes,c.kind,false);
  if(property){
   checked(z.object({id:z.literal(q.source),kind:z.literal("PROPERTY")}),await gateway(business+"properties/"+q.place,"GET",undefined,t,options));
  }
  const body={scope_id:q.place,subject_id:c.subject_id,kind:c.kind,title:c.title,amount_minor:c.amount_minor,currency:c.currency,attributes:c.attributes,reason:c.reason};
  return checked(exact.refine(r=>r.state==="DRAFT"&&r.title===c.title&&r.kind===c.kind&&r.subject_id==c.subject_id&&r.amount_minor===c.amount_minor&&r.currency===c.currency),
   await gateway(path,"POST",body,t,{...options,idempotencyKey:c.intent}));
 }
 const {record}=detail.loose().parse(value);
 const view=checked(z.object({record:exact.refine(r=>r.id===record),history:z.array(z.object({entity_id:z.literal(record),entity_type:z.literal(k==="DEVELOPMENT"?"development_offer":"market_offer"),action:txt,to_state:state,created_at:z.iso.datetime({offset:true})})).max(500)}),
  await gateway(path+"/"+record,"GET",undefined,t,options));
 const r=view.record,separated=[r.last_actor_id,r.assigned_to].includes(member.account_id);
 const moves=move.options.filter(a=>includes(transitions[a][0],r.state)&&(a==="RETURN"?publish:a==="PUBLISH"?publish&&!separated:write));
 if(action==="offer-view")return {...view,moves,separated:r.state==="IN_REVIEW"&&separated};
 const c=decision.parse(value);
 if(c.version!==r.version)throw changed();
 if(!moves.includes(c.action))throw denied();
 if(c.action==="COMPLETE"&&!c.reference||c.action!=="SUBMIT"&&c.attributes)throw changed();
 if(c.attributes)content({...c.attributes,terms:r.attributes.terms},r.kind,true);
 const body={reason:c.reason,action:c.action,version:c.version,attributes:c.attributes,external_reference:c.action==="COMPLETE"?c.reference:undefined};
 return checked(exact.refine(v=>v.id===r.id&&v.version===r.version+1&&v.state===transitions[c.action][1]&&v.currency===r.currency&&v.amount_minor===r.amount_minor),
  await gateway(path+"/"+record+"/transitions","POST",body,t,{...options,idempotencyKey:c.intent}));
}
