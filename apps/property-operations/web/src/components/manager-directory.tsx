"use client";
import {useEffect,useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {ApiProblem,call} from "@/lib/browser-api";
import type {ManagerProfile,ManagerPrice,ManagerService,ManagerCapacity,ManagerQuote,ManagerAppointment,PriceRule,DirectoryFilters} from "@/lib/manager-directory";
import type {PersonalProperty} from "@/lib/portfolio-contracts";
import type {Unit} from "@/lib/property-data";
import {ManagerAgreementReview} from "./manager-agreements";
import {Button,Field,Problem} from "./ui";
import {ContactStepUp} from "./account-security";
import {words} from "./dashboard";
import {money} from "./listing-market";

const date=(v:string)=>new Date(v).toLocaleString("en-NG");
const options=(a:string[])=>a.map(v=><option key={v} value={v}>{words(v)}</option>);
function Rate({rule:r}:{rule:PriceRule}){
 const price=(n:number)=>money(r.currency,n);
 return <div><strong>{words(r.model)} · {words(r.interval)}</strong>
  {r.unit_amount_minor!=null&&<p>{price(r.unit_amount_minor)}{r.max_units_per_property?" · Up to "+r.max_units_per_property+" units":""}</p>}
  {r.mode&&<p>{words(r.mode)}</p>}
  {r.tiers?.map(t=><p key={t.from}>Units {t.from}–{t.to??"above"} · {price(t.amount_minor)}</p>)}
  {r.bundle&&<p>{price(r.bundle.amount_minor)} covers {r.bundle.included_units} units. {r.bundle.overflow==="REJECT"?"No additional units.":r.bundle.overflow_unit_minor!=null?price(r.bundle.overflow_unit_minor)+" per additional unit.":"Additional pricing unavailable."}</p>}
  {r.percent&&<p>{r.percent.basis_points/100}% of {words(r.percent.basis)}{r.percent.min_minor!=null?" · Minimum "+price(r.percent.min_minor):""}{r.percent.cap_minor!=null?" · Maximum "+price(r.percent.cap_minor):""}</p>}
 </div>;
}
function Price({book:b}:{book:ManagerPrice}){
 const v=b.version;
 return <div className="stack"><p>{b.region_code} · Version {v.number} · Effective {date(v.effective_from)}{v.effective_to?" to "+date(v.effective_to):""}</p>
  <Rate rule={v.rule}/>{v.tax&&<p>{v.tax.code} · {v.tax.basis_points/100}% {v.tax.inclusive?"included":"additional"} · {v.tax.policy_ref}</p>}
 </div>;
}
function Quote({q,manager,property}:{q:ManagerQuote;manager?:string;property?:PersonalProperty}){
 return <article className="stack">
  <h3 className="text-xl font-semibold">{q.estimated?"Estimated fee":"Quoted fee"} · {money(q.currency,q.total_minor)} · {words(q.interval)}</h3>
  {manager&&<strong>{manager}</strong>}
  <details><summary>Quote and price references</summary><p>Quote · {q.id}<br/>Manager · {q.profile_id}<br/>Price version · {q.price_book_version_id}</p></details>
  {q.scope.map(v=><details key={v.property_id}><summary>{property?.id===v.property_id?property.title:"Property · "+v.property_id} · {v.region_code} · {v.unit_ids.length} {v.unit_ids.length===1?"unit":"units"}</summary>
   <p>Property · {v.property_id}<br/>Units · {v.unit_ids.join(" · ")}</p></details>)}
  <p>From {q.billing_start} for {q.term_months} months · {words(q.state)} · Expires {date(q.expires_at)}</p>
  {q.lines.map((l,i)=><div className="split customer-row" key={i}><span>{l.description} · {l.quantity} × {money(q.currency,l.unit_amount_minor)}</span><strong>{money(q.currency,l.amount_minor)}</strong></div>)}
  <p>{q.formula}</p><p>Gross · {money(q.currency,q.gross_minor)}<br/>Tax · {money(q.currency,q.tax_minor)}<br/>Total · {money(q.currency,q.total_minor)}</p>
  {!!q.addons?.length&&<p>Extras · {q.addons.join(", ")}</p>}
 </article>;
}
type View="search"|"profile"|"prices"|"capacity"|"property"|"terms"|"quote"|"appointment"|"lookup";
type Choice={book:ManagerPrice;service:ManagerService};
export function ManagerDirectory({workspaceId,back}:{workspaceId:string;back:()=>void}){
 const [agreement,reviewTerms]=useState<string>(),[managerName,remember]=useState<{id:string;name:string}>();
 const [view,setView]=useState<View>("search"),[history,move]=useState<string[]>([]),[search,filter]=useState<DirectoryFilters>({});
 const [published,source]=useState(false),[profileId,select]=useState(""),[choice,choose]=useState<Choice>(),[property,pick]=useState<PersonalProperty>();
 const [q,quote]=useState<ManagerQuote>(),[a,appointment]=useState<ManagerAppointment>(),[subset,narrow]=useState(false);
 const [busy,work]=useState(false),[error,fail]=useState<unknown>(),[note,tell]=useState("");
 const attempt=useRef({key:"",id:""}),pending=useRef<AbortController|null>(null);
 useEffect(()=>()=>pending.current?.abort(),[]);
 const scope={workspaceId},cursor=history.at(-1),step=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 const query=useQuery({queryKey:["pm",workspaceId,view,profileId,search,published,cursor,property?.id,subset],retry:false,gcTime:0,refetchOnWindowFocus:false,
  enabled:["search","profile","prices","capacity","property"].includes(view)||view==="terms"&&subset,
  queryFn:async({signal})=>{
   switch(view){
    case "search":return {page:await call<{items:ManagerProfile[];next_cursor?:string}>("pm-search",{...scope,search,published,cursor},signal)};
    case "profile":return {profile:await call<ManagerProfile>("pm-profile",{...scope,profileId,published},signal)};
    case "prices":return {packages:await call<ManagerService[]>("pm-packages",{...scope,profileId},signal)};
    case "capacity":return {capacity:await call<ManagerCapacity[]>("pm-capacity",{...scope,profileId},signal)};
    case "property":return {properties:await call<{items:PersonalProperty[];next_cursor:string|null}>("owner-properties",{...scope,cursor},signal)};
    case "terms":return {units:await call<Unit[]>("unit-list",{...scope,propertyId:property!.id,archived:false},signal)};
    default:return {};
   }
  }});
 const data=query.isError?undefined:query.data,next=data?.page?.next_cursor??data?.properties?.next_cursor;
 function go(v:View){move([]);setView(v);fail(undefined);tell("");narrow(false);}
 async function send(action:string,payload:Record<string,unknown>,write=false){
  if(pending.current)return;
  const ctrl=new AbortController();pending.current=ctrl;work(true);fail(undefined);tell("");
  const key=JSON.stringify([action,payload]);if(write&&key!==attempt.current.key)attempt.current={key,id:v7()};
  try{
   const r=await call<ManagerQuote|ManagerAppointment>(action,{...scope,...payload,...(write?{intent:attempt.current.id}:{})},ctrl.signal);
   if(ctrl.signal.aborted)return;
   if(write)attempt.current={key:"",id:""};
   if("quote_id" in r){appointment(r);go("appointment");if(action==="pm-request")window.dispatchEvent(new CustomEvent("ownesto:manager-requested",{detail:workspaceId}));}else{quote(r);go("quote");}
  }catch(e){
   if(ctrl.signal.aborted)return;
   if(e instanceof ApiProblem&&[401,403,404,409].includes(e.status)&&e.code!=="STEP_UP_REQUIRED"){
    quote(undefined);appointment(undefined);choose(undefined);pick(undefined);go("lookup");
   }
   fail(e);
  }
  finally{pending.current=null;work(false);}
 }
 function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  const f=new FormData(e.currentTarget),v=(k:string)=>String(f.get(k)??"").trim();
  if(view==="search"){
   if(v("max_from_price_minor")&&!v("currency"))return tell("Choose a currency for the maximum starting price.");
   const fields=Object.fromEntries(Array.from(f.entries()).filter(([,v])=>String(v).trim()).map(([k,v])=>[k,["currency","region_code"].includes(k)?String(v).trim().toUpperCase():String(v).trim()]));
   source(f.has("published"));delete fields.published;filter(fields);move([]);tell("");
  }else if(view==="lookup")void send(v("type"),{reference:v("reference")});
  else if(view==="terms"&&property&&choice){
   const units=f.getAll("units").map(String);
   if(subset&&!units.length)return tell("Select at least one active unit or choose the whole property.");
   void send("pm-lock",{input:{property_id:property.id,profile_id:profileId,price_book_id:choice.book.price_book_id,
    expected_price_book_version_id:choice.book.price_book_version_id,unit_ids:units,addons:f.getAll("extra").map(String),billing_start:v("start"),term_months:Number(v("months"))}},true);
  }else if(view==="quote"&&q){
   const {id,scope_digest,price_book_version_id,total_minor,currency,profile_id,expires_at}=q;
   void send("pm-request",{review:{id,scope_digest,price_book_version_id,total_minor,currency,profile_id,expires_at}},true);
  }else if(view==="appointment"&&a)void send("pm-cancel",{reference:a.id,version:a.version,reason:v("reason")},true);
 }
 const profile=data?.profile;
 if(agreement!==undefined)return <ManagerAgreementReview workspaceId={workspaceId} initial={agreement} back={()=>{reviewTerms(undefined);go("search");}}/>;
 return <section className="panel stack">
  <div className="cluster">
   <Button variant="ghost" disabled={busy} onClick={back}>Back to assignments</Button>
   {view!=="search"&&<Button variant="secondary" disabled={busy} onClick={()=>go("search")}>Find a manager</Button>}
   <Button variant="secondary" disabled={busy} onClick={()=>go("lookup")}>Track quote or appointment</Button>
   {view==="search"&&<Button variant="secondary" onClick={()=>reviewTerms("")}>Management agreements</Button>}
   {["prices","capacity","property","terms"].includes(view)&&<Button disabled={busy} variant="ghost" onClick={()=>go("profile")}>Manager profile</Button>}
  </div>
  {view==="search"&&<>
   <h2>Find a property manager</h2>
   <form onSubmit={submit} className="stack">
    <div className="cluster">
     <Field label="Region code" name="region_code" placeholder="NG-LA" defaultValue={search.region_code} maxLength={6}/>
     <label className="field">Service<select name="service_code" defaultValue={search.service_code??""}><option value="">All services</option>{options(["LONG_LET_MANAGEMENT","SHORT_LET_MANAGEMENT","COMMERCIAL_MANAGEMENT","LAND_MANAGEMENT","HOSPITALITY_OPERATIONS","INSPECTION"])}</select></label>
     <label className="field">Property category<select name="property_category" defaultValue={search.property_category??""}><option value="">All properties</option>{options(["RESIDENTIAL","COMMERCIAL","LAND","HOSPITALITY","MIXED"])}</select></label>
    </div>
    <details><summary>Language, capacity and pricing</summary><div className="stack">
     <Field label="Language code" name="language" maxLength={80} defaultValue={search.language}/>
     <Field label="Currency code" name="currency" defaultValue={search.currency} placeholder="NGN" pattern="[A-Za-z]{3}"/>
     <Field label="Maximum starting price in minor units" name="max_from_price_minor" defaultValue={search.max_from_price_minor} inputMode="numeric" pattern="[0-9]{1,15}"/>
     <label className="check-label"><input type="checkbox" name="capacity_available" value="true" defaultChecked={!!search.capacity_available}/>Available capacity</label>
     <label className="check-label"><input type="checkbox" name="emergency" value="true" defaultChecked={!!search.emergency}/>Emergency coverage</label>
    </div></details>
    <label className="check-label"><input type="checkbox" name="published" defaultChecked={published}/>Use the public directory for search and profiles</label>
    <div><Button type="submit">Search managers</Button></div>
   </form>
   {data?.page&&!data.page.items.length&&<p>No published managers match these filters.</p>}
   {data?.page?.items.map(r=><article className="customer-row stack" key={r.profile_id}>
    <h3>{r.display_name}</h3><p>{r.years_experience} years’ experience · {r.region_codes?.join(", ")}</p>
    {r.offers?.map(o=><p key={o.price_book_id}>{words(o.service_code)} · {o.region_code} {o.from_price_minor!=null?" · From "+money(o.currency,o.from_price_minor):""} · {words(o.interval)}</p>)}
    <div><Button data-manager-step="pm-profile" variant="secondary" onClick={()=>{remember({id:r.profile_id,name:r.display_name});select(r.profile_id);go("profile");}}>View {r.display_name}</Button></div>
   </article>)}
  </>}
  {profile&&<>
   <h2>{profile.display_name}</h2><p>{profile.bio}</p>
   <p>{profile.years_experience} years’ experience · {profile.languages?.join(", ")}<br/>{profile.specialisations?.join(" · ")}<br/>{profile.region_codes?.join(", ")}</p>
   {profile.emergency_coverage&&<p>Emergency coverage · {profile.emergency_hours}</p>}
   {profile.badges?.map((b,i)=><div key={i}><strong>{words(b.kind)}</strong> · {b.source} {b.verified_at&&" · Checked "+date(b.verified_at)} {b.expires_at&&" · Expires "+date(b.expires_at)}</div>)}
   <div className="cluster"><Button data-manager-step="pm-prices" onClick={()=>go("prices")}>Packages and prices</Button><Button variant="secondary" onClick={()=>go("capacity")}>Check capacity</Button></div>
  </>}
  {data?.capacity&&<><h2>Remaining capacity</h2><p>Capacity can change until a reservation is confirmed.</p>
   {!data.capacity.length&&<p>No capacity information available.</p>}
   {data.capacity.map((c,i)=><div className="customer-row split" key={i}><p>{words(c.service_code)} · {words(c.property_category)} · {c.region_code}</p><strong>{c.units_available} units</strong></div>)}
   <Button onClick={()=>go("prices")}>Packages and prices</Button></>}
  {data?.packages&&<><h2>Published packages</h2>
   {!data.packages.length&&<p>No current price books.</p>}
   {data.packages.map(s=><article key={s.package_id} className="stack"><h3>{s.name} · {words(s.property_category)}</h3>
    <p>{s.description}</p>{!!s.inclusions?.length&&<p>Includes · {s.inclusions.join(", ")}</p>}
    {!!s.exclusions?.length&&<p>Excludes · {s.exclusions.join(", ")}</p>}<p>{s.terms}</p>
    {s.price_books.map(b=><div key={b.price_book_id} className="customer-row stack"><Price book={b}/>
     <Button data-manager-step="pm-package" onClick={()=>{choose({book:b,service:s});go("property");}}>Choose property for {s.name} · {b.region_code}</Button></div>)}
   </article>)}</>}
  {data?.properties&&<>
   <h2>Choose the property to be managed</h2>
   {!data.properties.items.length&&<p>No properties on this page.</p>}
   {data.properties.items.map(s=><div className="customer-row split" key={s.id}><p>{s.title} · {s.id}</p>
    <Button data-manager-step="pm-property" onClick={()=>{pick(s);go("terms");}}>Quote for {s.title}</Button></div>)}
  </>}
  {view==="terms"&&choice&&property&&<form className="stack" onSubmit={submit}>
   <h2>{choice.service.name} · {property.title}</h2><p>{property.id}</p><Price book={choice.book}/>
   <Field type="date" name="start" label="Billing start" required/><Field type="number" min={1} max={36} name="months" label="Term in months" defaultValue={12} required/>
   <label className="check-label"><input type="checkbox" checked={subset} onChange={e=>narrow(e.target.checked)}/>Select specific units</label>
   {!subset&&<p>Quote for the entire property, including all active manageable units.</p>}
   {subset&&data?.units?.filter(u=>u.status==="ACTIVE"&&["UNIT","ROOM","SHOP","OFFICE","WAREHOUSE"].includes(u.unit_type)).map(u=>
    <label className="check-label" key={u.id}><input type="checkbox" name="units" value={u.id}/>{u.label} · {u.id.slice(-8)}</label>)}
   {choice.book.version.addons?.map(x=><div key={x.key}><label className="check-label"><input type="checkbox" name="extra" value={x.key}/>{x.name}</label><Rate rule={x.rule}/></div>)}
   <p>Locking a quote does not appoint the manager or authorise payment.</p>
   <Button data-manager-step="pm-lock" type="submit" disabled={busy||step||subset&&!data?.units}>Lock quote</Button>
  </form>}
  {view==="lookup"&&<form onSubmit={submit} className="stack"><h2>Track a request</h2>
   <label className="field">Reference type<select name="type"><option value="pm-quote">Quote</option><option value="pm-appointment">Appointment</option></select></label>
   <Field required label="Reference" name="reference" maxLength={36}/><Button disabled={busy} type="submit">Find request</Button>
  </form>}
  {view==="quote"&&q&&<>
   <Quote q={q} property={property} manager={managerName?.id===q.profile_id?managerName.name:undefined}/><Button variant="secondary" disabled={busy} onClick={()=>send("pm-quote",{reference:q.id})}>Refresh quote</Button>
   {q.state==="LOCKED"&&<form key={JSON.stringify(q)} className="stack" onSubmit={submit}>
    <label className="check-label"><input type="checkbox" required/>I agree to the quoted terms for the property and units shown. This requests an appointment and holds capacity.</label>
    <Button data-manager-step="pm-request" disabled={busy||step} type="submit">Request appointment</Button>
   </form>}
  </>}
  {view==="appointment"&&a&&<>
   <h2>Appointment · {words(a.state)}</h2><p>Reference · {a.id}<br/>Manager · {a.profile_id}<br/>Quote · {a.quote_id}<br/>Expires {date(a.expires_at)}</p>
   {a.agreement_id&&<><p>Agreement · {a.agreement_id}</p><Button disabled={busy} onClick={()=>reviewTerms(a.agreement_id!)}>Review agreement</Button></>}{a.reason&&<p>{a.reason}</p>}
   {a.quote&&<details><summary>Quoted services</summary><Quote q={a.quote}/></details>}
   <Button variant="secondary" disabled={busy} onClick={()=>send("pm-appointment",{reference:a.id})}>Refresh appointment</Button>
   {["REQUESTED","PENDING_AUTHORITY","PENDING_SIGNATURE"].includes(a.state)&&<details><summary>Cancel appointment</summary>
    <form className="stack" onSubmit={submit}><Field label="Reason for cancellation" name="reason" maxLength={500} required/>
    <label className="check-label"><input required type="checkbox"/>Release this capacity and end any pending agreement</label>
    <Button type="submit" disabled={busy||step}>Confirm cancellation</Button></form></details>}
  </>}
  {(!!history.length||next)&&<div className="cluster">{!!history.length&&<Button variant="secondary" onClick={()=>move(history.slice(0,-1))}>Previous page</Button>}
   {next&&<Button variant="secondary" onClick={()=>move([...history,next])}>Next page</Button>}</div>}
  {(busy||query.isFetching)&&<p role="status">Checking manager records…</p>}
  {query.isError&&<><Problem value={query.error}/><Button onClick={()=>query.refetch()}>Retry</Button></>}
  {step?<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
    work(true);try{await call("step-up",{method,code,challenge_id});fail(undefined);tell("Security confirmed. Check the details before submitting again.");}
    catch(e){tell(e instanceof ApiProblem?e.hint:"Confirmation unavailable. Try again.");}finally{work(false);}
   }}/>:<Problem value={error}/>}
  {note&&<p role="status">{note}</p>}
 </section>;
}
