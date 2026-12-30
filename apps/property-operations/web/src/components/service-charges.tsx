"use client";

import {useRef,useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {call} from "@/lib/browser-api";
import {draft,kinds,record,toMinor,type Budget,type ChargeItem} from "@/lib/service-charges";
import {Button,Field,Problem} from "./ui";
import {AgreementFile} from "./agreements";
import {money} from "./listing-market";
import {words} from "./dashboard";

type Scope={workspaceId:string;propertyId:string};
function display(n:number,currency:string){
 const digits=new Intl.NumberFormat("en-NG",{currency,style:"currency"}).resolvedOptions().maximumFractionDigits!;
 const v=String(n).padStart(digits+1,"0");
 return digits?v.slice(0,-digits)+"."+v.slice(-digits):v;
}
const text=(f:FormData,k:string)=>String(f.get(k)||"").trim();
export function ServiceCharges({editable,...scope}:Scope&{editable:boolean}){
 const [id,select]=useState("");
 const [editing,edit]=useState(false);
 const [warning,warn]=useState("");
 const [error,setError]=useState<unknown>();
 const [busy,setBusy]=useState(false);
 const [shown,show]=useState(15);
 const [sequence,bump]=useState(0);
 const intent=useRef({key:"",id:""}),pending=useRef(false);
 const context={...scope,budgetId:id};
 const key=["charges",scope.workspaceId,scope.propertyId];
 const list=useQuery({queryKey:key,enabled:!id,queryFn:({signal})=>call<Budget[]>("budgets",scope,signal)});
 const budget=useQuery({queryKey:[...key,id],enabled:!!id,queryFn:({signal})=>call<Budget>("budget",context,signal)});
 const row=budget.data;
 const entries=useQuery({queryKey:[...key,id,"entries"],enabled:!!row&&row.status!=="DRAFT",
   queryFn:({signal})=>call<ChargeItem[]>("charge-items",context,signal)});
 function open(value:string,form=false){select(value);edit(form);show(15);setError(undefined);warn("");}
 async function send(action:string,fields:object){
  if(pending.current)return;
  const create=action==="budget-create",entry=action==="charge-record";
  const target=create?scope:{...context,version:row?.version};
  const hash=JSON.stringify({target,action,fields});
  if(intent.current.key!==hash)intent.current={key:hash,id:crypto.randomUUID()};
  pending.current=true;setBusy(true);setError(undefined);warn("");
  try{
   const result=await call<Budget|ChargeItem>(action,{...target,...fields,...(entry||create?{intent:intent.current.id}:{})});
   intent.current.key="";bump(n=>n+1);
   if(create)open(result.id);
   else{
    // Keep approval unavailable until the server has returned the saved revision.
    const latest=await budget.refetch({throwOnError:true});
    if(!entry&&latest.data?.version!==(result as Budget).version){
     warn("This budget changed again. Review the current amounts before approving.");
     edit(false);
     return;
    }
    edit(false);
    if(entry)await entries.refetch({throwOnError:true});
   }
   warn(entry?"Entry recorded.":"Budget saved.");
  }catch(e){setError(e);}
  finally{pending.current=false;setBusy(false);}
 }
 const q=id?budget:list;
 return <section className="panel stack">
  <div className="split"><h3>Service charges</h3>
   {id||editing?<Button variant="ghost" disabled={busy} onClick={()=>open(editing?id:"")}>{editing?"Cancel edit":"All budgets"}</Button>:
    editable&&<Button disabled={busy} onClick={()=>open("",true)}>New budget</Button>}
  </div>
  <p>Compare expected costs with the items you record. Paid entries document receipts. They do not initiate or confirm a payment.</p>
  <Problem value={error??q.error}/>
  {warning&&<p role="status">{warning}</p>}
  {q.error?<Button onClick={()=>q.refetch()}>Reload budgets</Button>:editing?
   <BudgetEditor key={row?.version??"new"} row={row} busy={busy} save={fields=>send(id?"budget-edit":"budget-create",fields)}/>:
   q.isPending?<p role="status">Loading budget…</p>:!row?<>{!list.data?.length&&<p>No budget recorded for this property.</p>}
    {list.data?.slice(0,shown).map(b=><div key={b.id} className="split">
      <div><strong>{b.period_start} – {b.period_end}</strong><p>{words(b.status)} · {money(b.currency,b.total_expected_minor)}</p></div>
      <Button variant="secondary" onClick={()=>open(b.id)}>Open budget</Button></div>)}
    {(list.data?.length??0)>shown&&<Button onClick={()=>show(n=>n+15)}>Show more budgets</Button>}
   </>:<>
    <div className="split"><strong>{row.period_start} – {row.period_end} · {words(row.status)}</strong>
     <strong>Expected {money(row.currency,row.total_expected_minor)}</strong></div>
    {row.lines.map(l=><div key={l.category}>
      <h4>{words(l.category)}</h4>
      <dl className="lease-summary">{(["expected_minor","actual_minor","billed_minor","paid_minor","adjusted_minor"] as const).map(k=>
       <div key={k}><dt>{words(k.split("_")[0].toUpperCase())}</dt><dd>{money(row.currency,l[k])}</dd></div>)}</dl>
    </div>)}
    {row.status==="DRAFT"&&editable&&<Button variant="secondary" disabled={busy} onClick={()=>open(id,true)}>Edit budget</Button>}
    {row.status!=="DRAFT"&&<>
     <h4>Recorded items</h4>
     {entries.error?<><Problem value={entries.error}/><Button onClick={()=>entries.refetch()}>Retry items</Button></>:entries.data?<>
      {!entries.data.length&&<p>No items yet.</p>}
      {entries.data.slice(0,shown).map(v=><article key={v.id}>
       <strong>{words(v.item_type)} · {words(v.category)} · {money(row.currency,v.amount_minor)}</strong>
       <p>{v.incurred_on} · {v.description} · {v.evidence_media_ids.length} attachments</p>
       {v.adjusts_id&&<p>Adjusts {entries.data?.find(i=>i.id===v.adjusts_id)?.description??v.adjusts_id}</p>}
      </article>)}
      {entries.data.length>shown&&<Button onClick={()=>show(n=>n+15)}>More items</Button>}
      {editable&&row.status==="APPROVED"&&<ChargeEditor key={sequence} row={row} workspaceId={scope.workspaceId} items={entries.data} busy={busy} save={v=>send("charge-record",v)}/>}
     </>:<p role="status">Loading items…</p>}
    </>}
    {editable&&row.status!=="CLOSED"&&<form key={row.version} className="stack" onSubmit={e=>{e.preventDefault();void send(row.status==="DRAFT"?"budget-approve":"budget-close",{});}}>
     <label className="cluster"><input type="checkbox" disabled={busy||q.isFetching} required/>{row.status==="DRAFT"?"I reviewed the amounts. Lock the categories and approve this budget.":"I reviewed the entries. Close the budget and prevent further entries."}</label>
     <Button type="submit" disabled={busy||q.isFetching||(row.status==="APPROVED"&&(!entries.data||!!entries.error||entries.isFetching))}>{row.status==="DRAFT"?"Approve budget":"Close budget"}</Button>
    </form>}
   </>}
 </section>;
}

type Editor={busy:boolean;save:(value:object)=>void};
function BudgetEditor({row,busy,save}:Editor&{row?:Budget}){
 const [lines,set]=useState(row?.lines.map((_,i)=>i)??[0]);
 const next=useRef(lines.length);
 const [error,missing]=useState(false);
 return <form className="stack" onSubmit={e=>{
  e.preventDefault();const f=new FormData(e.currentTarget);
  const currency=row?.currency??text(f,"currency").toUpperCase();
  const result=draft.safeParse({currency,period_start:row?.period_start??text(f,"from"),period_end:text(f,"to"),
   categories:lines.map(k=>({category:text(f,"cat"+k).toUpperCase().replace(/\s+/g,"_"),expected_minor:toMinor(text(f,"amount"+k),currency)}))});
  missing(!result.success);if(result.success)save({draft:result.data});
 }}>
  <Field label="Budget start" type="date" name="from" required disabled={!!row} defaultValue={row?.period_start}/>
  <Field label="Budget end" type="date" name="to" required defaultValue={row?.period_end}/>
  <Field label="Budget currency" name="currency" defaultValue={row?.currency??"NGN"} disabled={!!row} maxLength={3} required/>
  {lines.map((k,i)=><div className="cluster" key={k}>
   <Field name={"cat"+k} label={"Category "+(i+1)} required maxLength={64} defaultValue={row?.lines[k]?.category}/>
   <Field name={"amount"+k} label={"Expected amount "+(i+1)} inputMode="decimal" required defaultValue={row?.lines[k]?display(row.lines[k].expected_minor,row.currency):""}/>
   {lines.length>1&&<Button variant="ghost" onClick={()=>set(lines.filter(v=>v!==k))}>Remove line {i+1}</Button>}
  </div>)}
  {lines.length<50&&<Button variant="secondary" onClick={()=>set([...lines,next.current++])}>Add category</Button>}
  {error&&<p role="alert">Use unique category names with letters, digits or spaces. Check amounts and choose an end date after the start.</p>}
  <Button type="submit" disabled={busy}>Save draft budget</Button>
 </form>;
}
function ChargeEditor({row,items,workspaceId,busy,save}:Editor&{row:Budget;items:ChargeItem[];workspaceId:string}){
 const [type,choose]=useState<string>("BILLED");
 const [files,attach]=useState<string[]>([]);
 const [active,pending]=useState(false);
 const [invalid,warn]=useState(false);
 const needs=["PAID","ACTUAL"].includes(type);
 return <details><summary>Record budget item</summary>
  <form className="stack" onSubmit={e=>{
   e.preventDefault();const f=new FormData(e.currentTarget);
   const v=record.safeParse({category:text(f,"cat"),item_type:type,amount_minor:toMinor(text(f,"amount"),row.currency),
    description:text(f,"description"),incurred_on:text(f,"incurred"),evidence_media_ids:files,adjusts_id:text(f,"prior")||undefined});
   warn(!v.success);if(v.success)save({entry:v.data});
  }}>
   <label className="field">Item type<select value={type} onChange={e=>choose(e.target.value)}>{kinds.filter(k=>k!=="ADJUSTMENT"||items.length).map(k=><option key={k} value={k}>{words(k)}</option>)}</select></label>
   {type==="ADJUSTMENT"&&<label className="field">Original entry<select required name="prior"><option value="">Select an item</option>{items.map(i=><option key={i.id} value={i.id}>{i.incurred_on} · {i.description} · {money(row.currency,i.amount_minor)}</option>)}</select></label>}
   <label className="field">Cost category<select name="cat">{row.lines.map(l=><option key={l.category} value={l.category}>{words(l.category)}</option>)}</select></label>
   <Field label={"Item amount · "+row.currency} name="amount" inputMode="decimal" required/>
   <Field label="Date incurred" name="incurred" type="date" required/>
   <Field label="Item description" name="description" required maxLength={500}/>
   {files.map((id,i)=><Button key={id} variant="ghost" onClick={()=>attach(files.filter(v=>v!==id))}>Remove attachment {i+1}</Button>)}
   {files.length<10&&<AgreementFile key={files.length} kind="SERVICE_CHARGE" label={needs?"Invoice or receipt (required)":"Supporting document"} workspaceId={workspaceId}
    onFile={id=>{pending(!id);if(id&&!files.includes(id))attach([...files,id]);}}/>}
   <label className="cluster"><input required type="checkbox"/>Add a permanent entry. Corrections require a separate adjustment.</label>
   {invalid&&<p role="alert">Check the item and amount. Only adjustments may be negative.</p>}
   <Button type="submit" disabled={busy||active||(needs&&!files.length)}>Record item</Button>
  </form>
 </details>;
}
