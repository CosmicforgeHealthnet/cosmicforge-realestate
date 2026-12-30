"use client";

import {useRef,useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {call} from "@/lib/browser-api";
import type {Unit} from "@/lib/property-data";
import {types,meters,parties,methods,shares,accountDraft,accountEdit,type UtilityAccount} from "@/lib/utility-contracts";
import {Button,Field,Problem} from "./ui";
import {readingTypes,measureUnits,billInput,readingInput,transitions,type MeterReading,type UtilityBill} from "@/lib/utility-contracts";
import {AgreementFile} from "./agreements";
import {money} from "./listing-market";
import {words} from "./dashboard";

type Scope={workspaceId:string;propertyId:string};
const options=(items:readonly string[])=>items.map(v=><option key={v} value={v}>{words(v)}</option>);
const optional=(data:FormData,key:string)=>String(data.get(key)??"").trim()||undefined;
export function Utilities({editable,...scope}:Scope&{editable:boolean}){
 const [view,setView]=useState<"list"|"add"|"edit"|"rule">("list");
 const [selected,select]=useState<UtilityAccount>();
 const [shown,show]=useState(15);
 const [note,setNote]=useState("");
 const accounts=useQuery({queryKey:["utilities",scope.workspaceId,scope.propertyId],
  queryFn:({signal})=>call<UtilityAccount[]>("utilities",scope,signal)});
 const units=useQuery({queryKey:["property-units",scope.workspaceId,scope.propertyId,false],
  queryFn:({signal})=>call<Unit[]>("unit-list",{...scope,archived:false},signal),enabled:view==="add"});
 function open(screen:typeof view,item?:UtilityAccount){
   select(item);setNote("");setView(screen);
 }
 if(view!=="list")return <div className="panel stack">
  <h3>{view==="rule"?"New allocation rule":view==="edit"?"Edit utility":"Add utility"}</h3>
  <Problem value={units.error}/>
  <UtilityForm scope={scope} item={selected} units={units.data} rule={view==="rule"} cancel={()=>open("list")}
    done={async(message)=>{open("list");setNote(message);await accounts.refetch();}}/>
 </div>;
 return <div className="panel stack">
  <div className="split"><h3>Utility accounts</h3>
    {editable&&<Button onClick={()=>open("add")}>Add utility</Button>}
  </div>
  <p>Manage meters, billing responsibility and the rules used to divide shared bills.</p>
  {note&&<p role="status">{note}</p>}
  {accounts.isPending&&<p role="status">Loading accounts…</p>}
  {accounts.error&&<><Problem value={accounts.error}/><Button onClick={()=>accounts.refetch()}>Retry</Button></>}
  {!accounts.error&&accounts.data?.length===0&&<p>No utility accounts for this property yet.</p>}
  {!accounts.error&&accounts.data?.slice(0,shown).map(a=><article key={a.id} className="stack">
    <div className="split"><strong>{a.provider_name} · {words(a.utility_type)}</strong><span>{words(a.status)}</span></div>
    <p>{words(a.meter_type)} · {words(a.responsibility)} responsibility {a.account_ref_last4&&" · ••••"+a.account_ref_last4}</p>
    {a.unit_id&&<p>Unit {a.unit_id}</p>}
    {a.meter_number&&<details><summary>Meter number</summary>{a.meter_number}</details>}
    <div className="cluster">
     {editable&&<Button variant="secondary" onClick={()=>open("edit",a)}>Edit utility</Button>}
     {a.allocation_rule_version>0&&<span>Allocation v{a.allocation_rule_version}</span>}
     {editable&&a.status==="ACTIVE"&&<Button variant="ghost" onClick={()=>open("rule",a)}>Set allocation rule</Button>}
    </div>
    <UtilityLedger key={a.version} scope={scope} item={a} editable={editable}/>
  </article>)}
  {(accounts.data?.length??0)>shown&&<Button onClick={()=>show(shown+15)}>More accounts</Button>}
 </div>;
}

function UtilityForm({scope,item,rule,units,cancel,done}:{scope:Scope;item?:UtilityAccount;rule:boolean;units?:Unit[];cancel:()=>void;done:(s:string)=>Promise<void>}){
 const [method,choose]=useState("EQUAL");
 const [keys,change]=useState([1,2]);
 const serial=useRef(2);
 const [issue,setIssue]=useState<unknown>();
 const [warning,warn]=useState("");
 const [busy,setBusy]=useState(false);
 const attempt=useRef({key:"",intent:""});
 const pending=useRef(false);
 const valueLabel=method==="PERCENTAGE"?"Basis points":method==="FIXED"?"Amount in minor units":"Consumption units";
 return <form className="stack" onSubmit={async e=>{
  e.preventDefault();
  if(pending.current)return;
  const data=new FormData(e.currentTarget);
  const draft=rule?shares.safeParse({method,shares:keys.map(k=>({party:data.get("party"+k),value:Number(data.get("value"+k))}))}):
    (item?accountEdit:accountDraft).safeParse({
      utility_type:item?.utility_type??data.get("utility"),provider_name:data.get("provider"),account_ref_last4:optional(data,"suffix"),
      meter_type:data.get("meter"),meter_number:optional(data,"number"),responsibility:data.get("party"),
      ...(item?{status:data.get("status")}:{unit_id:optional(data,"unit")})});
  if(!draft.success){warn(rule?"Use distinct parties and valid whole shares. Percentages must total 10,000 basis points.":"Check the provider, meter and account suffix.");return;}
  const key=JSON.stringify(draft.data);
  if(attempt.current.key!==key)attempt.current={key,intent:crypto.randomUUID()};
  pending.current=true;setBusy(true);setIssue(undefined);warn("");
  try{
   const action=rule?"utility-rule":item?"utility-edit":"utility-add";
   await call(action,{...scope,draft:draft.data,...(item?{accountId:item.id,version:item.version}:{}),
     ...(rule||!item?{intent:attempt.current.intent}:{})});
   await done(rule?"Allocation rule saved.":"Utility account saved.");
  }catch(err){setIssue(err);}
  finally{pending.current=false;setBusy(false);}
 }}>
  <fieldset className="stack" disabled={busy} style={{border:0,padding:0,margin:0,minWidth:0}}>
  {rule?<>
    <strong>{item?.provider_name} · {words(item!.utility_type)}</strong>
    <label className="field">Allocation method<select value={method} onChange={e=>choose(e.target.value)}>{options(methods)}</select></label>
    <p>{method==="PERCENTAGE"?"100 basis points equals 1%. Enter 10,000 in total.":method==="FIXED"?"Fixed shares must equal the bill in minor units.":method==="SUB_METER"?"Use readings in the same unit. The total must be positive.":"Each party receives an equal share."} {method!=="FIXED"&&"The first party receives any rounding remainder."}</p>
    {keys.map((k,i)=><div key={k} className="cluster">
      <Field label={"Party "+(i+1)} required name={"party"+k} maxLength={64}/>
      {method!=="EQUAL"&&<Field key={method} label={valueLabel+" "+(i+1)} name={"value"+k} type="number" step={1} min={0} required/>}
      {keys.length>1&&<Button variant="ghost" onClick={()=>change(keys.filter(v=>v!==k))}>Remove party {i+1}</Button>}
    </div>)}
    {keys.length<50&&<Button variant="secondary" onClick={()=>change([...keys,++serial.current])}>Add party</Button>}
    <label className="cluster"><input type="checkbox" required/>Use this rule for new allocations and dispute resolutions.</label>
  </>:<>
    {item?<strong>{words(item.utility_type)} · {item.unit_id||"Whole property"}</strong>:<>
     <label className="field">Utility type<select name="utility">{options(types)}</select></label>
     <label className="field">Service area<select name="unit"><option value="">Whole property</option>{units?.map(u=><option key={u.id} value={u.id}>{u.label}</option>)}</select></label>
    </>}
    <Field label="Provider name" name="provider" defaultValue={item?.provider_name} maxLength={120} required/>
    <Field label="Last four account characters only" name="suffix" autoComplete="off" defaultValue={item?.account_ref_last4??""} maxLength={4} pattern="[a-zA-Z0-9]{1,4}"/>
    <label className="field">Meter type<select name="meter" defaultValue={item?.meter_type}>{options(meters)}</select></label>
    <Field label="Meter number" name="number" defaultValue={item?.meter_number??""} maxLength={64}/>
    <label className="field">Billing responsibility<select name="party" defaultValue={item?.responsibility}>{options(parties)}</select></label>
    {item&&<label className="field">Account status<select name="status" defaultValue={item.status}>{options(["ACTIVE","CLOSED"])}</select></label>}
  </>}
  <Problem value={issue}/>
  {warning&&<p role="alert">{warning}</p>}
  <div className="cluster"><Button type="submit">{rule?"Save allocation rule":"Save utility"}</Button><Button variant="ghost" onClick={cancel}>Back to accounts</Button></div>
  </fieldset>
 </form>;
}

function UtilityLedger({scope,item,editable}:{scope:Scope;item:UtilityAccount;editable:boolean}){
 const [view,setView]=useState("");
 const [kind,pick]=useState<string>("PERIODIC");
 const [file,setFile]=useState<string>();
 const [adding,attach]=useState(false);
 const [issue,setIssue]=useState<unknown>();
 const [note,message]=useState("");
 const [busy,setBusy]=useState(false);
 const [serial,reset]=useState(0);
 const [shown,show]=useState(15);
 const attempt=useRef({key:"",intent:""}),pending=useRef(false);
 const payload={...scope,accountId:item.id,version:item.version};
 const key=["utility",scope.workspaceId,scope.propertyId,item.id,item.version];
 const readings=useQuery({queryKey:[...key,"readings"],enabled:view==="Meter readings",
   queryFn:({signal})=>call<MeterReading[]>("utility-readings",payload,signal)});
 const bills=useQuery({queryKey:[...key,"bills"],enabled:view==="Bills",
   queryFn:({signal})=>call<UtilityBill[]>("utility-bills",payload,signal)});
 const meter=view==="Meter readings",query=meter?readings:bills;
 function clear(){attach(false);setFile(undefined);pick("PERIODIC");reset(n=>n+1);}
 async function save(form:HTMLFormElement,target?:UtilityBill){
   if(pending.current)return;
   setIssue(undefined);message("");
   const data=new FormData(form);
   const get=(k:string)=>optional(data,k);
   const utility_account_id=item.id;
   const body:Record<string,unknown>={...payload};
   if(target){
     if(target.status==="RESOLVED")return;
     Object.assign(body,{billId:target.id,billVersion:target.version,draft:{action:transitions[target.status],reason:get("reason")}});
   }else{
     let draft;
     if(meter){
       const date=get("at");
       draft=readingInput.safeParse({utility_account_id,reading_type:kind,value:Number(get("value")),unit:get("unit"),
         tenancy_id:get("tenant"),corrects_id:get("corrects"),media_id:file,read_at:date?new Date(date).toISOString():undefined});
     }else{
       const currency=get("currency")?.toUpperCase()??"";
       if(!/^[A-Z]{3}$/.test(currency)){message("Use the three-letter bill currency.");return;}
       const digits=new Intl.NumberFormat("en-NG",{style:"currency",currency}).resolvedOptions().maximumFractionDigits!;
       const raw=get("amount")??"";
       const [whole,fraction=""]=raw.split(".");
       const amount=/^\d+(\.\d+)?$/.test(raw)&&fraction.length<=digits?Number(whole+fraction.padEnd(digits,"0")):NaN;
       draft=billInput.safeParse({utility_account_id,period_start:get("start"),period_end:get("end"),bill_media_id:file,amount_minor:amount,currency});
     }
     if(!draft.success){message(meter?"Check the reading, tenancy reference and required photo.":"Check the dates, currency and amount.");return;}
     const hash=JSON.stringify(draft.data);
     if(hash!==attempt.current.key)attempt.current={key:hash,intent:crypto.randomUUID()};
     Object.assign(body,{draft:draft.data,intent:attempt.current.intent});
   }
   pending.current=true;setBusy(true);
   try{
     await call(target?"utility-act":meter?"utility-record":"utility-bill",body);
     if(!target){attempt.current.key="";clear();}
     message("Record saved.");await query.refetch();
   }catch(err){setIssue(err);}
   finally{pending.current=false;setBusy(false);}
 }
 return <div className="stack">
  <div className="cluster">{["Meter readings","Bills"].map(v=><Button key={v} disabled={busy} variant={v===view?"primary":"secondary"}
   aria-pressed={v===view} onClick={()=>{setView(v===view?"":v);show(15);clear();message("");setIssue(undefined);}}>{v}</Button>)}</div>
  {view&&<>
   <Problem value={issue??query.error}/>
   {note&&<p role="status">{note}</p>}
   {query.isPending?<p role="status">Loading {view.toLowerCase()}…</p>:query.error?<Button onClick={()=>query.refetch()}>Retry</Button>:<>
    {editable&&item.status==="ACTIVE"&&<details key={serial}><summary>{meter?"Record reading":"Record bill"}</summary>
     <form className="stack" onSubmit={e=>{e.preventDefault();void save(e.currentTarget);}}>
      {meter?<>
       <label className="field">Reading type<select value={kind} onChange={e=>pick(e.target.value)}>{options(readingTypes)}</select></label>
       {kind==="CORRECTION"&&<label className="field">Correct reading<select required name="corrects"><option value="">Select original</option>
         {readings.data?.map(r=><option key={r.id} value={r.id}>{r.read_at} · {r.value} {r.unit}</option>)}</select></label>}
       <Field label="Meter value" name="value" type="number" step="any" min={0} required/>
       <label className="field">Measurement<select name="unit">{options(measureUnits)}</select></label>
       <Field label="Reading time (device time, defaults to now)" type="datetime-local" name="at"/>
       <Field label="Tenancy reference (optional)" name="tenant"/>
      </>:<>
       <Field label="Period start" type="date" name="start" required/>
       <Field label="Period end" type="date" name="end" required/>
       <Field label="Bill amount" inputMode="decimal" name="amount" required/>
       <Field label="Bill currency" name="currency" defaultValue="NGN" maxLength={3} required/>
       <p>Recording a bill creates no payment.</p>
      </>}
      <AgreementFile kind={meter?"METER_READING":"UTILITY_BILL"} workspaceId={scope.workspaceId}
       label={meter?"Meter photo"+(kind.startsWith("MOVE_")?" (required)":""):"Bill or receipt"} onFile={id=>{attach(true);setFile(id);}}/>
      <Button type="submit" disabled={busy||(!file&&(adding||kind.startsWith("MOVE_")))}>{meter?"Save reading":"Save bill"}</Button>
     </form>
    </details>}
    {!query.data?.length&&<p>No {view.toLowerCase()} yet.</p>}
    {meter?readings.data?.slice(0,shown).map(r=><div key={r.id}>
      <strong>{r.value} {r.unit} · {words(r.reading_type)}</strong>
      <p>{new Date(r.read_at).toLocaleString("en-NG")} · {words(r.recorded_by_party)} {r.media_id&&"· Photo attached"}</p>
      {r.corrects_id&&<p>Corrects {r.corrects_id}</p>}
    </div>):bills.data?.slice(0,shown).map(b=><div className="stack" key={b.id+b.version}>
     <strong>{money(b.currency,b.amount_minor)} · {words(b.status)}</strong>
     <p>{b.period_start} – {b.period_end} {b.bill_media_id&&"· Document attached"}</p>
     {b.dispute_reason&&<p>Dispute · {b.dispute_reason}</p>}
     {b.original_allocation?.length?<details><summary>Original allocation</summary>
      {b.original_allocation.map((r,i)=><p key={i}>{r.party} · {money(b.currency,r.amount_minor)}</p>)}</details>:null}
     {b.allocation_rule_version&&<strong>Applied rule v{b.allocation_rule_version}</strong>}
     {b.allocation?.map((r,i)=><span key={i}>{r.party} · {money(b.currency,r.amount_minor)}</span>)}
     {editable&&b.status!=="RESOLVED"&&(b.status!=="ALLOCATED"&&!item.allocation_rule_version?<p>Set a rule before allocating this bill.</p>:
       <form className="stack" onSubmit={e=>{e.preventDefault();void save(e.currentTarget,b);}}>
       {b.status==="ALLOCATED"&&<Field label="Dispute reason" name="reason" maxLength={1000} required/>}
       <label className="cluster"><input type="checkbox" required/>{b.status==="ALLOCATED"?"Dispute this allocation and preserve its calculation.":"Apply current rule v"+item.allocation_rule_version+" to this bill."}</label>
       <Button type="submit" disabled={busy}>{words(transitions[b.status])} bill</Button>
      </form>)}
    </div>)}
    {(query.data?.length??0)>shown&&<Button onClick={()=>show(shown+15)}>Show more</Button>}
   </>}
  </>}
 </div>;
}
