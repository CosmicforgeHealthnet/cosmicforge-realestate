"use client";

import {useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {call} from "@/lib/browser-api";
import type {RegisterSection,RegisterPage} from "@/lib/registered-records";
import {Button,Problem} from "./ui";
import {words} from "./dashboard";
import {money} from "./listing-market";

const sections={ownership:"Authority history",history:"Property events",parcels:"Land parcels",assets:"Property assets",units:"Units",utilities:"Utility accounts","meter-readings":"Meter readings","utility-bills":"Utility bills",observations:"Observations","preventive-schedules":"Preventive work"};
export function RegisteredRecords({target,back,name}:{name:string;target:{workspaceId:string;propertyId:string;sourceId:string};back:()=>void}){
 const [section,select]=useState<RegisterSection>("ownership");
 const [account,restrict]=useState<string>();
 const [archived,include]=useState(false);
 const [pages,move]=useState<string[]>([]);
 const [shown,limit]=useState(20);
 const params={...target,section,account,archived,cursor:pages.at(-1)};
 const query=useQuery({queryKey:["register",params],gcTime:0,refetchOnWindowFocus:false,
   queryFn:({signal})=>call<RegisterPage>("registered-records",params,signal)});
 const show=(key:RegisterSection,ref?:string)=>{select(key);restrict(ref);move([]);include(false);limit(20);};
 const result=query.isError||query.isFetching?undefined:query.data;
 return <section className="panel stack">
  <div className="split"><Button variant="ghost" onClick={back}>Back to passport</Button>
   <Button variant="secondary" disabled={query.isFetching} onClick={()=>query.refetch()}>Refresh records</Button></div>
  <h2>{name}</h2>
  <p className="caption muted">Workspace reference · {target.propertyId}</p>
  <div className="cluster record-tabs">{(Object.keys(sections) as RegisterSection[]).map(k=>
   <Button key={k} aria-pressed={section===k} variant={section===k?"primary":"ghost"} onClick={()=>show(k)}>{sections[k]}</Button>)}</div>
  <h3 className="stock-name">{sections[section]}</h3>
  {section==="ownership"&&<p>Reviews apply to the evidence submitted and do not guarantee legal title.</p>}
  {account&&<div className="split"><span>Account …{account.slice(-8)}</span><Button variant="secondary" onClick={()=>show(section)}>All accounts</Button></div>}
  {(section==="units"||section==="assets")&&<label><input type="checkbox" checked={archived} onChange={e=>{include(e.target.checked);limit(20);}}/> Include {section==="assets"?"retired assets":"archived units"}</label>}
  <Problem value={query.error}/>
  {query.isFetching&&<p role="status">Checking property access…</p>}
  {result&&<>
   {!result.items.length&&<p>No {sections[section].toLowerCase()} to display.</p>}
   <ul className="section-list">{result.items.slice(0,shown).map(r=><li key={r.id} className="stack">
    <div className="split"><strong>{r.title}</strong><span>{words(r.state)}</span></div>
    {r.minor!=null&&r.currency&&<strong className="record-amount">{money(r.currency,r.minor)}</strong>}
    {!account&&<p>{r.notes.filter(Boolean).join(" · ")}</p>}
    <details><summary>Record reference</summary><code>{r.id}</code></details>
    {section==="utilities"&&<div className="cluster">
     <Button variant="secondary" onClick={()=>show("meter-readings",r.id)}>Readings for {r.title}</Button>
     <Button variant="secondary" onClick={()=>show("utility-bills",r.id)}>Bills for {r.title}</Button></div>}
   </li>)}</ul>
   <div className="cluster">
    {shown<result.items.length&&<Button variant="secondary" onClick={()=>limit(shown+20)}>Show more records</Button>}
    {!!pages.length&&<Button variant="secondary" onClick={()=>move(pages.slice(0,-1))}>Newer events</Button>}
    {result.next&&<Button variant="secondary" onClick={()=>move([...pages,result.next!])}>Older events</Button>}
   </div>
  </>}
 </section>;
}
