"use client";

import {useState,useRef} from "react";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import {call} from "@/lib/browser-api";
import type {Workspace} from "@/lib/contracts";
import type {Candidate,PropertyClaim,SoldClaim} from "@/lib/claim-data";
import {AgreementFile} from "./agreements";
import {words} from "./dashboard";
import {Button,Problem} from "./ui";

const sections=["My claims","Shared purchases","Sold properties"];
const labels={confirm:"Confirm for review",correct:"Correct claim",withdraw:"Withdraw claim",contest:"Contest decision",object:"Contest buyer claim",start:"Start claim"};
type Step=keyof typeof labels;
type Shared={items:Candidate[];waiting?:number};
const when=(t:string)=>new Date(t).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});

function Purchase({item}:{item:Candidate|PropertyClaim}){
 return <div className="case-line">
  <h3>{item.title}</h3>
  <p>{item.place} · {item.is_unit?"Unit":"Property"}</p>
  <p>{item.buyer_name} · {item.share_bps/100}% share</p>
  <dl className="lease-summary">{Object.entries({...item.facts,title:item.title_state}).map(([name,value])=>
   <div key={name}><dt className="muted caption">{words(name)}</dt><dd>{value?words(value):"Unavailable"}</dd></div>)}</dl>
  {!!item.missing?.length&&<p>Required · {item.missing.map(words).join(", ")}</p>}
 </div>;
}

export function PropertyClaims({workspace}:{workspace:Workspace}){
 const workspaceId=workspace.id;
 const client=useQueryClient();
 const [tab,setTab]=useState(0);
 const [selected,select]=useState<string>();
 const [note,setNote]=useState("");
 const action=selected?"detail":["list","candidates","sold"][tab];
 const query=useQuery({queryKey:["claims",workspaceId,action,selected],
  queryFn:({signal})=>call<PropertyClaim|PropertyClaim[]|SoldClaim[]|Shared>("claim-"+action,{workspaceId,claimId:selected},signal)});
 function show(next:number,id?:string){setNote("");select(id);setTab(next);}
 async function saved(result:PropertyClaim|SoldClaim[]){
  await client.invalidateQueries({queryKey:["claims",workspaceId],refetchType:"none"});
  if(Array.isArray(result)){
   client.setQueryData(["claims",workspaceId,"sold",undefined],result);
   setNote("Objection recorded. Review the current sale record.");
  }else{
   client.setQueryData(["claims",workspaceId,"detail",result.id],result);
   setTab(0);select(result.id);setNote("Claim updated · "+words(result.state));
  }
 }
 const props={workspace,saved};
 const data=query.data;
 return <section className="claim-view stack">
  <header className="panel stack">
   <h2>{workspace.name} · Purchases & transfers</h2>
   <p>Track a purchase shared from Marketplace or challenge a claim on a property you sold. A claim starts a review. It does not prove title or grant access.</p>
   <div className="cluster">{sections.map((name,i)=><Button key={name} aria-pressed={tab===i&&!selected}
    variant={tab===i&&!selected?"primary":"secondary"} onClick={()=>show(i)}>{name}</Button>)}</div>
  </header>
  {note&&<p role="status">{note}</p>}
  {query.isLoading&&<p role="status">Checking records…</p>}
  <Problem value={query.error}/>
  {query.error&&<Button onClick={()=>query.refetch()}>Reload records</Button>}
  {!query.error&&data&&Array.isArray(data)&&<div className="panel stack">
    {data.length===0&&<p>{tab===0?"No claims in this workspace. Check Shared purchases to get started.":"No claims returned for your sales."}</p>}
    {data.map(row=><article className="case-line stack" key={row.id+"/"+row.version}>
     <div className="split"><h3>{row.title}</h3><span>{words(row.state)}</span></div>
     <p>Updated {when(row.updated_at)}</p>
     {"sale_id" in row?<><p>Sale {row.sale_id} · Property {row.source_property_id}</p>
       {row.source_unit_id&&<p>Unit {row.source_unit_id}</p>}
       {row.can_contest&&<ClaimStep {...props} row={row} step="object"/>}</>:
       <><p>{row.place} · {row.buyer_name} · {row.share_bps/100}%</p>
       <Button onClick={()=>show(0,row.id)}>Review claim<span className="sr-only"> {row.title}</span></Button></>}
    </article>)}
    <p className="caption muted">The service returns up to 100 recent records.</p>
  </div>}
  {!query.error&&data&&"items" in data&&<div className="panel stack">
    {!data.items.length&&<p>No eligible purchases here. Link your Marketplace account in Settings and allow purchase sharing in Marketplace. Company purchases require a matching registration number.</p>}
    {!!data.waiting&&<p>{data.waiting} awaiting buyer confirmation or sharing consent in Marketplace.</p>}
    {data.items.map(row=><article key={row.candidate_ref} className="stack">
     <Purchase item={row}/><p>Closed {when(row.closed_at)} {row.registration_number}</p>
     <ClaimStep {...props} row={row} step="start"/>
    </article>)}
  </div>}
  {!query.error&&data&&"workspace_id" in data&&<article className="panel stack">
    <div className="split"><h2>{words(data.state)}</h2><Button variant="ghost" onClick={()=>show(0)}>Back to claims</Button></div>
    <Purchase item={data}/>
    <p>{data.notice}</p>
    {data.contested&&<p role="status">This claim is contested.</p>}
    {data.decision_reason&&<p>{words(data.reason_code)} · {data.decision_reason}</p>}
    {data.source_property_id&&<p>Source property · {data.source_property_id}</p>}
    {data.statement&&<p>{data.statement}</p>}
    {data.next_actions.length>0&&<p>Expiry · {when(data.expires_at)}</p>}
    {data.next_actions.filter(a=>["confirm","correct","withdraw","contest"].includes(a)).map(a=>
     <ClaimStep key={data.id+"/"+data.version+"/"+a} {...props} row={data} step={a as Step}/>)}
    <h3>Claim history</h3>
    <ol className="section-list">{data.history?.map((e,i)=><li key={i}>{when(e.created_at)} · {words(e.action)} · {words(e.to_state)}<p>{e.summary}</p></li>)}</ol>
    {!data.history?.length&&<p>No changes recorded.</p>}
  </article>}
 </section>;
}
function ClaimStep({workspace,row,step,saved}:{workspace:Workspace;row:Candidate|SoldClaim|PropertyClaim;step:Step;saved:(r:PropertyClaim|SoldClaim[])=>Promise<void>}){
 const retry=useRef({key:"",intent:""}),lock=useRef(false);
 const [busy,setBusy]=useState(false);
 const [error,setError]=useState<unknown>();
 const [validation,setValidation]=useState("");
 const [files,update]=useState<string[]>(step==="correct"&&"evidence" in row?row.evidence??[]:[]);
 const [uploading,pending]=useState(false);
 const [slot,next]=useState(0);
 const explain=["correct","contest","object"].includes(step);
 return <details>
  <summary>{labels[step]}</summary>
  <form className="stack" onSubmit={async e=>{
    e.preventDefault();
    if(lock.current||uploading)return;
    const statement=String(new FormData(e.currentTarget).get("statement")??"").trim();
    if((explain&&statement.length<10)||new TextEncoder().encode(statement).length>2000){setValidation("Use at least 10 characters and no more than 2,000 UTF-8 bytes.");return;}
    const change="candidate_ref" in row?{candidate_ref:row.candidate_ref,consent_ref:row.consent_ref,expected_version:row.expected_version}:
      {version:row.version,statement,evidence:files};
    const key=JSON.stringify(change);
    if(retry.current.key!==key)retry.current={key,intent:crypto.randomUUID()};
    lock.current=true;setBusy(true);setError(undefined);setValidation("");
    try{
      const data=await call<PropertyClaim|SoldClaim[]>("claim-"+step,{workspaceId:workspace.id,claimId:"id" in row?row.id:undefined,change,intent:retry.current.intent});
      await saved(data);
    }catch(err){setError(err);}finally{lock.current=false;setBusy(false);}
  }}>
   {explain&&<>
     <label className="field">Statement<textarea name="statement" defaultValue={step==="correct"&&"statement" in row?row.statement:""} required minLength={10} maxLength={2000}/></label>
     {step==="correct"&&<p>Submitting replaces the previous statement and evidence list.</p>}
     {files.map((id,i)=><div className="split" key={id}><span>Evidence {i+1} · {id}</span>
       <Button variant="ghost" onClick={()=>update(files.filter(v=>v!==id))}>Remove evidence {i+1}</Button></div>)}
     {files.length<20&&<AgreementFile key={slot} label="Attach evidence" workspaceId={workspace.id} kind="PROPERTY_CLAIM"
       onFile={id=>{pending(!id);if(id){update([...new Set([...files,id])]);next(slot+1);}}}/>}
     {uploading&&<Button variant="ghost" onClick={()=>{pending(false);next(slot+1);}}>Discard attachment</Button>}
   </>}
   {step==="object"&&<p>A challenge opens a review. It cannot reverse a completed transfer automatically.</p>}
   <label className="cluster"><input required type="checkbox"/> {labels[step]} for {row.title} in {workspace.name}.</label>
   {validation&&<p role="alert">{validation}</p>}
   <Problem value={error}/>
   <Button type="submit" disabled={busy||uploading}>{busy?"Submitting…":labels[step]}</Button>
  </form>
 </details>;
}
