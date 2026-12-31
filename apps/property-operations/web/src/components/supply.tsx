"use client";
import {useEffect,useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {PackageSearch,PackageCheck,Truck,Store,Drill,HardHat} from "lucide-react";
import {call,ApiProblem} from "@/lib/browser-api";
import type {Workspace} from "@/lib/contracts";
import type {SupplySites,SupplySite,SupplyOrder,SupplyEntry,SupplyPage,SupplyPayment} from "@/lib/supply-data";
import {Button,Field,Problem} from "./ui";
import {ContactStepUp} from "./account-security";
import {useSupplyTime} from "./use-supply-time";
import {ExpenseReview} from "./supplier-expense";
import {Tenders} from "./tenders";
import {SupplierVisit} from "./supplier-visit";
import {words} from "./dashboard";

const label=(p:SupplySite)=>p.name||"Property · "+p.source_property_id.slice(-8);
const money=(n:number)=>"NGN "+Math.floor(n/100).toLocaleString("en-NG")+"."+String(n%100).padStart(2,"0");
const when=(t:string)=>new Date(t).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});
const reference=(name:string,label:string,required=true)=><Field name={name} label={label} required={required} autoComplete="off" pattern="[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}"/>;
const amount=(name:string,label:string,required=true)=><Field name={name} label={label+" (NGN)"} inputMode="decimal" pattern="[0-9]{1,14}([.][0-9]{1,2})?" required={required}/>;
const symbols={products:PackageCheck,services:HardHat,equipment:Drill,vendors:Store,wholesale:Truck};
const categories={products:"Materials",services:"Artisan services",equipment:"Equipment hire",vendors:"Vendors",wholesale:"Wholesale"};
const filters={orders:"All orders",rentals:"Rentals","service-bookings":"Service bookings",returns:"Returns",warranties:"Warranties"};
const names={SUPPLY_PURCHASE:"Material purchase",SUPPLY_RENTAL:"Equipment hire",SUPPLY_SERVICE:"Artisan request",SUPPLY_RETURN:"Return or warranty"};
const actions={GRANT:"Share order status",REVOKE:"Revoke status access",AUTHORIZE:"Authorise order",ACCEPT_QUOTE:"Accept quote",ACCEPT:"Accept delivery or remedy",DISPUTE:"Dispute",CANCEL:"Cancel reservation",CONFIRM_RENTAL:"Confirm rental",RETURN_RENTAL:"Record equipment return",SYNC:"Send and reconcile"};
type Creation={action:keyof typeof names;entry?:SupplyEntry;claim?:string};
type Choice={key:keyof typeof actions;digest:string};
export function Supply({workspace:w}:{workspace:Workspace}){
 const [pages,move]=useState<string[]>([]),[place,select]=useState<SupplySite>();
 const after=pages.at(-1),workspaceId=w.id;
 const list=useQuery({queryKey:["supply-sites",workspaceId,after],enabled:!place,gcTime:0,
   queryFn:({signal})=>call<SupplySites>("supply-sites",{workspaceId,after},signal)});
 if(place)return <Desk key={place.source_property_id} p={place} w={w} back={()=>select(undefined)}/>;
 return <section className="panel stack customer">
  <div className="split"><div><p className="caption muted">{w.name}</p><h2>Orders and suppliers</h2></div>
    <Button variant="secondary" disabled={list.isFetching} onClick={()=>list.refetch()}>Refresh properties</Button></div>
  <p>Find materials, request an artisan or hire equipment for a property. Review quotes and track deliveries here.</p>
  {list.isError?<Problem value={list.error}/>:!list.data?<p role="status">Finding properties…</p>:<>
   {!list.data.items.length&&<p>No properties with supplier access on this page.</p>}
   {list.data.items.map(p=><div key={p.source_property_id} className="split customer-row">
     <div><h3><PackageSearch size={18} aria-hidden/> {label(p)}</h3><p className="caption muted">{p.source_property_id}</p></div>
     <Button variant="secondary" aria-label={"Supplies for "+label(p)} onClick={()=>select(p)}>View supplies</Button>
   </div>)}
   <div className="cluster">
    {after&&<Button variant="ghost" onClick={()=>move(pages.slice(0,-1))}>Previous properties</Button>}
    {list.data.next_cursor&&<Button variant="secondary" onClick={()=>move([...pages,list.data.next_cursor!])}>More properties</Button>}
   </div>
  </>}
 </section>;
}
function decisions(o:SupplyOrder,now:number):Choice[]{
 const list:Choice[]=[],p=o.provider,q=p?.quote,d=p?.deliveries?.[0],invoice=p?.invoice,pay=o.payment;
 const offer=(key:Choice["key"],digest=o.digest)=>list.push({key,digest});
 if(!o.direct&&o.action!=="SUPPLY_RETURN"){
  if(o.handover)list.push({key:"REVOKE",digest:o.digest});
  if(!o.handover||Date.parse(o.handover.expires_at)<=now)list.push({key:"GRANT",digest:o.digest});
 }
 if(o.pending)return list;
 if(o.direct&&o.state==="PENDING"&&Date.parse(o.terms.deadline)>now)offer("AUTHORIZE");
 if(!p)return list;
 if(p.state==="QUOTED"&&q&&q.total_minor>0&&q.total_minor<=o.terms.amount_minor&&Date.parse(q.valid_until)>now&&Date.parse(o.terms.deadline)>now)offer("ACCEPT_QUOTE",q.digest);
 const remedy=["CLAIM_OFFERED","CLAIM_DECLINED"].includes(p.state)?p.claim_history?.at(-1)?.digest:undefined;
 const delivery=p.state==="DISPATCHED"&&d&&!d.decision?d.digest:remedy;
 if(delivery){offer("ACCEPT",delivery);offer("DISPUTE",delivery);}
 if(!d&&(p.state==="RESERVED"||o.action==="SUPPLY_RENTAL"&&p.state==="HELD"&&!invoice))offer("CANCEL");
 if(invoice?.rental){
  if(["OUT","OVERDUE","BREAKDOWN"].includes(p.state))offer("RETURN_RENTAL",invoice.digest);
  if(p.state==="PAYMENT_PENDING"&&o.payment_approval_id&&o.payment_digest===invoice.digest&&Date.parse(o.terms.starts_at!)>now&&
   pay?.funding_confirmed&&pay.amount_minor===o.terms.amount_minor&&pay.state==="VERIFIED_SUCCESS"&&!pay.review_required&&!pay.refunded_minor&&!pay.reversed_minor&&
   pay.allocation?.released_minor===0&&pay.allocation.seller_minor===invoice.rental.rent_minor-invoice.fee_minor)offer("CONFIRM_RENTAL",invoice.digest);
 }
 return list;
}
function Desk({p,w,back}:{p:SupplySite;w:Workspace;back:()=>void}){
 const now=useSupplyTime();
 const business=w.kind==="BUSINESS",scope={workspaceId:w.id,sourceId:p.source_property_id};
 const [tenders,quotes]=useState(false);
 const [visit,booking]=useState(false);
 const [orders,ledger]=useState(p.read),[kind,category]=useState("products"),[filter,narrow]=useState("orders"),[search,find]=useState({q:"",region:""});
 const [history,move]=useState<string[]>([]),[o,show]=useState<SupplyOrder>(),[pay,status]=useState<SupplyPayment>();
 const [draft,prepare]=useState<Creation>(),[choice,choose]=useState<Choice>(),[error,fail]=useState<unknown>(),[note,tell]=useState("");
 const [busy,work]=useState(false),pending=useRef<AbortController|null>(null),intent=useRef({key:"",id:""});
 const cursor=history.at(-1),step=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 useEffect(()=>()=>pending.current?.abort(),[]);
 const list=useQuery({queryKey:["supplier",scope,orders,filter,kind,search,cursor],enabled:!o&&!draft&&!tenders,gcTime:0,retry:false,
  queryFn:({signal})=>orders?call<SupplyPage<SupplyOrder|SupplyEntry>>("supply-ledger",{...scope,filter,cursor},signal):
   call<SupplyPage<SupplyOrder|SupplyEntry>>("supply-catalogue",{...scope,kind,cursor,...search},signal)});
 function clear(){fail(undefined);tell("");choose(undefined);prepare(undefined);status(undefined);}
 function reset(){clear();show(undefined);move([]);}
 async function run(action:string,body:object,write=false){
  if(pending.current)return;
  const ctrl=new AbortController();pending.current=ctrl;
  const key=JSON.stringify([action,body]);
  if(write&&key!==intent.current.key)intent.current={key,id:v7()};
  work(true);fail(undefined);tell("");
  try{
   const data=await call<SupplyOrder|SupplyPayment>("supply-"+action,{...scope,...body,intent:write?intent.current.id:undefined},ctrl.signal);
   if(ctrl.signal.aborted)return;
   clear();
   if("intent_id" in data)status(data);else show(data);
   if(write)intent.current={key:"",id:""};
  }catch(e){if(!ctrl.signal.aborted){fail(e);if(e instanceof ApiProblem&&e.code!=="STEP_UP_REQUIRED"&&["PERMISSION_DENIED","MEMBERSHIP_REVOKED"].includes(e.code)){show(undefined);prepare(undefined);choose(undefined);status(undefined);}}}
  finally{pending.current=null;work(false);}
 }
 function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();if(busy||step)return;
  const f=new FormData(e.currentTarget),v=(k:string)=>String(f.get(k)||"").trim(),minor=(k:string)=>{const [a,b=""]=v(k).split(".");return Number(a+b.padEnd(2,"0"));};
  if(choice&&o){
   const current={reference:o.id,version:o.version};
   if(choice.key==="GRANT"||choice.key==="REVOKE"){
    const deadline=Date.parse(v("expires"));
    if(choice.key==="GRANT"&&!(deadline>Date.now()&&deadline<=Date.now()+90*86400000))return tell("Choose a future expiry within 90 days.");
    return run("handover",{...current,digest:o.digest,action:choice.key,target:choice.key==="REVOKE"?o.handover:
      {manager_id:v("manager"),assignment_id:v("assignment"),permission_version:Number(v("permission")),expires_at:new Date(deadline).toISOString()}},true);
   }
   if(choice.key==="SYNC")return run("reconcile",current,true);
   return run("review",{...current,digest:choice.digest,action:choice.key,reason:v("reason")||undefined,approval_id:v("approval")||undefined,usage_minutes:Number(v("usage"))||undefined},true);
  }
  if(!draft)return;
  const {action,entry:r,claim}=draft;
  const expiry=Date.parse(v("deadline")),start=Date.parse(v("start")),total=minor("amount"),tax=minor("tax"),deposit=r?.terms?.deposit_minor??minor("deposit");
  if(!(expiry>Date.now()&&expiry<=Date.now()+30*86400000))return tell("Choose a deadline within the next 30 days.");
  if(r?.terms&&Date.parse(r.inspected_until??"")<=start)return tell("The current inspection expires before the hire starts.");
  if(action==="SUPPLY_RENTAL"&&!(start>expiry&&start<Date.now()+365*86400000))return tell("Hire must start after the deadline and within a year.");
  if(!claim&&(!Number.isSafeInteger(total)||total>9000000000000000||total<=tax+deposit))return tell("Enter a total greater than the deposit and tax.");
  if(v("quantity")&&!/[1-9]/.test(v("quantity")))return tell("Choose a positive quantity.");
  const terms={listing_id:r?.id||r?.listing_id||(claim?o?.terms.listing_id:v("listing")),listing_version:r?.version||r?.listing_version||(claim?o?.provider?.version:Number(v("revision"))),
   currency:"NGN",deadline:new Date(expiry).toISOString(),amount_minor:total,unit_id:claim?o?.terms.unit_id:v("unitId")||undefined,
   ...(action==="SUPPLY_SERVICE"?{scope:v("scope"),property_type:v("type"),region:v("region")}:
   action==="SUPPLY_RENTAL"?{duration_units:Number(v("duration")),starts_at:new Date(start).toISOString(),rental_deposit_minor:deposit,rental_tax_minor:tax}:
   claim?{original_command_id:o?.id,delivery_digest:claim,claim_kind:v("claim"),scope:v("scope")}:
   {quantity:v("quantity"),unit:r?.unit,variant_id:r?.variant_id||v("variant"),goods_tax_minor:tax,wholesale_price_book_id:r?.wholesale_price_book_id})};
  return run("create",{action,terms,budget_id:v("budget")||undefined,budget_line_no:Number(v("line"))||undefined},true);
 }
 const r=draft?.entry,t=o?.terms,s=o?.provider,q=s?.quote,i=s?.invoice,payment=pay||o?.payment;
 if(tenders)return <Tenders workspaceId={w.id} p={p} company={business} location={w.name+" · "+label(p)} back={()=>quotes(false)} open={order=>{quotes(false);show(order);ledger(true);}}/>;
 if(visit&&o&&s?.booking_id)return <SupplierVisit order={o} context={{...scope,reference:o.id,booking:s.booking_id}} canApprove={p.work} back={()=>{booking(false);run("order",{reference:o.id});}}/>;
 const canCreate=p.read&&p.create;
 const SymbolIcon=symbols[kind as keyof typeof symbols];
 const newOrder=(action:Creation["action"],entry?:SupplyEntry,claim?:string)=>{clear();prepare({action,entry,claim});};
 return <section className="panel stack customer">
 <div className="split"><div><p className="caption muted">{w.name} · Orders and suppliers</p><h2>{label(p)}</h2></div>
 <Button disabled={busy} variant="ghost" onClick={()=>{if(choice||draft)clear();else if(o){clear();show(undefined);}else back();}}>{choice||draft?"Back without submitting":o?"Back to supplies":"Other properties"}</Button></div>
 {busy&&<p role="status">Checking supplier records…</p>}<Problem value={error}/>{note&&<p role="status">{note}</p>}
 {!o&&!draft&&<>
 <div className="cluster">
 {p.read&&<Button variant={orders?"primary":"secondary"} onClick={()=>{reset();ledger(true);}}>Order history</Button>}
 <Button variant={!orders?"primary":"secondary"} onClick={()=>{reset();ledger(false);}}>Find suppliers</Button>
 {p.read&&<Button variant="secondary" disabled={busy} onClick={()=>{reset();quotes(true);}}>Requests for quotes</Button>}
 {canCreate&&<Button variant="secondary" onClick={()=>newOrder("SUPPLY_SERVICE")}>Request by service reference</Button>}
 </div>
 {orders?<>{business&&<label className="field">Order type<select value={filter} onChange={e=>{reset();narrow(e.target.value);}}>{Object.entries(filters).map(([k,v])=><option key={k} value={k}>{v}</option>)}</select></label>}
 <details><summary>Open an order by reference</summary><form className="stack" onSubmit={e=>{e.preventDefault();run("order",{reference:new FormData(e.currentTarget).get("reference")});}}>{reference("reference","Order reference")}<Button disabled={busy} type="submit">Open order</Button></form></details></>:
 <form className="stack" onSubmit={e=>{e.preventDefault();const f=new FormData(e.currentTarget);reset();find({q:String(f.get("query")).trim(),region:String(f.get("region")).trim()});}}>
 <label className="field">Catalogue<select value={kind} onChange={e=>{reset();category(e.target.value);}}>{Object.entries(categories).filter(([k])=>business||k!=="wholesale").map(([k,v])=><option key={k} value={k}>{v}</option>)}</select></label>
 <div className="supply-search"><Field label="Search listings" name="query" type="search" defaultValue={search.q} maxLength={100}/><Field label="Region" name="region" defaultValue={search.region} maxLength={50}/><Button type="submit">Search catalogue</Button></div></form>}
 <div className="split"><h3>{orders?filters[filter as keyof typeof filters]:categories[kind as keyof typeof categories]}</h3><Button variant="ghost" disabled={list.isFetching} onClick={()=>list.refetch()}>Refresh results</Button></div>
 {list.isError?<Problem value={list.error}/>:!list.data?<p role="status">Finding matches…</p>:<>
 {!list.data.items.length&&<p>{orders?"No orders on this page.":"No published listings match. Try another region or category."}</p>}
 {list.data.items.map(a=>"action" in a?<div className="customer-row split" key={a.id}><div>
 <h3>{names[a.action]} · {words(a.state)}</h3><p>{a.terms.scope||(a.terms.quantity?a.terms.quantity+" "+a.terms.unit:"Equipment hire")}{a.terms.starts_at&&" · "+when(a.terms.starts_at)}</p><p>{money(a.terms.amount_minor)} · {a.id}</p></div>
 <Button disabled={busy} variant="secondary" onClick={()=>run("order",{reference:a.id})}>Review order</Button></div>:
 <article className="customer-row supply-entry" key={a.id||a.wholesale_price_book_id||a.product_id}>
 <span className="supply-icon"><SymbolIcon aria-hidden size={23}/></span><div className="supply-product"><h3>{a.title||a.name}</h3><p>{a.region||a.service_areas?.join(" · ")} · {a.description||a.scope||a.terms?.collection_terms||a.minimum_quantity&&"Minimum "+a.minimum_quantity+" "+a.unit||"Listed product"}</p>
 {a.vendor_ref&&<p>Supplier reference · {a.vendor_ref}</p>}
 {a.variants?.map(v=><p key={v.id}>{v.label} · {money(v.price_minor)} / {a.unit} · {v.in_stock?"In stock":"Unavailable"}</p>)}
 {a.tiers?.map((t,index)=><p key={index}>{t.through_qty?"Up to "+t.through_qty:"Above previous tier"} · {money(t.unit_price_minor)} / {a.unit}</p>)}
 {a.terms&&<p>{money(a.terms.rate_minor)} / {a.terms.rate_unit} · Deposit {money(a.terms.deposit_minor)} · Inspected until {when(a.inspected_until!)}</p>}
 {a.price_model&&<p>{words(a.price_model)} {a.rate_minor?money(a.rate_minor):""} · {a.booking_conditions}</p>}
 {[a.delivery_terms,a.return_terms,a.warranty_terms,a.exclusions,a.materials].map((v,n)=>v?<p key={n}>{v}</p>:null)}
 </div>{canCreate&&kind!=="vendors"&&(kind!=="products"||a.listing_modes?.includes("READY_STOCK")&&a.variants?.some(v=>v.in_stock))&&
 <Button variant="secondary" onClick={()=>newOrder(kind==="services"?"SUPPLY_SERVICE":kind==="equipment"?"SUPPLY_RENTAL":"SUPPLY_PURCHASE",a)}>Prepare request</Button>}
 </article>)}
 <div className="cluster">{cursor&&<Button variant="secondary" onClick={()=>move(history.slice(0,-1))}>Previous results</Button>}{list.data.next&&<Button variant="secondary" onClick={()=>move([...history,list.data.next!])}>More results</Button>}</div>
 </>}</>}
 {o&&t&&!draft&&<>
 <div className="split"><div><h3>{names[o.action]} · {words(o.state)}</h3><p>{o.direct?"Direct order":"Manager order"} · {o.id}</p></div>
 <Button variant="secondary" disabled={busy} onClick={()=>run("order",{reference:o.id})}>Refresh order</Button></div>
 <div className="customer-row stack"><div className="supply-amount"><p className="caption muted">Requested amount</p><strong>{money(t.amount_minor)}</strong></div>
 <p>Listing {t.listing_id} · Revision {t.listing_version}</p>
 {o.budget_id&&<p>Budget · {o.budget_id}</p>}
 {t.unit_id&&<p>Unit · {t.unit_id}</p>}
 {t.scope&&<p>{t.property_type} {t.region} · {t.scope}</p>}
 {t.variant_id&&<p>{t.quantity} {t.unit} · Variant {t.variant_id} · Tax {money(t.goods_tax_minor??0)}</p>}
 {t.wholesale_price_book_id&&<p>Wholesale book · {t.wholesale_price_book_id}</p>}
 {t.starts_at&&<p>From {when(t.starts_at)} · {t.duration_units} hire units · Deposit {money(t.rental_deposit_minor??0)} · Tax {money(t.rental_tax_minor??0)}</p>}
 {business&&p.approve&&p.request&&!choice&&!draft&&decisions(o,now).map(d=>d.key==="AUTHORIZE"||d.key==="ACCEPT_QUOTE"?
 <ExpenseReview key={o.id+o.version+d.digest} {...scope} exposure={{reference:o.id,digest:d.digest,version:o.version,decision:d.key}}
 amount={d.key==="ACCEPT_QUOTE"?q!.total_minor:t.amount_minor}/>:null)}
 {t.rfq&&<p>Quote request {t.rfq.request_id} · Bid {t.rfq.bid_id} · Revision {t.rfq.bid_version}</p>}
 {t.claim_kind&&<p>{words(t.claim_kind)} · Original order {t.original_command_id}</p>}
 <p>Deadline · {when(t.deadline)}</p><p>{o.observed_at?"Last checked with supplier · "+when(o.observed_at):s?"Supplier receipt available. Check time unavailable.":"No supplier receipt yet."}</p>
 {o.handover&&<div><h3>Replacement manager · {Date.parse(o.handover.expires_at)>now?"Status shared":"Expired"}</h3>
 <p>Manager · {o.handover.manager_id}</p><p>Assignment · {o.handover.assignment_id}</p>
 <p>Permission revision {o.handover.permission_version} · Ends {when(o.handover.expires_at)}</p></div>}
 {o.pending&&<p>Waiting to send · {words(o.pending.action)}</p>}
 </div>
 {q&&<article className="stack customer-row"><h3>Artisan quote · {money(q.total_minor)}</h3><p>{q.assessment} · {q.scope}</p>
 <p>Starts {when(q.starts_at)} · {q.duration_minutes} minutes</p>{q.lines.map((l,n)=><p key={n}>{l.description} · {l.quantity} {l.unit} × {money(l.unit_minor)}</p>)}
 <p>Exclusions · {q.exclusions}</p><p>Warranty · {q.warranty_terms}</p><p>Offer ends {when(q.valid_until)}</p></article>}
 {s?.remaining&&<p>Remaining · {s.remaining} {t.unit}</p>}
 {s?.deliveries?.map(d=><div key={d.id} className="customer-row"><h3><Truck aria-hidden size={20}/>{d.reference} · {d.quantity} {t.unit}</h3>
 <p>{when(d.dispatched_at)} · {d.decision?words(d.decision):"Awaiting decision"} {d.reason}</p>
 {canCreate&&o.action==="SUPPLY_PURCHASE"&&o.state==="ACCEPTED"&&s.deliveries?.[0]===d&&d.decision==="ACCEPT"&&<Button variant="secondary" onClick={()=>newOrder("SUPPLY_RETURN",undefined,d.digest)}>Request return or warranty</Button>}</div>)}
 {s?.claim_history?.map(c=><p key={c.digest}>{when(c.at)} · {words(c.action)} · {words(c.state)} {c.reference} {c.reason}</p>)}
 {i&&<div className="customer-row"><h3>Invoice · {money(i.amount_minor)}</h3><p>Included tax {money(i.tax_minor)} · Supplier fee {money(i.fee_minor)} · Expires {when(i.expires_at)}</p>
 {!o.payment&&<p>The supplier invoice does not identify a beneficiary for payment review. Checkout is unavailable here.</p>}</div>}
 {payment&&<div className="stack customer-row"><h3>Payment · {words(payment.state)}</h3><p>{payment.intent_id} · {money(payment.amount_minor)}</p>
 <p>{payment.funding_confirmed?"Funding confirmed":"Funding unconfirmed"} · Settlement {words(payment.settlement_state)} {payment.review_required&&" · Review required"}</p>
 <p>Refunded {money(payment.refunded_minor)} · Reversed {money(payment.reversed_minor)}</p>
 {payment.allocation&&<p>Allocated to seller {money(payment.allocation.seller_minor)} · Released {money(payment.allocation.released_minor)}</p>}
 <Button disabled={busy} variant="secondary" onClick={()=>run("payment",{reference:o.id})}>Check payment status</Button></div>}
 {!choice&&<div className="cluster">
 {p.write&&o.action==="SUPPLY_SERVICE"&&o.state==="ACCEPTED"&&!o.pending&&s?.booking_id&&<Button disabled={busy} onClick={()=>booking(true)}>Manage visit</Button>}
 {p.approve&&decisions(o,now).map(d=><Button disabled={busy} key={d.key} variant="secondary" onClick={()=>{clear();choose(d);}}>{actions[d.key]}</Button>)}
 {p.write&&o.state!=="PENDING"&&(o.direct||s)&&<Button disabled={busy} onClick={()=>{clear();choose({key:"SYNC",digest:o.digest});}}>Send and reconcile</Button>}</div>}
 </>}
 {(draft||choice)&&<form className="stack" onSubmit={submit} onChange={e=>{if(e.target instanceof HTMLInputElement&&e.target.type==="checkbox")return;const consent=e.currentTarget.querySelector<HTMLInputElement>('input[type="checkbox"]');if(consent)consent.checked=false;}}>
 {draft&&<>
 <h3>{names[draft.action]} · {r?.title||r?.name||draft.claim&&"Delivery claim"||"Existing listing"}</h3>
 {!r&&!draft.claim&&<>{reference("listing","Service listing reference")}<Field label="Listing revision" name="revision" type="number" min={1} required/></>}
 {draft.action==="SUPPLY_SERVICE"&&<>
 {r?<><label className="field">Property type<select required name="type">{r.property_type?.map(v=><option key={v}>{v}</option>)}</select></label>
 <label className="field">Service region<select required name="region">{r.service_areas?.map(v=><option key={v}>{v}</option>)}</select></label></>:
 <><Field label="Property type" name="type" required minLength={2} maxLength={50}/><Field label="Service region" name="region" required minLength={2} maxLength={32}/></>}
 <Field label="Work requested" name="scope" minLength={5} maxLength={500} required/></>}
 {draft.action==="SUPPLY_PURCHASE"&&<>
 {!r?.variant_id&&<label className="field">Stock option<select required name="variant">{r?.variants?.filter(v=>v.in_stock).map(v=><option key={v.id} value={v.id}>{v.label} · {money(v.price_minor)}</option>)}</select></label>}
 <Field name="quantity" label={"Quantity in "+r?.unit} inputMode="decimal" pattern="(0|[1-9][0-9]{0,17})([.][0-9]{1,6})?" required/>{amount("tax","Tax included")}</>}
 {draft.action==="SUPPLY_RENTAL"&&<>
 <p>{money(r!.terms!.rate_minor)} per {r!.terms!.rate_unit} · Deposit {money(r!.terms!.deposit_minor)}</p>
 <Field label="Hire starts (local time)" name="start" type="datetime-local" required/>
 <Field label={"Duration in "+r?.terms?.rate_unit} name="duration" type="number" min={r?.terms?.minimum_units} max={r?.terms?.maximum_units} required/>
 {amount("tax","Tax included")}</>}
 {draft.claim?<><label className="field">Remedy<select name="claim"><option value="RETURN">Return</option><option value="WARRANTY">Warranty</option></select></label>
 <Field label="Issue with this delivery" name="scope" required minLength={5} maxLength={500}/></>:amount("amount",draft.action==="SUPPLY_SERVICE"?"Maximum spend":"Total including tax and any deposit")}
 {!draft.claim&&reference("unitId","Property unit reference (optional)",false)}
 <Field name="deadline" label="Request deadline (local time)" type="datetime-local" required/>
 {business&&<>{reference("budget","Active budget reference")}<Field name="line" label="Budget line" type="number" min={1} required/></>}
 <p>Proposals require separate approval and submission. No payment or site access is included.</p>
 </>}
 {choice&&<>
 <h3>{actions[choice.key]}</h3>
 {choice.key==="GRANT"?<>
 <p>Only share order status with an active replacement manager after the old appointment has ended. Prices, private evidence and approval rights stay private.</p>
 {reference("manager","Replacement manager reference")}{reference("assignment","New assignment reference")}
 <Field label="Permission revision" type="number" min={1} required name="permission"/>
 <Field label="Share until (local time)" type="datetime-local" required name="expires"/>
 </>:choice.key==="REVOKE"?<p>Remove access to this order for the replacement assignment shown above.</p>:choice.key==="SYNC"?<p>This sends the authorised request or pending decision to the supplier. It can reserve stock or equipment and request allocation of an already funded payment.</p>:<p>Check this revision before confirming. The supplier receives your decision when you send and reconcile.</p>}
 {business&&["AUTHORIZE","ACCEPT_QUOTE"].includes(choice.key)&&reference("approval","Commercial expense approval")}
 {["RETURN_RENTAL","CANCEL","DISPUTE"].includes(choice.key)&&<Field label="Decision reason" name="reason" minLength={5} maxLength={500} required/>}
 {choice.key==="RETURN_RENTAL"&&<Field name="usage" label="Usage in minutes" type="number" min={0} required/>}
 </>}
 <label><input type="checkbox" required/> I have checked the property and supplier terms.</label>
 <Button disabled={busy||step} type="submit">{draft?"Submit proposal":"Confirm "+actions[choice!.key].toLowerCase()}</Button>
 </form>}
 {step&&<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
    work(true);try{await call("step-up",{method,code,challenge_id});fail(undefined);tell("Security confirmed. Check the details before submitting again.");}
    catch(e){tell(e instanceof ApiProblem?e.hint:"Confirmation unavailable. Try again.");}finally{work(false);}
 }}/>}
 </section>;
}
