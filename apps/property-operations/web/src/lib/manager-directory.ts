import {z} from "zod";
import {checked,gateway,GatewayError} from "./gateway";
import {id} from "./contracts";

export const directoryActions=new Set(["pm-search","pm-profile","pm-capacity","pm-packages","pm-quote","pm-lock","pm-request","pm-appointment","pm-cancel"]);
const scope=z.strictObject({workspaceId:id}),named=scope.extend({profileId:id}),write=scope.extend({intent:id});
const time=z.iso.datetime({offset:true}),amount=z.int().nonnegative(),currency=z.string().regex(/^[A-Z]{3}$/);
const txt=z.string().min(1),labels=z.array(txt).nullish();
const coverage=z.object({region_code:txt,service_code:txt,property_category:txt});
const profile=z.object({profile_id:id,profile_version_id:id,display_name:txt,bio:z.string(),years_experience:amount,
 languages:labels,specialisations:labels,region_codes:labels,emergency_coverage:z.boolean(),emergency_hours:z.string(),
 badges:z.array(z.object({kind:txt,source:txt,verified_at:time.nullish(),expires_at:time.nullish()})).nullish(),
 offers:z.array(coverage.extend({price_book_id:id,package_id:id,currency,interval:txt,model:txt,from_price_minor:amount.nullish(),capacity_available:z.boolean()})).nullish()});
const capacity=coverage.extend({units_available:amount});
const pricing=z.object({model:txt,currency,interval:txt,unit_amount_minor:amount.optional(),mode:txt.optional(),max_units_per_property:amount.optional(),
 tiers:z.array(z.object({from:amount,to:amount.nullish(),amount_minor:amount})).nullish(),
 bundle:z.object({amount_minor:amount,included_units:amount,overflow:txt,overflow_unit_minor:amount.optional()}).nullish(),
 percent:z.object({basis_points:amount,basis:txt,min_minor:amount.nullish(),cap_minor:amount.nullish()}).nullish()});
const book=z.object({price_book_id:id,price_book_version_id:id,region_code:txt,currency,
 version:z.object({id,number:z.int().positive(),state:z.literal("PUBLISHED"),rule:pricing,from_price_minor:amount.nullish(),effective_from:time,effective_to:time.nullish(),
 addons:z.array(z.object({name:txt,key:txt,rule:pricing})).nullish(),tax:z.object({code:txt,basis_points:amount,inclusive:z.boolean(),policy_ref:txt}).nullish()})})
 .refine(b=>b.version.id===b.price_book_version_id&&b.currency===b.version.rule.currency);
const service=z.object({package_id:id,package_version_id:id,name:txt,description:z.string(),service_code:txt,property_category:txt,
 inclusions:labels,exclusions:labels,terms:z.string(),price_books:z.array(book)});
const quote=z.object({id,profile_id:id,price_book_id:id,price_book_version_id:id,package_id:id,scope_digest:txt,
 scope:z.array(z.object({property_id:id,unit_ids:z.array(id).min(1),property_category:txt,region_code:txt})).min(1),unit_count:z.int().positive(),addons:labels,
 currency,interval:txt,formula:z.string(),estimated:z.boolean(),gross_minor:amount,tax_minor:amount,total_minor:amount,
 lines:z.array(z.object({kind:txt,description:z.string(),quantity:z.int(),amount_minor:z.int(),unit_amount_minor:z.int()})),
 billing_start:z.iso.date(),term_months:z.int().positive(),state:txt,expires_at:time});
const appointment=z.object({id,quote_id:id,profile_id:id,state:txt,reason:z.string().nullish(),version:z.int().positive(),expires_at:time,agreement_id:id.nullish(),
 quote:quote.optional()}).refine(a=>!a.quote||a.quote.id===a.quote_id&&a.quote.profile_id===a.profile_id);
const field=txt.max(80).optional();
const filters=z.strictObject({region_code:field,service_code:field,property_category:field,currency:currency.optional(),language:field,
 emergency:z.literal("true").optional(),capacity_available:z.literal("true").optional(),max_from_price_minor:z.string().regex(/^\d{1,15}$/).optional()})
 .refine(v=>!v.max_from_price_minor||!!v.currency);
const distinct=(a:string[])=>new Set(a).size===a.length;
const lock=z.strictObject({profile_id:id,price_book_id:id,expected_price_book_version_id:id,property_id:id,unit_ids:z.array(id).max(1000).refine(distinct),
 addons:z.array(txt).max(20).refine(distinct),billing_start:z.iso.date(),term_months:z.int().min(1).max(36)});
export type ManagerProfile=z.infer<typeof profile>;
export type ManagerService=z.infer<typeof service>;
export type ManagerCapacity=z.infer<typeof capacity>;
export type ManagerPrice=z.infer<typeof book>;
export type PriceRule=z.infer<typeof pricing>;
export type ManagerQuote=z.infer<typeof quote>;
export type ManagerAppointment=z.infer<typeof appointment>;
export type DirectoryFilters=z.infer<typeof filters>;

// A locked quote is created with nanoseconds and read back at PostgreSQL
// microsecond precision. Compare instants at that precision, including offset.
function quoteInstant(iso:string){
 const fraction=(iso.match(/\.(\d+)/)?.[1]??"").padEnd(6,"0");
 return [Date.parse(iso),fraction.slice(3,6)].join("/");
}
export async function directoryData(action:string,value:unknown,bearer:string){
 const directory="/api/v1/property-manager/directory",owner="/api/v1/owner/managers",quotes="/api/v1/owner/manager-quotes",appointments="/api/v1/owner/manager-appointments";
 const changed=()=>new GatewayError(409,"VERSION_CONFLICT");
 const readQuote=async(key:string)=>checked(quote.refine(q=>q.id===key),await gateway(quotes+"/"+key,"GET",undefined,bearer));
 const readAppointment=async(key:string)=>checked(appointment.refine(a=>a.id===key),await gateway(appointments+"/"+key,"GET",undefined,bearer));
 if(action==="pm-search"){
  const {published,search,cursor}=scope.extend({published:z.boolean(),search:filters,cursor:txt.max(2048).optional()}).parse(value);
  const params=new URLSearchParams({limit:"12"});
  for(const [key,v] of Object.entries(search))if(v)params.set(key,v);
  if(cursor)params.set("cursor",cursor);
  return checked(z.object({items:z.array(profile),next_cursor:txt.nullish()}),await gateway((published?directory:owner+"/search")+"?"+params,"GET",undefined,published?undefined:bearer));
 }
 if(action==="pm-profile"){
  const {profileId,published}=named.extend({published:z.boolean()}).parse(value);
  return checked(profile.refine(p=>p.profile_id===profileId),await gateway((published?directory:owner)+"/"+profileId,"GET",undefined,published?undefined:bearer));
 }
 if(action==="pm-capacity"||action==="pm-packages"){
  const {profileId}=named.parse(value);
  const url=directory+"/"+profileId;
  return action==="pm-capacity"?checked(z.object({items:z.array(capacity)}),await gateway(url+"/availability","GET")).items:
    checked(z.object({items:z.array(service)}),await gateway(url+"/packages","GET")).items;
 }
 if(action==="pm-lock"){
  const {input,intent}=write.extend({input:lock}).parse(value);
  return checked(quote.refine(q=>q.state==="LOCKED"&&q.profile_id===input.profile_id&&q.price_book_id===input.price_book_id&&q.price_book_version_id===input.expected_price_book_version_id&&
    q.scope.length===1&&q.scope[0].property_id===input.property_id&&q.billing_start===input.billing_start&&q.term_months===input.term_months&&
    (!input.unit_ids.length||q.scope[0].unit_ids.length===input.unit_ids.length&&input.unit_ids.every(u=>q.scope[0].unit_ids.includes(u)))&&
    input.addons.length===(q.addons?.length??0)&&input.addons.every(v=>q.addons?.includes(v))),
    await gateway(quotes,"POST",input,bearer,{idempotencyKey:intent}));
 }
 if(action==="pm-quote")return readQuote(scope.extend({reference:id}).parse(value).reference);
 if(action==="pm-appointment")return readAppointment(scope.extend({reference:id}).parse(value).reference);
 if(action==="pm-request"){
  const {intent,review}=write.extend({review:z.strictObject({id,scope_digest:txt,price_book_version_id:id,total_minor:amount,currency,profile_id:id,expires_at:time})}).parse(value);
  const current=await readQuote(review.id);
  if(current.state!=="LOCKED"||Date.parse(current.expires_at)<=Date.now()||Object.entries(review).some(([k,v])=>k==="expires_at"?quoteInstant(current.expires_at)!==quoteInstant(review.expires_at):current[k as keyof ManagerQuote]!==v))throw changed();
  return checked(appointment.refine(a=>a.state==="REQUESTED"&&a.quote_id===current.id&&a.profile_id===current.profile_id),
    await gateway(appointments,"POST",{quote_id:current.id},bearer,{idempotencyKey:intent}));
 }
 const {reference,version,reason,intent}=write.extend({reference:id,version:z.int().positive(),reason:z.string().trim().min(1).max(500)}).parse(value);
 const current=await readAppointment(reference);
 if(current.version!==version||!["REQUESTED","PENDING_AUTHORITY","PENDING_SIGNATURE"].includes(current.state))throw changed();
 return checked(appointment.refine(a=>a.id===reference&&a.quote_id===current.quote_id&&a.state==="CANCELLED"),
  await gateway(appointments+"/"+reference+"/cancel","POST",{reason},bearer,{idempotencyKey:intent}));
}
