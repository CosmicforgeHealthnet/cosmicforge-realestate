"use client";

import {useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {call} from "@/lib/browser-api";
import {type Settings,type Rate,type Night,policies,preferences,datedRate,block} from "@/lib/stay-contracts";
import {toMinor} from "@/lib/service-charges";
import {words} from "./dashboard";
import {Button,Field,Problem} from "./ui";

type Scope={workspaceId:string;listingId:string;currency?:string};
const names={settings:"Stay rules",calendar:"Stay calendar",rates:"Nightly rates"};
type Panel=keyof typeof names;
function month(date:string){
 const first=date.slice(0,7)+"-01";
 const next=new Date(first+"T00:00:00Z");
 next.setUTCMonth(next.getUTCMonth()+1,0);
 return {from:first,to:next.toISOString().slice(0,10)};
}
function amount(v:number,currency:string){
 const n=new Intl.NumberFormat("en-NG",{currency,style:"currency"}).resolvedOptions().maximumFractionDigits!;
 return (v/10**n).toFixed(n);
}
export function HostControls({workspaceId,listingId,currency}:Scope){
 const ref={workspaceId,listingId};
 const [panel,setPanel]=useState<Panel>();
 const [range,setRange]=useState(()=>month(new Date().toISOString()));
 const [selected,select]=useState<string>();
 const [busy,setBusy]=useState(false);
 const [notice,setNotice]=useState("");
 const [error,setError]=useState<unknown>();
 const token=useRef({key:"",id:""});
 const data=useQuery({queryKey:["shortlet",workspaceId,listingId,panel,panel==="calendar"?range:null],enabled:!!panel,
  queryFn:async({signal})=>panel==="settings"?{rules:await call<{current:Settings|null}>("host-settings",ref,signal)}
   :panel==="rates"?{rates:await call<Rate[]>("host-rates",ref,signal)}:{calendar:await call<Night[]>("host-calendar",{...ref,...range},signal)},retry:false});
 async function save(payload:Record<string,unknown>){
  if(busy)return;
  const key=JSON.stringify([panel,listingId,payload]);
  if(key!==token.current.key)token.current={key,id:crypto.randomUUID()};
  setError(undefined);setNotice("");setBusy(true);
  try{
   await call("host-"+panel+"-save",{...ref,...payload,...(panel==="settings"?{}:{intent:token.current.id})});
   token.current.key="";
   const result=await data.refetch();
   setNotice(result.isError?"Saved. Reload before making more changes.":"Stay settings updated.");
  }catch(e){setError(e);}finally{setBusy(false);}
 }
 const {rules,rates,calendar}=data.data??{};
 return <section className="panel stack">
  <h3>Short-let operations</h3>
  <div className="cluster">{(Object.keys(names) as Panel[]).map(t=>
   <Button key={t} variant={panel===t?"primary":"secondary"} disabled={busy} onClick={()=>{setPanel(t);setError(undefined);setNotice("");}}>{names[t]}</Button>)}</div>
  <Problem value={data.error}/>{data.isError&&<Button onClick={()=>data.refetch()}>Reload</Button>}
  {data.isLoading&&<p role="status">Reading stay details…</p>}
  {notice&&<p role="status">{notice}</p>}
  {rules&&(!currency&&rules.current?.settings.add_ons?.length
    ?<p>Reload base pricing before editing rules with priced add-ons.</p>
    :<Rules key={rules.current?.version??0} current={rules.current} currency={currency} busy={busy} save={save}/>)}
  {rates&&(currency?<Rates key={data.dataUpdatedAt} rates={rates} currency={currency} busy={busy} save={save}/>:<p>Set the base price to establish the booking currency first.</p>)}
  {panel==="calendar"&&<>
   <Field label="Inventory month" type="month" value={range.from.slice(0,7)} disabled={busy} onChange={e=>{if(e.target.value){setRange(month(e.target.value));select(undefined);}}}/>
   {calendar&&<>
    <div className="stay-grid" aria-label="Daily inventory">
     {["Mon","Tue","Wed","Thu","Fri","Sat","Sun"].map(day=><span key={day}>{day}</span>)}
     {calendar.map((d,i)=><button key={d.day} type="button" disabled={busy||!["AVAILABLE","BLOCKED"].includes(d.status)} data-state={d.status}
      style={i===0?{gridColumnStart:(new Date(d.day).getUTCDay()+6)%7+1}:undefined} aria-pressed={d.day===selected}
      aria-label={d.day+" "+words(d.status)} title={words(d.status)+" · "+d.source} onClick={()=>select(d.day)}>
      {d.day.slice(8)}<small>{d.status==="AVAILABLE"?"✓":d.status==="BLOCKED"?"×":d.status==="HOLD"?"H":"B"}</small></button>)}
    </div>
    <p>✓ Available · × Blocked · H Held · B Booked</p>
    <form className="stack" key={(selected??range.from)+data.dataUpdatedAt} onSubmit={e=>{
     e.preventDefault();
     const parsed=block.safeParse(Object.fromEntries(new FormData(e.currentTarget)));
     if(parsed.success)void save({range:parsed.data});else setNotice("Choose a valid date range.");
    }}>
     <div className="cluster"><Field name="from" label="First night" type="date" defaultValue={selected??range.from} required/>
      <Field name="to" label="Last night included" type="date" defaultValue={selected??range.from} required/></div>
     <label className="field">Availability change<select name="status"><option value="BLOCKED">Block</option><option value="AVAILABLE">Make available</option></select></label>
     <label><input type="checkbox" required/> Apply to every selected night. A booking or hold will prevent this change.</label>
     <Button type="submit" disabled={busy}>Update inventory</Button>
    </form>
   </>}
  </>}
  <Problem value={error}/>
 </section>;
}
type Save={busy:boolean;save:(payload:Record<string,unknown>)=>Promise<void>};
function Rules({current,currency,busy,save}:Save&{current:Settings|null;currency?:string}){
 const s=current?.settings;
 const [extra,setExtra]=useState(()=>s?.add_ons?.map((_,i)=>i)??[]);
 const serial=useRef(extra.length);
 const [warning,warn]=useState("");
 function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  const fields=new FormData(e.currentTarget);
  const read=(k:string)=>String(fields.get(k)??"").trim();
  const parsed=preferences.safeParse({
   max_guests:Number(read("guests")),min_nights:Number(read("min")),max_nights:Number(read("max")),
   check_in_time:read("in"),check_out_time:read("out"),instant_book:fields.has("instant"),
   guest_verification_required:fields.has("verify"),payment_collection:read("collection"),cancellation_policy:read("policy"),
   house_rules:read("rules").split("\n").map(v=>v.trim()).filter(Boolean),turnover_buffer_days:Number(read("buffer")),
   damage_claim_window_hours:Number(read("window")),external_calendar_ref:read("calendar")||undefined,
   add_ons:extra.map(i=>({code:read("code"+i),label:read("name"+i),amount_minor:toMinor(read("amount"+i),currency??""),per:read("per"+i)}))
  });
  if(!parsed.success)return warn("Check the guest and night limits, rule count and add-on amounts.");
  warn("");void save({version:current?.version??0,draft:parsed.data});
 }
 return <form className="stack" onSubmit={submit}><fieldset disabled={busy} className="stack">
  <div className="cluster">
   <Field label="Guest limit" name="guests" type="number" min={1} max={100} defaultValue={s?.max_guests} required/>
   <Field label="Shortest stay" name="min" type="number" min={1} max={365} defaultValue={s?.min_nights??1} required/>
   <Field label="Longest stay" name="max" type="number" min={1} max={365} defaultValue={s?.max_nights??30} required/>
  </div>
  <div className="cluster">
   <Field label="Arrival time" name="in" type="time" defaultValue={s?.check_in_time} required/>
   <Field label="Departure time" name="out" type="time" defaultValue={s?.check_out_time} required/>
  </div>
  <label><input name="instant" type="checkbox" defaultChecked={s?.instant_book}/> Allow instant booking</label>
  <label><input name="verify" type="checkbox" defaultChecked={s?.guest_verification_required??true}/> Require verified primary guest</label>
  <label className="field">Stay collection<select name="collection" defaultValue={s?.payment_collection??""} required>
   <option value="">Choose collection method</option><option value="OFF_PLATFORM">Off platform</option><option value="PLATFORM">Platform</option></select></label>
  <label className="field">Cancellation policy<select name="policy" defaultValue={s?.cancellation_policy??""} required>
   <option value="">Choose policy</option>{policies.options.map(v=><option key={v} value={v}>{words(v)}</option>)}</select></label>
  <Field name="buffer" label="Turnover days" type="number" min={0} max={3} defaultValue={s?.turnover_buffer_days??0} required/>
  <Field name="window" label="Damage claim window in hours" type="number" min={1} max={720} defaultValue={s?.damage_claim_window_hours??48} required/>
  <label className="field">House rules, one per line<textarea name="rules" defaultValue={s?.house_rules?.join("\n")}/></label>
  <Field name="calendar" label="External calendar reference (requires an active provider)" maxLength={500} defaultValue={s?.external_calendar_ref}/>
  {extra.map(i=>{
   const line=s?.add_ons?.[i];
   return <div key={i} className="panel stack">
    <Field name={"code"+i} label="Service code" pattern="[a-z][a-z0-9_]{1,39}" defaultValue={line?.code} required/>
    <Field name={"name"+i} label="Service name" maxLength={80} defaultValue={line?.label} required/>
    <Field name={"amount"+i} label={"Add-on price ("+currency+")"} inputMode="decimal" defaultValue={line&&currency?amount(line.amount_minor,currency):""} required/>
    <label className="field">Per<select name={"per"+i} defaultValue={line?.per}>{["STAY","NIGHT","GUEST"].map(x=><option key={x} value={x}>{words(x)}</option>)}</select></label>
    <Button variant="ghost" onClick={()=>setExtra(extra.filter(x=>x!==i))}>Remove add-on</Button>
   </div>;
  })}
  {currency&&extra.length<20&&<Button variant="secondary" onClick={()=>setExtra([...extra,serial.current++])}>Add a service</Button>}
  {warning&&<p role="alert">{warning}</p>}
  <label><input type="checkbox" required/> I reviewed the stay limits, guest verification and collection terms.</label>
  <Button type="submit">Save stay rules</Button>
 </fieldset></form>;
}
function Rates({rates,currency,busy,save}:Save&{rates:Rate[];currency:string}){
 const [rows,setRows]=useState(rates.map((_,i)=>i));
 const serial=useRef(rows.length);
 const [error,show]=useState("");
 return <form className="stack" onSubmit={e=>{
  e.preventDefault();
  const fields=new FormData(e.currentTarget);
  const read=(key:string)=>String(fields.get(key)??"").trim();
  const result=datedRate.array().safeParse(rows.map(i=>({start_date:read("start"+i),end_date:read("end"+i),
   nightly_rate_minor:toMinor(read("price"+i),currency),min_nights:Number(read("min"+i))||undefined,label:read("title"+i)||undefined})));
  if(!result.success)return show("Enter valid dates, prices and minimum stays.");
  const sorted=result.data.sort((a,b)=>a.start_date.localeCompare(b.start_date));
  if(sorted.some((v,i)=>i>0&&v.start_date<=sorted[i-1].end_date))return show("The selected rate periods overlap.");
  show("");void save({rates:sorted});
 }}>
  {rows.map(i=><fieldset className="panel stack" key={i} disabled={busy}>
   <Field label="Rate name" maxLength={80} name={"title"+i} defaultValue={rates[i]?.label??""}/>
   <Field label="Rate starts" type="date" name={"start"+i} defaultValue={rates[i]?.start_date} required/>
   <Field label="Last rate night" type="date" name={"end"+i} defaultValue={rates[i]?.end_date} required/>
   <Field label={"Nightly price ("+currency+")"} name={"price"+i} inputMode="decimal" defaultValue={rates[i]?amount(rates[i].nightly_rate_minor,currency):""} required/>
   <Field label="Minimum stay (optional)" type="number" name={"min"+i} min={1} max={365} defaultValue={rates[i]?.min_nights??""}/>
   <Button variant="ghost" onClick={()=>setRows(rows.filter(v=>v!==i))}>Remove rate</Button>
  </fieldset>)}
  {rows.length<200&&<Button variant="secondary" disabled={busy} onClick={()=>setRows([...rows,serial.current++])}>Add date rate</Button>}
  {error&&<p role="alert">{error}</p>}
  <label><input type="checkbox" required/> Replace all date rates with these {rows.length} periods. Existing bookings keep their original price.</label>
  <Button type="submit" disabled={busy}>Replace date rates</Button>
 </form>;
}
