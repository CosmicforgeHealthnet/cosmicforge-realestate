"use client";
import {useEffect,useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {ExpenseReview} from "./supplier-expense";
import {FileText} from "lucide-react";
import {ApiProblem,call} from "@/lib/browser-api";
import type {SupplyPage,SupplySite,SupplyOrder} from "@/lib/supply-data";
import {tenderInput,units,validWindow,price,ready,type Tender,type Bid} from "@/lib/tender";
import {Button,Field,Problem} from "./ui";
import {ContactStepUp} from "./account-security";
import {words} from "./dashboard";
import {useSupplyTime} from "./use-supply-time";

const money=(n:number)=>"NGN "+Math.floor(n/100).toLocaleString("en-NG")+"."+String(n%100).padStart(2,"0");
const when=(t:string)=>new Date(t).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});
const ref=(name:string,label:string,required=true)=><Field name={name} label={label} required={required} autoComplete="off" pattern="[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}"/>;
const submitLabel="Save quote request";
function Compose({company,submit,disabled}:{company:boolean;submit:(v:object)=>void;disabled:boolean}){
 const [rows,set]=useState([0]),[note,tell]=useState("");
 function save(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  const data=new FormData(e.currentTarget),v=(k:string)=>String(data.get(k)||"").trim();
  const values=(k:string)=>v(k).split(",").map(t=>t.trim()).filter(Boolean);
  const [whole,cents=""]=v("budget").split(".");
  const input=tenderInput.safeParse({region:v("region"),budget_minor:Number(whole+cents.padEnd(2,"0")),
   deadline:new Date(v("deadline")).toISOString(),invite:values("invite"),
   replacement:v("asset")||v("revision")?{asset_id:v("asset"),version:Number(v("revision"))}:undefined,
   ...(company?{budget_id:v("plan"),budget_line_no:Number(v("line"))}:{}),
   lines:rows.map(i=>({type_id:v("type"+i),specification:v("spec"+i),quantity:v("qty"+i),unit:v("unit"+i),
     allowed_brands:values("brands"+i),allowed_grades:values("grades"+i),due_at:new Date(v("due"+i)).toISOString()}))});
  if(!input.success){
   const key=input.error.issues[0]?.path[0];
   return tell(key==="invite"?"Use one to ten distinct supplier workspace references.":key==="replacement"?"Include both the asset reference and its current revision.":key==="lines"?"Check the item reference, specification, units and quantity. Packaged items need whole units. Each list allows 20 names of up to 100 bytes.":"Check the region and enter a positive amount within the spending limit.");
  }
  if(!validWindow(input.data,Date.now()))return tell("Close bids in the next 29 days. Each delivery must follow closing and fall within 30 days of today.");
  tell("");submit({input:input.data});
 }
 return <form className="stack" onSubmit={save}>
  <h3>Request material quotes</h3>
  <p>Prepare a private request for up to ten suppliers. You can review it before approving publication. Leave addresses and personal details out of specifications.</p>
  <div className="tender-grid"><Field label="Delivery region" name="region" minLength={2} maxLength={32} required/>
  <Field name="budget" label="Budget ceiling (NGN)" inputMode="decimal" pattern="[0-9]{1,14}([.][0-9]{1,2})?" required/>
  <Field name="deadline" label="Bids close (local time)" type="datetime-local" required/>
  {company&&<>{ref("plan","Budget reference")}<Field name="line" label="Budget line" type="number" min={1} required/></>}</div>
  <Field label="Supplier workspace references" name="invite" placeholder="Separate references with commas" required autoComplete="off"/>
  <details><summary>Replacing an existing asset?</summary>
  <div className="tender-grid">{ref("asset","Asset reference",false)}<Field label="Asset revision" name="revision" type="number" min={1}/></div></details>
  {rows.map((n,index)=><fieldset className="stack tender-line" key={n}><legend>Material {index+1}</legend>
   <div className="tender-grid">
    <Field name={"type"+n} label="Material type reference" required/>
    <Field name={"spec"+n} label="Specification" minLength={5} maxLength={500} required/>
    <Field name={"qty"+n} label="Quantity" pattern="[0-9]{1,18}([.][0-9]{1,6})?" inputMode="decimal" required/>
    <label className="field">Measure<select name={"unit"+n}>{units.map(u=><option key={u}>{u}</option>)}</select></label>
    <Field name={"due"+n} label="Delivery due (local time)" type="datetime-local" required/>
    <Field name={"brands"+n} label="Allowed brands (optional)" placeholder="Separate with commas"/>
    <Field name={"grades"+n} label="Allowed grades (optional)" placeholder="Separate with commas"/>
   </div>
   {rows.length>1&&<Button variant="ghost" onClick={()=>set(rows.filter(i=>i!==n))}>Remove material {index+1}</Button>}
  </fieldset>)}
  {note&&<p role="alert">{note}</p>}
  <div className="cluster">{rows.length<10&&<Button variant="secondary" onClick={()=>set([...rows,Math.max(...rows)+1])}>Add another material</Button>}
  <Button disabled={disabled} type="submit">{submitLabel}</Button></div>
 </form>;
}

export function Tenders({workspaceId,p,company,location,back,open}:{workspaceId:string;p:SupplySite;company:boolean;location:string;back:()=>void;open:(o:SupplyOrder)=>void}){
 const scope={workspaceId,sourceId:p.source_property_id},now=useSupplyTime();
 const [item,show]=useState<Tender>(),[compose,create]=useState(false),[selected,select]=useState<Bid>(),[approve,confirm]=useState(false);
 const [busy,work]=useState(false),[note,tell]=useState(""),[error,fail]=useState<unknown>(),[pages,move]=useState<string[]>([]);
 const pending=useRef<AbortController|null>(null),intent=useRef({key:"",id:""}),cursor=pages.at(-1),step=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 useEffect(()=>()=>pending.current?.abort(),[]);
 const list=useQuery({queryKey:["supplier-requests",scope,cursor],enabled:company&&!item&&!compose,gcTime:0,retry:false,
  queryFn:({signal})=>call<SupplyPage<Tender>>("supply-tender-list",{...scope,cursor},signal)});
 function clear(){fail(undefined);tell("");select(undefined);confirm(false);}
 async function run(action:string,body:object){
  if(pending.current)return;
  const ctrl=new AbortController();pending.current=ctrl;
  const key=JSON.stringify([action,body]);
  if(action!=="read"&&intent.current.key!==key)intent.current={key,id:v7()};
  work(true);fail(undefined);tell("");
  try{
   const data=await call<Tender|SupplyOrder>("supply-tender-"+action,{...scope,...body,intent:action==="read"?undefined:intent.current.id},ctrl.signal);
   if(ctrl.signal.aborted)return;
   if(action!=="read")intent.current={key:"",id:""};
   clear();create(false);
   if("grant" in data)show(data);else open(data);
  }catch(e){
   if(ctrl.signal.aborted)return;
   fail(e);
   if(e instanceof ApiProblem&&["PERMISSION_DENIED","MEMBERSHIP_REVOKED"].includes(e.code)){select(undefined);confirm(false);show(undefined);}
  }finally{pending.current=null;work(false);}
 }
 const g=item?.grant,s=item?.supplier,revision={reference:g?.id,version:item?.version,digest:g?.digest};
 return <section className="panel stack customer">
  <div className="split"><div><p className="caption muted">{location}</p><h2>Requests for quotes</h2></div>
   <Button variant="ghost" disabled={busy} onClick={()=>{clear();if(selected||approve)return;if(item||compose){show(undefined);create(false);if(company)list.refetch();}else back();}}>
    {selected||approve?"Cancel decision":item||compose?"All requests":"Back to supplies"}</Button></div>
  {!item&&!compose&&<>
   <p>Compare suppliers against one budget. Orders and payments each require their own approval.</p>
   <form className="stack" onSubmit={e=>{e.preventDefault();run("read",{reference:new FormData(e.currentTarget).get("reference")});}}>
   {ref("reference","Quote request reference")}
   <div className="cluster"><Button disabled={busy} type="submit" variant="secondary">Open request</Button>
   {p.create&&<Button disabled={busy} onClick={()=>{clear();create(true);}}>New quote request</Button>}</div></form>
   {company&&(list.isError?<Problem value={list.error}/>:!list.data?<p role="status">Finding requests…</p>:<>
   {!list.data.items.length&&<p>No requests on this page.</p>}
   {list.data.items.map(q=><div key={q.grant.id} className="split customer-row">
    <div><h3><FileText size={18} aria-hidden/> {q.grant.lines[0].specification}</h3>
    <p>{words(q.state)} · {money(q.grant.budget_minor)} · {when(q.grant.deadline)}</p></div>
    <Button disabled={busy} variant="secondary" onClick={()=>run("read",{reference:q.grant.id})}>Review request</Button>
   </div>)}
   <div className="cluster">{cursor&&<Button variant="secondary" onClick={()=>move(pages.slice(0,-1))}>Previous requests</Button>}
   {list.data.next&&<Button variant="secondary" onClick={()=>move([...pages,list.data.next!])}>More requests</Button>}</div></>)}
  </>}
  {compose&&<Compose company={company} submit={v=>run("new",v)} disabled={busy||step}/>}
  {item&&g&&<>
   <div className="split"><div><h3>{words(item.state)} · {g.region}</h3>
   <p>Save this reference to return to the request.</p><p><strong>{g.id}</strong></p></div>
   <Button variant="secondary" disabled={busy} onClick={()=>run("read",{reference:g.id})}>Refresh quote request</Button></div>
   <div className="supply-amount"><p>Budget ceiling</p><strong>{money(g.budget_minor)}</strong>
   {s&&<p>{money(s.committed_minor)} committed · {words(s.state)} · Checked {when(item.observed_at!)}</p>}</div>
   <p>Bids close {when(g.deadline)} · Revision {item.version}</p>
   {company&&<p>Budget {g.budget_id} · Line {g.budget_line_no}</p>}
   {g.replacement&&<p>Replacing {g.replacement.asset_id} · Revision {g.replacement.version}</p>}
   <div><h3>Invited suppliers</h3>{g.invite.map(v=><p key={v}>{v}</p>)}</div>
   {g.lines.map(l=><div key={l.id} className="stack customer-row">
    <h3>{l.quantity} {l.unit} · {l.specification}</h3><p>Type {l.type_id} · Due {when(l.due_at)}</p>
    <p>{l.allowed_brands.join(", ")||"Any brand"} · {l.allowed_grades.join(", ")||"Any grade"}</p>
    {s&&!s.offers.some(b=>b.rfq.line_id===l.id)&&<p>No offers recorded for this material.</p>}
    <div className="tender-grid">{s?.offers.filter(b=>b.rfq.line_id===l.id&&(!selected||selected===b)).map(b=>{
     const cost=price(b);
     return <article className="stack tender-line" key={b.rfq.bid_id}>
      <h3>{cost?money(cost.amount_minor):"Check supplier pricing"}</h3>
      <p>{b.quantity} {b.unit} · {b.brand} {b.grade}</p>
      <p>Supplier {b.seller_id}</p><p>Per {b.unit} · {money(b.unit_minor)} + {money(b.shipping_per_unit_minor)} shipping + {money(b.tax_per_unit_minor)} tax</p>
      <p>{b.lead_days} {b.lead_days===1?"day":"days"} lead time · Expires {when(b.expires_at)}</p><p>{b.terms}</p><p>{b.warranty}</p>
      {p.create&&(ready(item,b,now)?!selected&&<Button variant="secondary" disabled={busy} onClick={()=>{clear();select(b);}}>Review this bid</Button>:<p>Check dates, quantity and remaining budget. Refresh offers before ordering.</p>)}
     </article>;
    })}</div>
   </div>)}
   {company&&p.request&&p.approve&&!approve&&item.state==="PROPOSED"&&Date.parse(g.deadline)>now&&
     <ExpenseReview key={g.digest} {...scope} exposure={{reference:g.id,digest:g.digest,version:item.version,decision:"PUBLISH"}} amount={g.budget_minor}/>}
   {Date.parse(g.deadline)<=now?<p>Bidding has closed.</p>:approve||selected?<form key={item.version} className="stack" onSubmit={e=>{
    e.preventDefault();
    if(selected)run("select",{...revision,rfq:selected.rfq});
    else run("approve",{...revision,approval_id:new FormData(e.currentTarget).get("approval")||undefined});
   }}>
    {approve&&company&&ref("approval","Commercial expense approval reference")}
    <label className="check"><input type="checkbox" required/>{approve?"I authorise publication. Invited suppliers may receive this request automatically once approved.":"I checked this bid and want to propose a purchase for separate approval."}</label>
    <Button type="submit" disabled={busy||step||!!selected&&!ready(item,selected,now)}>{approve?"Confirm publication":"Propose purchase"}</Button>
   </form>:item.state==="PROPOSED"?p.approve&&<Button disabled={busy} onClick={()=>{clear();confirm(true);}}>Approve publication</Button>:
    p.write&&<Button disabled={busy||step} onClick={()=>run("sync",revision)}>{s?"Refresh offers":"Send approved request"}</Button>}
  </>}
  {busy&&<p role="status">Checking request…</p>}<Problem value={error}/>{note&&<p role="status">{note}</p>}
  {step&&<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
    work(true);try{await call("step-up",{method,code,challenge_id});fail(undefined);tell("Security confirmed. Check the details before submitting again.");}
    catch(e){tell(e instanceof ApiProblem?e.hint:"Confirmation unavailable. Try again.");}finally{work(false);}
  }}/>}
 </section>;
}
