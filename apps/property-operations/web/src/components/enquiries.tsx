"use client";

import {useRef,useState} from "react";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import {Button,Field,Problem} from "./ui";
import {words} from "./dashboard";
import {leadStages,leadPriority,qualificationReasons,type Inquiry} from "@/lib/inquiry-contracts";
import {call} from "@/lib/browser-api";

function when(time:string) {
  return new Date(time).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});
}
function Choice({name,label,options,initial=""}:{name:string;label:string;options:readonly string[];initial?:string}){
  return <label className="field">{label}
    <select name={name} defaultValue={initial} required>
      <option disabled value="">Choose</option>
      {options.map(o=><option key={o} value={o}>{words(o)}</option>)}
    </select>
  </label>;
}

export function Enquiries({workspaceId}:{workspaceId:string}) {
  const cache=useQueryClient();
  const [stage,setStage]=useState("");
  const [pages,setPages]=useState<string[]>([]);
  const [selected,select]=useState("");
  const cursor=pages.at(-1);
  const list=useQuery({
    queryKey:["enquiries",workspaceId,stage,cursor],
    queryFn:({signal})=>call<{items:Inquiry[];cursor?:string}>("inquiries",{workspaceId,status:stage||undefined,cursor},signal),
    enabled:!selected,
  });
  const detail=useQuery({
    queryKey:["enquiry",workspaceId,selected],
    queryFn:({signal})=>call<Inquiry>("inquiry",{workspaceId,inquiryId:selected},signal),
    enabled:!!selected,
  });
  const [busy,setBusy]=useState(false);
  const [message,setMessage]=useState("");
  const [problem,setProblem]=useState<unknown>();
  const intent=useRef<{fingerprint:string;value:string}|undefined>(undefined);
  const item=detail.data;
  async function send(action:string,change:object={}) {
    if(!item||busy)return;
    const fingerprint=JSON.stringify([action,item.id,item.version,change]);
    if(intent.current?.fingerprint!==fingerprint)intent.current={fingerprint,value:crypto.randomUUID()};
    setBusy(true);setProblem(undefined);setMessage("");
    try{
      const result=await call<Inquiry>("inquiry-"+action,{workspaceId,inquiryId:item.id,change,
        ...(action==="note"?{version:item.version}:{intent:intent.current.value})});
      intent.current=undefined;
      setMessage(action==="note"?"Follow-up saved.":"Enquiry updated · "+words(result.status));
      cache.setQueryData(["enquiry",workspaceId,item.id],result);
      await cache.invalidateQueries({queryKey:["enquiries",workspaceId]});
      await detail.refetch();
    }catch(error){setProblem(error);}finally{setBusy(false);}
  }
  if(!selected)return <section className="panel stack">
    <div className="split"><h2>Customer enquiries</h2>
      <label className="field">Stage
        <select value={stage} onChange={e=>{setStage(e.target.value);setPages([]);}}>
          <option value="">All stages</option>
          {leadStages.options.map(s=><option key={s} value={s}>{words(s)}</option>)}
        </select>
      </label>
    </div>
    <Problem value={list.error}/>
    {list.isFetching && <p role="status">Loading enquiries…</p>}
    {list.isError && <Button onClick={()=>list.refetch()}>Retry</Button>}
    {!list.data?.items.length && list.isSuccess && <p>No enquiries match this view. New customer interest appears here after publication.</p>}
    <ul className="section-list">{list.data?.items.map(r=><li key={r.id}>
      <button className="choice split w-full" type="button" onClick={()=>{select(r.id);setMessage("");setProblem(undefined);}}>
        <span><strong>{r.customer_display_name||"Customer"}</strong>
          <span className="block muted">{words(r.status)} · {words(r.channel)} · {when(r.created_at)}</span></span>
        <span>{words(r.priority)} priority{r.follow_up_at && <span className="block">Follow up {when(r.follow_up_at)}</span>}</span>
      </button>
    </li>)}</ul>
    <div className="cluster">
      {pages.length>0&&<Button variant="secondary" onClick={()=>setPages(p=>p.slice(0,-1))}>Previous</Button>}
      {list.data?.cursor&&<Button variant="secondary" onClick={()=>setPages(p=>[...p,list.data.cursor!])}>Next</Button>}
    </div>
  </section>;
  return <section className="stack">
    <div className="split">
      <Button variant="ghost" disabled={busy} onClick={()=>select("")}>All enquiries</Button>
      <Button variant="secondary" disabled={busy||detail.isFetching} onClick={()=>{setProblem(undefined);void detail.refetch();}}>Refresh enquiry</Button>
    </div>
    <Problem value={problem??detail.error}/>
    {message&&<p role="status">{message}</p>}
    {detail.isPending&&<p role="status">Loading enquiry…</p>}
    {item&&<fieldset className="stack" key={item.id+item.version} disabled={busy||detail.isFetching||detail.isError}>
      <section className="panel stack">
        <h2>{item.customer_display_name||"Customer"}</h2>
        <p>{words(item.status)} · {words(item.channel)} · {when(item.created_at)}</p>
        <p className="muted">Listing <code>{item.listing_id}</code><br/>Property <code>{item.property_id}</code></p>
        {item.follow_up_at&&<p>Follow up {when(item.follow_up_at)}</p>}
        {item.close_reason&&<p>Closed · {words(item.close_reason)}</p>}
        {item.acknowledged_at&&<p>Acknowledged {when(item.acknowledged_at)}</p>}
        <div className="cluster">{(["intended_move_in","occupants","term_months","budget_within_range","has_pets"] as const)
          .map(k=>item[k]!=null&&<span key={k}>{words(k)} · {typeof item[k]==="boolean"?item[k]?"Yes":"No":item[k]}</span>)}</div>
        {item.allowed_next_statuses.includes("ACKNOWLEDGED")&&<Button onClick={()=>send("acknowledge")}>Acknowledge enquiry</Button>}
      </section>
      <form className="panel stack" onSubmit={e=>{
        e.preventDefault();
        const fields=new FormData(e.currentTarget);
        const date=String(fields.get("date"));
        void send("note",{priority:fields.get("priority"),note:String(fields.get("note")).trim()||undefined,
          follow_up_at:date?new Date(date).toISOString():undefined});
      }}>
        <h3>Follow-up</h3>
        <div className="cluster">
          <Choice label="Priority" name="priority" options={leadPriority.options} initial={item.priority}/>
          <Field type="datetime-local" label="Next reminder in local time" name="date"/>
        </div>
        <label className="field">Private note<textarea name="note" maxLength={2000}/></label>
        <small>This note is not a message to the customer. Leave the date blank to retain the current reminder.</small>
        <Button type="submit" variant="secondary">Save follow-up</Button>
      </form>
      {item.allowed_next_statuses.includes("QUALIFIED")&&<form className="panel stack" onSubmit={e=>{
        e.preventDefault();
        const values=new FormData(e.currentTarget);
        const choice=(k:string)=>values.get(k)==="UNKNOWN"?undefined:values.get(k)==="YES";
        void send("qualify",{outcome:"QUALIFIED",intended_move_in:values.get("move")||undefined,
          occupants:Number(values.get("people"))||undefined,term_months:Number(values.get("term"))||undefined,
          budget_within_range:choice("budget"),has_pets:choice("pets")});
      }}>
        <h3>Qualification</h3>
        <p>Use the customer’s stated requirements. Only record details you’ve confirmed.</p>
        <div className="cluster">
          <Field type="date" label="Intended move-in" name="move" defaultValue={item.intended_move_in??""}/>
          <Field type="number" label="Occupants" name="people" min={1} max={100} defaultValue={item.occupants??""}/>
          <Field type="number" label="Term in months" name="term" min={1} max={600} defaultValue={item.term_months??""}/>
          {(["budget","pets"] as const).map(field=>{
            const value=field==="budget"?item.budget_within_range:item.has_pets;
            return <Choice key={field} label={field==="budget"?"Budget within range":"Has pets"} name={field}
              options={["UNKNOWN","YES","NO"]} initial={value==null?"UNKNOWN":value?"YES":"NO"}/>;
          })}
        </div>
        <Button type="submit">Mark as qualified</Button>
      </form>}
      {item.allowed_next_statuses.includes("CLOSED_LOST")&&<CloseLead item={item} submit={send}/>}
      <section className="panel stack">
        <h3>Activity</h3>
        {!item.activities?.length&&<p>No activity recorded.</p>}
        <ol className="section-list">{item.activities?.map(a=><li key={a.id}>
          <p>{words(a.activity_type)} · {when(a.occurred_at)}</p><p>{a.note}</p>
        </li>)}</ol>
      </section>
    </fieldset>}
  </section>;
}

function CloseLead({item,submit}:{item:Inquiry;submit:(action:string,change:object)=>Promise<void>}){
  const [result,setResult]=useState("");
  const options=item.allowed_next_statuses.filter(s=>s==="CLOSED_WON"||s==="CLOSED_LOST");
  return <details className="panel">
    <summary>Close enquiry</summary>
    <form className="stack" onSubmit={e=>{
      e.preventDefault();
      const reason=new FormData(e.currentTarget).get("reason");
      void submit("close",{outcome:result,reason_code:reason});
    }}>
      <label className="field">Outcome<select value={result} onChange={e=>setResult(e.target.value)} required>
        <option value="" disabled>Choose an outcome</option>
        {options.map(k=><option key={k} value={k}>{words(k)}</option>)}</select></label>
      {result==="CLOSED_LOST"?<Choice label="Reason" name="reason" options={qualificationReasons.options}/>:
       result&&<Field name="reason" label="Outcome reason code" pattern="[A-Z][A-Z0-9_]{1,63}" maxLength={64} required/>}
      <p>Closing ends this enquiry. No agreement or payment is created.</p>
      <Button type="submit" disabled={!result}>Confirm closure</Button>
    </form>
  </details>;
}
