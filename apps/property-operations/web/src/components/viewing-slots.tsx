"use client";

import {useRef,useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {Button,Field,Problem} from "./ui";
import {words} from "./dashboard";
import {call} from "@/lib/browser-api";
import {visitModes,cancellations,slotInput,type ViewingSlot} from "@/lib/viewing-contracts";

export function ViewingSlots({workspaceId,listingId,disabled}:{workspaceId:string;listingId:string;disabled:boolean}){
  const [open,setOpen]=useState(false);
  const [pending,setPending]=useState(false);
  const [selected,select]=useState("");
  const [message,setMessage]=useState("");
  const [error,setError]=useState<unknown>();
  const last=useRef<{input:string;intent:string}|undefined>(undefined);
  const query=useQuery({queryKey:["viewing-slots",workspaceId,listingId],enabled:open,
    queryFn:({signal})=>call<ViewingSlot[]>("viewing-slots",{workspaceId,listingId},signal)});
  const fmt=new Intl.DateTimeFormat("en-NG",{dateStyle:"medium",timeStyle:"short"});
  async function send(action:string,change:object,form:HTMLFormElement){
    if(pending)return;
    const input=JSON.stringify([action,change]);
    if(last.current?.input!==input)last.current={input,intent:crypto.randomUUID()};
    setPending(true);setError(undefined);setMessage("");
    try{
      await call<ViewingSlot>(action,{workspaceId,listingId,...change,intent:last.current.intent});
      last.current=undefined;
      setMessage(action==="slot-create"?"Viewing slot opened.":"Slot and associated bookings cancelled.");
      form.reset();select("");
      await query.refetch();
    }catch(e){setError(e);}finally{setPending(false);}
  }
  return <section className="stack">
    <div><Button variant="secondary" disabled={pending||disabled} aria-expanded={open} onClick={()=>setOpen(!open)}>Viewing slots</Button></div>
    {open&&<fieldset className="panel stack" disabled={disabled||pending}>
      <div className="split"><h3>Upcoming slots</h3><Button variant="ghost" onClick={()=>query.refetch()}>Refresh slots</Button></div>
      <p>Times use {fmt.resolvedOptions().timeZone}. A viewing slot can last up to eight hours.</p>
      <Problem value={error??query.error}/>
      {message&&<p role="status">{message}</p>}
      {query.isFetching&&<p role="status">Loading slots…</p>}
      {query.data?.length===0&&<p>No upcoming slots for this listing.</p>}
      {query.data?.map(slot=><section key={slot.id} className="stack">
        <h4>{fmt.formatRange(new Date(slot.starts_at),new Date(slot.ends_at))}</h4>
        <p>{words(slot.mode)} · {words(slot.host_type)} · {slot.booked} of {slot.capacity} booked · {words(slot.status)}</p>
        {slot.notes&&<p>{slot.notes}</p>}
        {slot.status==="OPEN"&& (selected===slot.id?<form className="stack" onSubmit={e=>{
          e.preventDefault();
          void send("slot-cancel",{slotId:slot.id,reason:new FormData(e.currentTarget).get("reason")},e.currentTarget);
        }}>
          <p>All bookings in this slot will also be cancelled.</p>
          <label className="field">Cancellation reason<select name="reason" required defaultValue="">
            <option value="" disabled>Choose reason</option>
            {cancellations.options.map(c=><option key={c} value={c}>{words(c)}</option>)}
          </select></label>
          <div className="cluster">
            <Button type="submit">Confirm slot cancellation</Button>
            <Button type="button" variant="ghost" onClick={()=>select("")}>Keep slot</Button>
          </div>
        </form>:<div><Button variant="ghost" onClick={()=>select(slot.id)}>Cancel slot</Button></div>)}
      </section>)}
      <hr className="separator"/>
      <form className="stack" onSubmit={e=>{
        e.preventDefault();
        const fields=new FormData(e.currentTarget);
        const start=new Date(String(fields.get("start"))),end=new Date(String(fields.get("end")));
        if(!isFinite(+start)||!isFinite(+end)||start.getTime()<=Date.now()){
          setMessage("Choose a start and end time in the future.");return;
        }
        const parsed=slotInput.safeParse({mode:fields.get("mode"),capacity:Number(fields.get("capacity")),
          starts_at:start.toISOString(),ends_at:end.toISOString(),notes:String(fields.get("notes")).trim()||undefined});
        if(!parsed.success){setMessage("Choose an end after the start, within eight hours, and a capacity of 1 to 200.");return;}
        void send("slot-create",{slot:parsed.data},e.currentTarget);
      }}>
        <h4>New viewing slot</h4>
        <div className="cluster">
          <Field type="datetime-local" label="Slot start" name="start" required/>
          <Field type="datetime-local" label="Slot end" name="end" required/>
          <label className="field">Viewing format<select name="mode">
            {visitModes.options.map(m=><option key={m} value={m}>{words(m)}</option>)}
          </select></label>
          <Field label="Capacity" name="capacity" type="number" defaultValue={1} required min={1} max={200}/>
        </div>
        <Field label="Slot notes" name="notes" maxLength={1000}/>
        <div><Button type="submit">Open viewing slot</Button></div>
      </form>
    </fieldset>}
  </section>;
}
