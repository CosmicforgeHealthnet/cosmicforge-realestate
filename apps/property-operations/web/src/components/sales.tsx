"use client";
import {useEffect,useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {call} from "@/lib/browser-api";
import type {Sale,SaleCheck} from "@/lib/sale-data";
import type {PersonalProperty} from "@/lib/portfolio-contracts";
import {words} from "./dashboard";
import {SaleFiles} from "./sale-files";
import {money} from "./listing-market";
import {Button,Field,Problem} from "./ui";

const stages=["INQUIRY","OFFERING","OFFER_ACCEPTED","DUE_DILIGENCE","CONTRACTING","CONDITIONS_PENDING","CLOSING","COMPLETED","DISPUTED","FAILED","CANCELLED"];
const checks=["LEGAL","SURVEY","VALUATION","INSPECTION","TITLE_SEARCH","CHARTING","ENCUMBRANCE","PLANNING","OTHER"];
const results=["OPEN","IN_PROGRESS","ISSUE_FOUND","RESOLVED","WAIVED"];
const choices=(list:string[])=>list.map(v=><option key={v} value={v}>{words(v)}</option>);
const dated=(s:string)=>new Date(s).toLocaleDateString("en-NG",{dateStyle:"medium"});
const price=(s:Sale)=>s.agreed_price_minor?"Agreed · "+money(s.currency,s.agreed_price_minor):s.asking_price_minor?"Asking · "+money(s.currency,s.asking_price_minor):"No asking price recorded";
type Mode="register"|"open"|"review"|"check"|"end";
type Selection={saleId:string;propertyId:string};

export function Sales({workspaceId}:{workspaceId:string}){
 const [mode,go]=useState<Mode>("register"),[selected,select]=useState<Selection>(),[item,pick]=useState<SaleCheck>();
 const [filter,filterBy]=useState(""),[pages,paginate]=useState<string[]>([]),[addresses,more]=useState<string[]>([]);
 const [busy,work]=useState(false),[error,fail]=useState<unknown>(),[note,tell]=useState(""),[outcome,status]=useState("OPEN");
 const [review,lock]=useState<number>(),[place,choose]=useState("");
 const running=useRef<AbortController|null>(null),intent=useRef({key:"",id:""});
 useEffect(()=>()=>running.current?.abort(),[]);
 const scope={workspaceId},cursor=pages.at(-1),page=addresses.at(-1);
 const register=useQuery({queryKey:["sales",workspaceId,filter,cursor],enabled:mode==="register",retry:false,
  queryFn:({signal})=>call<{items:Sale[];cursor:string|null}>("sales-list",{...scope,status:filter||undefined,cursor},signal)});
 const properties=useQuery({queryKey:["sale-sites",workspaceId,page],enabled:mode==="open",retry:false,refetchOnWindowFocus:false,
  queryFn:({signal})=>call<{items:PersonalProperty[];next_cursor:string|null}>("owner-properties",{...scope,status:"ACTIVE",cursor:page},signal)});
 const detail=useQuery({queryKey:["sale",workspaceId,selected],enabled:!!selected,refetchOnWindowFocus:false,retry:false,
  queryFn:({signal})=>call<Sale>("sales-read",{...scope,...selected},signal)});
 const active=selected?detail:mode==="open"?properties:register;
 const sale=selected&&!detail.error?detail.data:undefined;
 const live=sale&&!["COMPLETED","CANCELLED","FAILED"].includes(sale.status);
 const change=(next:Mode,row?:SaleCheck)=>{
  fail(undefined);tell("");go(next);pick(row);status(row?.status??"OPEN");lock(sale?.version);
  if(next==="register"||next==="open"){select(undefined);more([]);choose("");}
 };
 function open(row:Sale){change("review");select({saleId:row.id,propertyId:row.property_id});}
 async function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(running.current||active.isFetching)return;
  const form=new FormData(e.currentTarget),v=(k:string)=>String(form.get(k)??"").trim()||undefined;
  const input:Record<string,unknown>={},payload:Record<string,unknown>={...scope,...selected,input};
  let action="";
  if(mode==="open"){
   const property=properties.data?.items.find(s=>s.id===place);
   if(!property)return tell("Select an active property.");
   const amount=v("asking");
   if(amount&&(!Number.isSafeInteger(Number(amount))||Number(amount)<1))return tell("Enter a positive amount in minor units.");
   action="sales-open";payload.propertyVersion=property.version;
   Object.assign(input,{property_id:property.id,currency:v("currency")?.toUpperCase(),asking_price_minor:amount?Number(amount):undefined,listing_id:v("listing"),unit_id:v("unit")});
  }else if(sale&&live&&review===sale.version){
   payload.version=review;
   if(mode==="end"){
    action="sales-end";Object.assign(input,{action:v("action"),reason_code:v("reason")});
   }else if(mode==="check"){
    action=item?"sales-update-check":"sales-add-check";
    Object.assign(input,{blocking:form.has("blocking"),finding:v("finding")});
    if(item){
     Object.assign(payload,{itemId:item.id,itemVersion:item.version});
     Object.assign(input,{status:outcome,resolution_note:v("resolution")});
    }else Object.assign(input,{title:v("title"),category:v("category"),professional_appointment_ref:v("professional")});
   }
  }
  if(!action)return tell("Review the current sale before making another change.");
  const key=JSON.stringify({action,payload});
  if(key!==intent.current.key)intent.current={key,id:v7()};
  const ctrl=new AbortController();running.current=ctrl;fail(undefined);tell("");work(true);
  try{
   const data=await call<Sale|SaleCheck>(action,{...payload,intent:intent.current.id},ctrl.signal);
   if(ctrl.signal.aborted)return;
   intent.current={key:"",id:""};
   if("property_id" in data){
    if(mode==="open")open(data);
    else {change("review");await detail.refetch();}
    tell("Sale recorded · "+words(data.status));
   }else{
    change("review");await detail.refetch();tell("Due diligence saved · "+words(data.status));
   }
  }catch(err){if(!ctrl.signal.aborted)fail(err);}
  finally{running.current=null;work(false);}
 }
 const disabled=busy||active.isFetching;
 const cancel=<Button variant="ghost" disabled={busy} onClick={()=>change(selected?"review":"register")}>Cancel changes</Button>;
 return <section className="stack customer">
  <header className="split"><p className="caption muted">Personal workspace · Property transactions</p>
   {mode==="register"?<Button disabled={busy} onClick={()=>change("open")}>Open a sale</Button>:
    <Button variant="secondary" disabled={busy} onClick={()=>change("register")}>Sales register</Button>}</header>
  {(busy||active.isFetching)&&<p role="status">Checking sale records…</p>}
  {note&&<p role="status">{note}</p>}<Problem value={error}/>
  {active.error&&<><Problem value={active.error}/><Button disabled={disabled} onClick={()=>active.refetch()}>Reload records</Button></>}
  {mode==="register"&&<div className="panel stack">
   <div className="split"><h2>Sale transactions</h2><label className="field">Sale stage<select value={filter} onChange={e=>{paginate([]);filterBy(e.target.value);}}>
    <option value="">All stages</option>{choices(stages)}</select></label></div>
   {!register.error&&register.data&&<>
    {!register.data.items.length&&<p>No sales in this view. A buyer’s offer can open a sale automatically.</p>}
    {register.data.items.map(s=><div className="split customer-row" key={s.id}><div>
     <p className="caption muted">{words(s.sale_kind)} · {dated(s.created_at)}</p><h3>{price(s)}</h3>
     <p>{words(s.status)} · Property {s.property_id}</p>{s.target_closing_date&&<p>Target closing · {s.target_closing_date}</p>}</div>
     <Button variant="secondary" onClick={()=>open(s)}>Review sale {s.id.slice(-8)}</Button></div>)}
    <div className="cluster">
     <Button variant="ghost" disabled={!pages.length||disabled} onClick={()=>paginate(pages.slice(0,-1))}>Previous sales</Button>
     <Button variant="secondary" disabled={!register.data.cursor||disabled} onClick={()=>paginate([...pages,register.data.cursor!])}>Next sales</Button>
     <Button variant="ghost" disabled={disabled} onClick={()=>register.refetch()}>Refresh sales</Button></div>
   </>}
  </div>}
  {mode==="open"&&!properties.error&&properties.data&&<form className="panel stack" onSubmit={submit}>
   <h2>Open a sale</h2><p>Select an active property with verified authority. Check the register first to avoid a second sale for the same property.</p>
   <label className="field">Property for sale<select required value={place} onChange={e=>choose(e.target.value)}>
    <option value="">Choose property</option>{properties.data.items.map(p=><option key={p.id} value={p.id}>{p.title} · {p.id.slice(-8)}</option>)}</select></label>
   {!properties.data.items.length&&<p>No active properties on this page.</p>}
   <div className="cluster">
    {!!addresses.length&&<Button variant="ghost" onClick={()=>{choose("");more(addresses.slice(0,-1));}}>Previous properties</Button>}
    {properties.data.next_cursor&&<Button variant="ghost" onClick={()=>{choose("");more([...addresses,properties.data.next_cursor!]);}}>More properties</Button>}
   </div>
   <div className="tender-grid"><Field label="Sale currency" name="currency" defaultValue="NGN" pattern="[A-Za-z]{3}" required/>
    <Field name="asking" label="Asking price in minor units" placeholder="Kobo for NGN" inputMode="numeric" pattern="[1-9][0-9]*"/>
    <Field label="Unit reference (optional)" name="unit"/><Field label="Published sale listing reference (optional)" name="listing"/></div>
   <p>Opening a sale leaves ownership unchanged. Buyer offers and payments require separate steps.</p>
   <div className="cluster"><Button disabled={disabled||!place} type="submit">Create sale record</Button>{cancel}</div>
  </form>}
  {sale&&<>
   <div className="panel stack"><div className="split"><div><p className="caption muted">{words(sale.sale_kind)} · {words(sale.status)} · {dated(sale.created_at)}</p><h2>{price(sale)}</h2></div>
    {mode==="review"&&<Button variant="secondary" disabled={disabled} onClick={()=>detail.refetch()}>Refresh sale</Button>}</div>
    <details><summary>Sale and property references</summary><p>Sale · {sale.id}<br/>Property · {sale.property_id}</p></details>
    {sale.unit_id&&<p>Unit · {sale.unit_id}</p>}{sale.listing_id&&<p>Listing · {sale.listing_id}</p>}
    {sale.target_closing_date&&<p>Target closing · {sale.target_closing_date}</p>}
    {sale.end_reason&&<p>Reason · {words(sale.end_reason)}</p>}
    {sale.completed_at&&<p>Sale completed {dated(sale.completed_at)}. Ownership transfer requires a separate case.</p>}
   </div>
   {mode==="review"&&<>
    <div className="panel stack"><div className="split"><h2>Due diligence</h2>{live&&<Button disabled={disabled} onClick={()=>change("check")}>Add a check</Button>}</div>
    {!sale.due_diligence.length&&<p>No checks recorded. Review legal, survey and title findings before contracting.</p>}
    {sale.due_diligence.map(d=><div className="split customer-row" key={d.id}>
     <div><p className="caption muted">{words(d.category)} · {words(d.raised_by)}</p><h3>{d.title}</h3>
      <p>{words(d.status)}{d.blocking&&!["WAIVED","RESOLVED"].includes(d.status)?" · Blocks contracting":""}</p>
      {d.finding&&<p>{d.finding}</p>}{d.resolution_note&&<p>{d.resolution_note}</p>}
      {d.evidence_media_ids.length>0&&<p>Evidence files · {d.evidence_media_ids.length}</p>}</div>
     {live&&<Button variant="secondary" disabled={disabled} onClick={()=>change("check",d)}>Update check</Button>}</div>)}
    </div>
    <SaleFiles key={sale.id+":"+sale.version} sale={sale} workspaceId={workspaceId} editable={!!live&&!disabled}/>
    <div className="panel stack"><h2>Offers</h2>
     {!sale.offers.length&&<p>No offers received.</p>}
     {sale.offers.map(o=><div className="customer-row" key={o.id}><h3>{money(o.currency,o.amount_minor)} · {words(o.status)}</h3>
      <p>{o.buyer_display_name} · From {words(o.made_by)} · {words(o.financing)}</p><p>{o.conditions.join(" · ")}</p>
      <p>Expiry · {new Date(o.expires_at).toLocaleString("en-NG")}</p></div>)}
    </div>
    {!!sale.milestones.length&&<div className="panel stack"><h2>Closing checklist</h2>
     {sale.milestones.map(m=><div className="customer-row" key={m.id}><h3>{m.title}</h3>
      <p>{words(m.status)} · {m.required_for_completion?"Required":"Optional"}</p>
      {m.amount_minor!=null&&<p>Amount · {money(sale.currency,m.amount_minor)} · {words(m.settlement??"")}</p>}
      {m.settlement==="PLATFORM"&&<p>Recorded by Payment Service · {money(sale.currency,m.paid_minor)}</p>}
      {m.due_date&&<p>Due {m.due_date}</p>}</div>)}</div>}
    {live&&<Button variant="secondary" disabled={disabled} onClick={()=>change("end")}>Manage sale status</Button>}
   </>}
   {mode==="check"&&<form className="panel stack" onSubmit={submit}>
    <h2>{item?.title??"New due diligence check"}</h2>
    {item?<label className="field">Check outcome<select value={outcome} onChange={e=>status(e.target.value)}>{choices(results)}</select></label>:
     <><label className="field">Check category<select name="category">{choices(checks)}</select></label><Field name="title" label="Check title" maxLength={200} required/>
     <Field name="professional" label="Professional appointment reference (optional)"/></>}
    <Field name="finding" label="Finding" defaultValue={item?.finding??""} maxLength={4000}/>
    <label className="check-label"><input type="checkbox" name="blocking" defaultChecked={item?.blocking??true}/>Block contracting until resolved or waived</label>
    {item&&<Field name="resolution" label="Resolution note" maxLength={2000} defaultValue={item.resolution_note??""} required={["RESOLVED","WAIVED"].includes(outcome)}/>}
    <div className="cluster"><Button disabled={disabled} type="submit">Save check</Button>{cancel}</div>
   </form>}
   {mode==="end"&&<form className="panel stack" onSubmit={submit}>
    <h2>Change sale status</h2>
    <p>Cancellation or failure closes the data room and withdraws pending offers. Review outstanding obligations separately.</p>
    <label className="field">Sale action<select name="action" defaultValue="" required><option value="" disabled>Choose action</option>
     {choices([sale.status==="DISPUTED"?"RESUME":"DISPUTE","CANCEL","FAIL"])}</select></label>
    <Field name="reason" label="Reason code" placeholder="BUYER_WITHDREW" pattern="[A-Z][A-Z0-9_]{1,63}" maxLength={64} required/>
    <label className="check-label"><input type="checkbox" required/>I reviewed the sale and the consequences of this change</label>
    <div className="cluster"><Button disabled={disabled} type="submit">Confirm sale status</Button>{cancel}</div>
   </form>}
  </>}
 </section>;
}
