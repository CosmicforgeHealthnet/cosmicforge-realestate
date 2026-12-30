import {expenseRequest} from "./supplier-expense";
import {award,price,ready,tender,tenderInput,validWindow} from "./tender";
import {siteVisit,visitActions} from "./supplier-visit";
import {z} from "zod";
import {id,type Workspace} from "./contracts";
import {checked,gateway,GatewayError,prefix} from "./gateway";
import {governance,type Authority} from "./governance";
import {permits} from "./customer-data";

export const supplyActions=new Set([...visitActions,"supply-expense-evaluate","supply-expense-create","supply-tender-list","supply-tender-new","supply-tender-read","supply-tender-approve","supply-tender-sync","supply-tender-select","supply-handover","supply-sites","supply-catalogue","supply-ledger","supply-order","supply-create","supply-review","supply-reconcile","supply-payment"]);
const pos=z.int().positive(), minor=z.int().nonnegative().max(9000000000000000), digest=z.string().regex(/^[a-f0-9]{64}$/);
const instant=z.iso.datetime({offset:true}),currency=z.literal("NGN"),text=z.string();
const base=z.strictObject({workspaceId:id}),site=base.extend({sourceId:id}),read=site.extend({reference:id});
const area=z.enum(["products","services","equipment","vendors","wholesale"]);
const ledger=z.enum(["orders","rentals","service-bookings","returns","warranties"]);
const variant=z.object({id,label:text,price_minor:minor,in_stock:z.boolean()});
const equipment=z.object({rate_unit:text,rate_minor:minor,minimum_units:pos,maximum_units:pos,deposit_minor:minor,currency,collection_terms:text});
const entry=z.object({id:id.optional(),version:pos.optional(),title:text.optional(),name:text.optional(),region:text.optional(),description:text.optional(),
 listing_modes:z.array(text).optional(),unit:text.optional(),currency:currency.optional(),variants:z.array(variant).optional(),terms:equipment.optional(),
 inspected_until:instant.optional(),scope:text.optional(),service_areas:z.array(text).optional(),property_type:z.array(text).optional(),rate_minor:minor.optional(),
 price_model:text.optional(),materials:text.optional(),exclusions:text.optional(),booking_conditions:text.optional(),return_terms:text.optional(),warranty_terms:text.optional(),
 delivery_terms:text.optional(),vendor_ref:digest.optional(),product_id:id.optional(),wholesale_price_book_id:id.optional(),listing_id:id.optional(),listing_version:pos.optional(),
 variant_id:id.optional(),minimum_quantity:text.optional(),tiers:z.array(z.object({through_qty:text.optional(),unit_price_minor:minor})).optional()});
const action=z.enum(["SUPPLY_PURCHASE","SUPPLY_SERVICE","SUPPLY_RENTAL","SUPPLY_RETURN"]);
const terms=z.object({rfq:award.optional(),source_version:pos,listing_id:id,listing_version:pos,amount_minor:minor,currency,deadline:instant,
 unit_id:id.optional(),property_type:text.min(2).max(50).optional(),region:text.min(2).max(32).optional(),scope:text.trim().min(5).max(500).optional(),
 unit:text.min(1).optional(),quantity:text.regex(/^(?:0|[1-9]\d{0,17})(?:\.\d{1,6})?$/).refine(q=>/[1-9]/.test(q)).optional(),variant_id:id.optional(),goods_tax_minor:minor.optional(),
 wholesale_price_book_id:id.optional(),starts_at:instant.optional(),duration_units:pos.max(8760).optional(),rental_tax_minor:minor.optional(),rental_deposit_minor:minor.optional(),
 claim_kind:z.enum(["WARRANTY","RETURN"]).optional(),delivery_digest:digest.optional(),original_command_id:id.optional()});
const payment=z.object({intent_id:id,state:text,amount_minor:minor,currency,settlement_state:text,funding_confirmed:z.boolean(),review_required:z.boolean().optional(),
 refunded_minor:minor,reversed_minor:minor,allocation:z.object({allocation_id:id,version:pos,seller_minor:minor,released_minor:minor}).optional()});
const provider=z.object({id,source_digest:digest,command_id:id,state:text,version:pos,remaining:text.optional(),booking_id:id.optional(),
 deliveries:z.array(z.object({id,quantity:text,reference:text,digest,dispatched_at:instant,decision:text.optional(),reason:text.optional()})).optional(),
 quote:z.object({id,request_id:id,scope:text,assessment:text,warranty_terms:text,exclusions:text,starts_at:instant,duration_minutes:pos,valid_until:instant,
  total_minor:minor,currency,digest,lines:z.array(z.object({description:text,quantity:pos,unit:text,unit_minor:minor}))}).optional(),
 invoice:z.object({order_id:id,command_id:id,source_digest:digest,amount_minor:minor,tax_minor:minor,fee_minor:minor,currency,digest,expires_at:instant,
  rental:z.object({rent_minor:minor,deposit_minor:minor}).optional()}).optional(),
 claim_history:z.array(z.object({action:text,state:text,reason:text.optional(),reference:text.optional(),at:instant,digest})).optional()});
const target=z.strictObject({assignment_id:id,manager_id:id,permission_version:pos,expires_at:instant});
const order=z.object({handover:target.optional(),id,version:pos,property_id:id,action,terms,digest,state:text,direct:z.boolean(),budget_id:id.optional(),observed_at:instant.optional(),
 provider:provider.optional(),pending:z.object({action:text}).optional(),payment:payment.optional(),payment_approval_id:id.optional(),payment_digest:digest.optional()})
.refine(o=>{
 const p=o.provider,i=p?.invoice;
 return (!p||p.command_id===o.id&&p.source_digest===o.digest&&p.state===o.state)&&(!p?.quote||p.quote.request_id===p.id)&&
  (!i||i.order_id===p?.id&&i.command_id===o.id&&i.source_digest===o.digest&&i.amount_minor===o.terms.amount_minor);
});
export type SupplyOrder=z.infer<typeof order>;
export type SupplyEntry=z.infer<typeof entry>;
export type SupplySite={source_property_id:string;name?:string;read:boolean;write:boolean;approve:boolean;work:boolean;create:boolean;request:boolean};
export type SupplySites={items:SupplySite[];next_cursor?:string};
export type SupplyPage<T>={items:T[];next?:string};
export type SupplyPayment=z.infer<typeof payment>;
const deny=()=>new GatewayError(403,"PERMISSION_DENIED");
const changed=()=>new GatewayError(409,"SUPPLY_CHANGED");
const decision=z.enum(["AUTHORIZE","ACCEPT_QUOTE","DISPUTE","ACCEPT","CANCEL","CONFIRM_RENTAL","RETURN_RENTAL"]);
export async function supplyData(operation:string,value:unknown,scope:{workspace:Workspace;access_token:string},account:(path:string,method:string,data?:unknown)=>Promise<unknown>){
 const w=scope.workspace;
 const member=w.kind==="BUSINESS"?await governance("my-authority",{workspaceId:w.id},scope,account) as Authority:null;
 if(!member&&w.role!=="OWNER"||!permits(member,"maintenance:read"))throw deny();
 const finance=(right:string)=>{
  if(!member)return true;
  const entries=member.grants.filter(g=>g.scope_kind==="COMPANY"&&g.scope_id===member.org&&g.capability==="finance:"+right);
  return !entries.some(g=>g.deny)&&entries.some(g=>g.amount_limit_minor==null);
 };
 const rights=(source:string)=>{
  const write=finance("write")&&permits(member,"maintenance:write",source);
  const creators=member?.grants.filter(g=>g.capability==="approvals:create"&&g.scope_kind==="COMPANY"&&g.scope_id===member.org)??[];
  const request=creators.some(g=>!g.deny&&g.amount_limit_minor==null)&&!creators.some(g=>g.deny);
  return {request,read:finance("read"),write,work:write&&permits(member,"maintenance:approve",source),create:write&&permits(member,"property:read",source),approve:finance("approve")&&permits(member,"maintenance:write",source)};
 };
 if(operation==="supply-sites"){
   const {after}=base.extend({after:id.optional()}).parse(value);
   const item=z.object({origin:z.literal(member?"BUSINESS":"OWNER"),name:text.optional(),source_property_id:id});
   const page=checked(z.object({items:z.array(item).max(50),next_cursor:id.optional()}).refine(p=>!p.next_cursor||p.next_cursor!==after&&p.items.at(-1)?.source_property_id===p.next_cursor),
     await gateway(prefix+"/workspaces/"+w.id+"/properties/origins"+(after?"?after="+after:""),"GET",undefined,scope.access_token));
   return {...page,items:page.items.filter(p=>permits(member,"maintenance:read",p.source_property_id)).map(p=>({...p,name:w.role==="STAFF"?undefined:p.name,...rights(p.source_property_id)}))};
 }
 const {sourceId}=site.strip().parse(value);
 if(!permits(member,"maintenance:read",sourceId))throw deny();
 const auth=rights(sourceId);
 const grant=member?{origin:"BUSINESS",organisation_id:member.org}:{origin:"OWNER"};
 const proof=checked(z.object({access_token:text.min(1),origin:z.literal(grant.origin),organisation_id:member?z.literal(member.org):z.undefined().optional()}),
  await account(prefix+"/auth/origin-access","POST",grant));
 const root=member?"/api/v1/business":"/api/v1/owner";
 const get=(path:string)=>gateway(root+path,"GET",undefined,proof.access_token);
 const send=(path:string,data:object,intent:string)=>gateway(root+"/supply/"+path,"POST",data,proof.access_token,{idempotencyKey:intent});
 const query=new URLSearchParams({property_id:sourceId});
 const match=order.refine(o=>o.property_id===sourceId);
 if(operation==="supply-catalogue"){
  const {kind,cursor,q,region}=site.extend({kind:area,cursor:id.optional(),q:text.trim().max(100),region:text.trim().max(50)}).parse(value);
  if(!member&&kind==="wholesale")throw deny();
  query.set("kind",kind);
  if(cursor)query.set("cursor",cursor);
  if(q)query.set("q",q);
  if(region)query.set("region",region);
  const items=entry.refine(e=>kind==="wholesale"?!!(e.wholesale_price_book_id&&e.listing_id&&e.listing_version&&e.variant_id&&e.unit&&e.title&&e.currency):
   kind==="vendors"?!!(e.vendor_ref&&e.product_id&&e.title):!!(e.id&&e.version&&(kind==="services"?e.name&&e.currency&&e.service_areas&&e.property_type:e.title&&(kind==="equipment"?e.terms&&e.inspected_until:e.variants&&e.currency&&e.unit))));
  const page=checked(z.object({items:z.array(items).max(50),next_cursor:id.optional()}),await get("/supply/catalogue?"+query));
  const last=page.items.at(-1);
  const next=page.next_cursor??(page.items.length===50?last?.wholesale_price_book_id??last?.id??last?.product_id:undefined);
  if(next&&next===cursor)throw changed();
  return {items:page.items,next};
 }
 if(!auth.read)throw deny();
 if(operation==="supply-ledger"){
  const {filter,cursor}=site.extend({filter:ledger,cursor:id.optional()}).parse(value);
  if(!member&&filter!=="orders")throw deny();
  if(cursor)query.set("cursor",cursor);
  const raw=await get("/supply/"+filter+"?"+query);
  const list=z.array(match).max(50);
  const items=member?checked(z.object({items:list}),raw).items:checked(list,raw);
  const next=items.length===50?items.at(-1)?.id:undefined;
  if(next&&next===cursor)throw changed();
  return {items,next};
 }
 const sourceVersion=async()=>member?checked(z.object({id:z.literal(sourceId),organisation_id:z.literal(member.org),kind:z.literal("PROPERTY"),state:z.literal("ACTIVE"),currency,version:pos}),await get("/properties/"+sourceId)).version:
    checked(z.object({property_id:z.literal(sourceId),primary:z.object({is_primary:z.literal(true),status:z.literal("VERIFIED"),version:pos})}),await get("/properties/"+sourceId+"/ownership")).primary.version;
 const expense=operation.startsWith("supply-expense-");
 if(expense&&(!auth.request||!auth.approve||!member))throw deny();
 if(operation.startsWith("supply-tender-")||expense&&z.object({decision:text}).parse(value).decision==="PUBLISH"){
  const record=tender.refine(({grant:g})=>g.property_id===sourceId&&(member?g.organisation_id===member.org&&!g.owner_account_id&&!!g.budget_id&&g.budget_line_no>0:!!g.owner_account_id&&g.organisation_id===null&&g.budget_id===null&&g.budget_line_no===0));
  if(operation==="supply-tender-list"){
   if(!member)throw deny();
   const {cursor}=site.extend({cursor:id.optional()}).parse(value);
   if(cursor)query.set("cursor",cursor);
   const {items}=checked(z.object({items:z.array(record).max(50)}),await get("/supply/rfqs?"+query));
   const next=items.length===50?items.at(-1)?.grant.id:undefined;
   if(next&&cursor===next)throw changed();
   return {items,next};
  }
  if(operation==="supply-tender-new"){
   if(!auth.create)throw deny();
   const {input,intent}=site.extend({input:tenderInput,intent:id}).parse(value);
   if((member?!input.budget_id||!input.budget_line_no:input.budget_id||input.budget_line_no)||!validWindow(input,Date.now()))throw changed();
   const version=await sourceVersion();
   return checked(record.refine(q=>q.state==="PROPOSED"&&q.grant.source_version===version&&q.grant.budget_minor===input.budget_minor),
     await send("rfqs",{...input,property_id:sourceId,source_version:version},intent));
  }
  const {reference}=read.strip().parse(value),path="rfqs/"+reference;
  const bound=record.refine(q=>q.grant.id===reference);
  const current=checked(bound,await get("/supply/"+path));
  if(expense&&member)return expenseRequest(operation,value,member,scope.access_token,current);
  if(operation==="supply-tender-read"){read.parse(value);return current;}
  const revision=read.extend({version:pos,digest,intent:id});
  const {version,digest:hash,intent}=revision.strip().parse(value),g=current.grant;
  if(version!==current.version||hash!==g.digest||Date.parse(g.deadline)<=Date.now())throw changed();
  const updated=bound.refine(q=>q.version>version&&q.grant.digest===hash);
  if(operation==="supply-tender-approve"){
   const {approval_id}=revision.extend({approval_id:z.uuidv7().optional()}).parse(value);
   if(!auth.approve||!!member!==!!approval_id||current.state!=="PROPOSED")throw deny();
   return checked(updated.refine(q=>q.state==="APPROVED"),await send(path+(member?"/approve":"/authorize"),{version,digest:hash,approval_id},intent));
  }
  if(operation==="supply-tender-sync"){
   revision.parse(value);
   if(!auth.write||current.state==="PROPOSED")throw deny();
   return checked(updated.refine(q=>q.state==="PUBLISHED"),await send(path+"/reconcile",{version},intent));
  }
  if(operation!=="supply-tender-select"||!auth.create)throw deny();
  const {rfq}=revision.extend({rfq:award}).parse(value);
  const bid=current.supplier?.offers.find(b=>b.rfq.bid_id===rfq.bid_id&&b.rfq.offer_digest===rfq.offer_digest&&b.rfq.bid_version===rfq.bid_version&&
   b.rfq.request_version===rfq.request_version&&b.rfq.line_id===rfq.line_id&&rfq.request_id===g.id);
  if(!bid||g.source_version!==await sourceVersion()||!ready(current,bid,Date.now()))throw changed();
  const cost=price(bid)!;
  const payload={property_id:sourceId,action:"SUPPLY_PURCHASE",...(member?{budget_id:g.budget_id,budget_line_no:g.budget_line_no}:{}),
    terms:{rfq,source_version:g.source_version,listing_id:bid.product_id,listing_version:bid.product_version,variant_id:bid.variant_id,
      currency:"NGN",deadline:bid.due_at,unit:bid.unit,quantity:bid.quantity,...cost}};
  return checked(match.refine(o=>o.direct&&o.state==="PENDING"&&o.action==="SUPPLY_PURCHASE"&&o.terms.rfq?.offer_digest===rfq.offer_digest&&
   o.terms.listing_id===bid.product_id&&o.terms.amount_minor===cost.amount_minor&&o.terms.quantity===bid.quantity),
    await send(member?"purchase-requests":"orders",payload,intent));
 }
 if(operation==="supply-create"){
  if(!auth.create)throw deny();
  const data=site.extend({intent:id,action,terms:terms.omit({source_version:true,rfq:true}).strict(),budget_id:id.optional(),budget_line_no:pos.optional()}).parse(value);
  const t=data.terms,expiry=Date.parse(t.deadline),now=Date.now();
  if(expiry<=now||expiry>now+30*86400000||!member&&(t.wholesale_price_book_id||data.budget_id||data.budget_line_no)||member&&(!data.budget_id||!data.budget_line_no))throw changed();
  const source=await sourceVersion();
  const result=await send(member?"purchase-requests":"orders",{property_id:sourceId,budget_id:data.budget_id,budget_line_no:data.budget_line_no,action:data.action,terms:{...t,source_version:source}},data.intent);
  return checked(match.refine(o=>o.direct&&o.state==="PENDING"&&o.action===data.action&&o.terms.listing_id===t.listing_id&&o.terms.amount_minor===t.amount_minor),result);
 }
 const {reference}=read.strip().parse(value),path="orders/"+reference;
 const bound=match.refine(o=>o.id===reference);
 const fresh=checked(bound,await get("/supply/"+path));
 if(expense&&member)return expenseRequest(operation,value,member,scope.access_token,fresh);
 if(visitActions.has(operation)){
  if(!auth.write)throw deny();
  return siteVisit(operation,value,fresh,auth.work,suffix=>get("/supply/"+path+"/visit"+suffix),
    (suffix,data,key)=>send(path+"/visit"+suffix,data,key));
 }
 if(operation==="supply-order"){read.parse(value);return fresh;}
 if(operation==="supply-payment"){
  read.parse(value);
  if(!fresh.payment)throw changed();
  return checked(payment.refine(p=>p.intent_id===fresh.payment?.intent_id&&p.amount_minor===fresh.terms.amount_minor),await get("/supply/"+path+"/payment"));
 }
 const write=read.extend({intent:id,version:pos});
 const {intent,version}=write.strip().parse(value);
 if(fresh.version!==version)throw changed();
 const updated=bound.refine(o=>o.version>version&&o.digest===fresh.digest);
 if(operation==="supply-handover"){
  if(!auth.approve||fresh.direct||fresh.action==="SUPPLY_RETURN")throw deny();
  const data=write.extend({action:z.enum(["GRANT","REVOKE"]),target,digest}).parse(value);
  const old=fresh.handover,expiry=Date.parse(data.target.expires_at);
  const same=(h?:z.infer<typeof target>)=>h&&h.assignment_id===data.target.assignment_id&&h.manager_id===data.target.manager_id&&h.permission_version===data.target.permission_version&&Date.parse(h.expires_at)===Date.parse(data.target.expires_at);
  if(fresh.digest!==data.digest||(data.action==="REVOKE"?!same(old):
    old&&Date.parse(old.expires_at)>Date.now()||expiry<=Date.now()||expiry>Date.now()+90*86400000))throw changed();
  return checked(updated.refine(o=>data.action==="REVOKE"?!o.handover:!!same(o.handover)),await send(path+"/handover",{version,digest:data.digest,action:data.action,target:data.target},intent));
 }
 if(operation==="supply-reconcile"){
  write.parse(value);
  if(!auth.write||fresh.state==="PENDING")throw deny();
  return checked(updated,await send(path+"/reconcile",{version},intent));
 }
 if(!auth.approve||operation!=="supply-review")throw deny();
 const {action:choice,digest:hash,reason,approval_id,usage_minutes}=write.extend({action:decision,digest,reason:text.trim().min(5).max(500).optional(),approval_id:id.optional(),usage_minutes:minor.optional()}).parse(value);
 if(!!approval_id!==(!!member&&["AUTHORIZE","ACCEPT_QUOTE"].includes(choice)))throw deny();
 return checked(updated,await send(path+(member?"/approve":"/authorize"),{version,digest:hash,action:choice,reason,approval_id,usage_minutes},intent));
}
