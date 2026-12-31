"use client";

import {useState,useRef} from "react";
import {useQuery} from "@tanstack/react-query";
import {call} from "@/lib/browser-api";
import type {PushDevice} from "@/lib/push-devices";
import {Button,Problem} from "./ui";

const names={WEB:"Web browser",IOS:"iPhone or iPad",ANDROID:"Android"};
const when=(date:string)=>new Date(date).toLocaleString("en-NG");

export function PushDevices({accountId}:{accountId:string}){
  const [visible,show]=useState(false);
  const [pending,select]=useState<PushDevice>();
  const [busy,working]=useState(false);
  const [problem,fail]=useState<unknown>();
  const [notice,report]=useState("");
  const lock=useRef(false);
  const devices=useQuery({queryKey:["push-devices",accountId],gcTime:0,enabled:visible,
    queryFn:({signal})=>call<PushDevice[]>("push-devices",{},signal)});
  async function revoke(){
    if(!pending||lock.current)return;
    lock.current=true;
    working(true);fail(undefined);report("");
    try{
      await call("push-remove",{endpointId:pending.endpoint_id,lastSeen:pending.last_seen_at});
      report("Push delivery stopped for the selected registration.");
    }catch(error){fail(error);}
    finally{
      select(undefined);
      await devices.refetch();
      lock.current=false;working(false);
    }
  }
  if(!visible)return <Button variant="secondary" onClick={()=>show(true)}>Manage push devices</Button>;
  return <section className="proposal-brief stack" aria-label="Push devices">
    <div className="split"><h3>Push devices</h3>
      <Button variant="ghost" disabled={busy} onClick={()=>{show(false);select(undefined);fail(undefined);report("");}}>Close devices</Button></div>
    <p>These devices are registered for your personal account. Stopping push alerts leaves sign-in and other delivery channels unchanged.</p>
    <Problem value={problem??devices.error}/>
    {notice&&<p role="status">{notice}</p>}
    {devices.isFetching&&<p role="status">Checking registrations…</p>}
    {!devices.isError&&devices.data?.length===0&&<p>No active push devices.</p>}
    {!devices.isError&&devices.data?.map(item=><div key={item.endpoint_id} className="stack">
      <div className="split">
        <div><strong>{names[item.platform]} · {item.endpoint_id.slice(-6)}</strong>
          <p>Registered {when(item.created_at)}</p><p>Last seen {when(item.last_seen_at)}</p>
          {item.app_version&&<p>App version {item.app_version}</p>}</div>
        <Button variant="secondary" disabled={busy||devices.isFetching||!!pending} onClick={()=>{select(item);report("");fail(undefined);}}>Stop push alerts</Button>
      </div>
    </div>)}
    {pending&&<div className="stack">
      <strong>Stop alerts on {names[pending.platform]} · {pending.endpoint_id.slice(-6)}?</strong>
      <p>To receive push alerts there again, you will need to register that device.</p>
      <div className="cluster">
        <Button disabled={busy} onClick={revoke}>{busy?"Stopping alerts…":"Confirm removal"}</Button>
        <Button disabled={busy} variant="ghost" onClick={()=>select(undefined)}>Keep alerts</Button>
      </div>
    </div>}
    <Button variant="secondary" disabled={devices.isFetching||busy||!!pending} onClick={()=>{fail(undefined);report("");void devices.refetch();}}>Refresh devices</Button>
  </section>;
}
