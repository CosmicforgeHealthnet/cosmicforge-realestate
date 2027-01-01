"use client";

import {useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {Building2,ChevronLeft,ChevronRight,Search} from "lucide-react";
import {call} from "@/lib/browser-api";
import type {StockGroup,StockReport} from "@/lib/stock";
import {Button,Field,Problem} from "./ui";

const choices={summary:"Inventory summary",hierarchy:"Hierarchy",units:"Units",rooms:"Rooms","room-types":"Room types",facilities:"Facilities"};
const words=(s:string)=>s.toLowerCase().replaceAll("_"," ");
const empty={q:"",state:"",branch:""};

export function CompanyStock({workspaceId,propertyId}:{workspaceId:string;propertyId:string}){
 const [group,select]=useState<StockGroup>();
 const [filter,apply]=useState(empty);
 const [offset,move]=useState(0);
 const target={workspaceId,propertyId,group,offset,q:filter.q||undefined,state:filter.state||undefined,branch:filter.branch||undefined};
 const q=useQuery({queryKey:["company-stock",target],enabled:!!group,gcTime:0,refetchOnWindowFocus:false,
   queryFn:({signal})=>call<StockReport>("company-stock",target,signal)});
 const show=(v:StockGroup)=>{move(0);apply(empty);select(v);};
 const result=q.isFetching||q.isError?undefined:q.data;
 const summary=result&&"summary" in result?result.summary:undefined;
 const items=result&&"items" in result?result.items:undefined;
 return <section className="stack" aria-label="Property inventory">
  <div className="split">
   <h3 className="cluster stock-name"><Building2 size={22} aria-hidden/> {result?.title??"Explore the property"}</h3>
   {group&&!q.isFetching&&<Button variant="ghost" onClick={()=>q.refetch()}>Refresh inventory</Button>}
  </div>
  <div className="cluster record-tabs">{(Object.keys(choices) as StockGroup[]).map(key=>
    <Button key={key} variant={group===key?"primary":"ghost"} aria-pressed={group===key} onClick={()=>show(key)}>{choices[key]}</Button>)}</div>
  {group&&group!=="hierarchy"&&group!=="summary"&&<form key={group} className="stack" onSubmit={e=>{
    e.preventDefault();const f=new FormData(e.currentTarget);
    apply({q:String(f.get("q")).trim(),state:String(f.get("state")),branch:String(f.get("branch")).trim()});move(0);
  }}>
    <div className="two-columns">
     <Field label="Name or code" type="search" name="q" maxLength={200}/>
     <label className="field">Record status<select name="state"><option value="">Any status</option>{["ACTIVE","DRAFT","INACTIVE","ARCHIVED","RETIRED"].map(v=><option key={v} value={v}>{words(v)}</option>)}</select></label>
    </div>
    <Field label="Branch reference (optional)" name="branch" pattern="[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-7[0-9a-fA-F]{3}-[89aAbB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}"/>
    <div className="cluster"><Button type="submit"><Search size={16}/>Apply filters</Button><Button type="reset" variant="ghost" onClick={()=>show(group)}>Clear filters</Button></div>
  </form>}
  {q.isFetching&&<p role="status">Checking current inventory access…</p>}
  <Problem value={q.error}/>

  {summary&&<>
    <div className="stock-heading"><h3 role="status">{summary.visible_count.toLocaleString("en-NG")} visible records</h3>
    <p>{Object.entries(summary.counts_by_state).map(([k,n])=>n+" "+words(k)).join(" · ")}</p></div>
    <p className="caption muted">Includes this property and any linked portfolios you can see.</p>
    <table className="stock-table"><caption className="sr-only">Inventory by kind</caption><thead><tr><th scope="col">Kind</th><th scope="col">Active</th><th scope="col">Visible</th></tr></thead>
    <tbody>{Object.entries(summary.counts_by_kind).map(([k,n])=><tr key={k}><th scope="row">{words(k)}
        {n>0&&<div className="bar-track" aria-hidden><div className="bar-value" style={{width:100*(summary.active_counts_by_kind[k]??0)/n+"%"}}/></div>}</th><td>{summary.active_counts_by_kind[k]??0}</td><td>{n}</td></tr>)}</tbody></table>
  </>}
  {items&&<>
    <p role="status">{[choices[group!],"Page "+(offset/50+1),filter.q,words(filter.state),filter.branch].filter(Boolean).join(" · ")}</p>
    {!items.length&&<p>No visible matches on this page.</p>}
    <ul className="section-list">{items.map(n=><li key={n.id} className="split"><div><strong>{n.name}</strong>
      <p className="caption muted">{[words(n.kind),n.parent&&"In "+n.parent,n.roomType&&"Room type "+n.roomType].filter(Boolean).join(" · ")}</p></div><span>{words(n.state)}</span></li>)}</ul>
    <div className="cluster">
     <Button variant="secondary" disabled={!offset} onClick={()=>move(offset-50)}><ChevronLeft size={14}/>Previous results</Button>
     <Button variant="secondary" disabled={offset>=100000||(group==="hierarchy"&&items.length<50)} onClick={()=>move(offset+50)}>Next results<ChevronRight size={14}/></Button>
    </div>
    {group!=="hierarchy"&&<small>Some pages can be empty when access is restricted.</small>}
  </>}
 </section>;
}
