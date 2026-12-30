"use client";

import {useState,useRef,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {call} from "@/lib/browser-api";
import type {Mandate} from "@/lib/mandate-data";
import type {SharedItem} from "@/lib/room-data";
import type {CaseRecord,ClientReview} from "@/lib/professional-quality";
import type {Workspace} from "@/lib/contracts";
import {words} from "./dashboard";
import {Button,Field,Problem} from "./ui";

type Mode="review"|"withdraw"|"object"|"complain"|"appeal"|"ACCEPT"|"WITHDRAW"|"ESCALATE";
const scoreNames=["communication","timeliness","clarity","professionalism","quality"];
const categories=["SERVICE","DELAY","BILLING","CONDUCT","CONFLICT_OF_INTEREST","CONFIDENTIALITY","REPORT_QUALITY","OTHER"];
const objections=["FACTUALLY_WRONG","CONFIDENTIAL","ABUSIVE","NOT_A_CLIENT","WRONG_DECISION","NEW_EVIDENCE"];
const titles={review:"Review finished work",withdraw:"Withdraw review",object:"Object to hidden review",complain:"Open complaint",appeal:"Appeal dismissal",ACCEPT:"Accept proposal",WITHDRAW:"Withdraw complaint",ESCALATE:"Escalate complaint"};
const date=(v:string)=>new Date(v).toLocaleString("en-NG");
function Options({label,name,items}:{label:string;name:string;items:string[]}){
 return <label className="field">{label}<select name={name} defaultValue="" required><option value="" disabled>Choose</option>
  {items.map(i=><option key={i} value={i}>{words(i)}</option>)}</select></label>;
}

export function ProfessionalQuality({workspace,mandate:m,back}:{workspace:Workspace;mandate?:Mandate;back:()=>void}){
 const workspaceId=workspace.id;
 const [cursor,page]=useState<string>();
 const [entry,select]=useState<CaseRecord>();
 const [mode,show]=useState<Mode>();
 const [busy,send]=useState(false);
 const [notice,tell]=useState("");
 const [error,fail]=useState<unknown>();
 const token=useRef({key:"",intent:""});
 const cases=useQuery({queryKey:["professional-complaints",workspaceId,cursor],enabled:!m&&!mode,
  queryFn:({signal})=>call<{items:CaseRecord[];next_cursor:string|null}>("client-complaints",{workspaceId,cursor},signal)});
 const documents=useQuery({queryKey:["complaint-files",workspaceId,m?.id],enabled:mode==="complain",
  queryFn:({signal})=>call<{items:SharedItem[]}>("room-documents",{workspaceId,mandateId:m?.id},signal)});
 function change(v?:Mode,c?:CaseRecord){show(v);select(c);fail(undefined);tell("");}
 async function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(!mode||busy)return;
  const form=new FormData(e.currentTarget);
  const target={workspaceId,mandateId:m?.id??entry?.mandate_id};
  const subject=entry?{complaintId:entry.id,version:entry.version,cursor}:{};
  const settle=mode==="ACCEPT"||mode==="WITHDRAW"||mode==="ESCALATE";
  const values=mode==="review"?{...Object.fromEntries(scoreNames.map(k=>[k,Number(form.get(k))])),comment:form.get("comment"),show_comment:form.has("public")}:
    mode==="complain"?{kind:form.get("kind"),statement:form.get("statement"),wanted:form.get("wanted"),evidence_ids:form.getAll("files")}:
    settle?{decision:mode,note:form.get("note")??""}:mode==="withdraw"?{}:{reason:form.get("reason"),statement:form.get("statement")};
  const action="client-"+(settle?"settle":mode);
  const data={...target,...subject,...values};
  const key=JSON.stringify([action,data]);
  if(token.current.key!==key)token.current={key,intent:v7()};
  send(true);fail(undefined);
  try{
   const r=await call<CaseRecord|ClientReview|{id:string;state:string}>(action,{...data,intent:token.current.intent});
   token.current.key="";change();
   tell("revision" in r?"Review · "+words(r.state)+" · Revision "+r.revision+(r.show_comment?" · Comment visible":" · Comment private"):
    "respond_by" in r?"Complaint · "+words(r.state)+" · "+r.id+(r.state==="OPEN"?" · Response due "+date(r.respond_by):""):
    "Objection · "+words(r.state)+" · "+r.id);
   if(!m)await cases.refetch();
  }catch(e){fail(e);}finally{send(false);}
 }
 return <section className="panel stack proposal-review practice-view">
  <div className="split"><h2>{m?"Service feedback":"My complaints"}</h2>
   <Button variant="ghost" disabled={busy} onClick={back}>{m?"Back to mandate":"Back to professionals"}</Button></div>
  <div className="split"><p className="muted">{workspace.name} {m&&" · "+m.title+" · "+m.id}</p>
   {!m&&!mode&&<Button variant="ghost" disabled={cases.isFetching} onClick={()=>cases.refetch()}>Refresh complaints</Button>}</div>
  {notice&&<p role="status">{notice}</p>}
  {mode?<form className="stack" onSubmit={submit}>
   <h3>{titles[mode]}</h3>
   {entry&&<><p>{entry.statement}</p><p>{entry.response}</p><strong>{entry.proposal}</strong><p>{entry.resolution}</p></>}
   {mode==="review"&&<>
     <p>Scores from 1 (poor) to 5 (excellent) can be published. Submitting again replaces the existing review.</p>
     <div className="cluster">{scoreNames.map(k=><Options name={k} label={words(k)} key={k} items={["1","2","3","4","5"]}/>)}</div>
     <Field label="Comment (optional)" name="comment" maxLength={2000}/>
     <label><input name="public" type="checkbox"/> Allow public display of this comment when permitted. Confidential work stays private.</label>
   </>}
   {mode==="withdraw"&&<p>This removes the published review of this mandate.</p>}
   {mode==="complain"&&<>
    <p>Opening a complaint preserves the mandate records for investigation. The professional will be notified.</p>
    <Options name="kind" label="Complaint category" items={categories}/>
    <label className="field">What happened?<textarea name="statement" required minLength={20} maxLength={5000}/></label>
    <Field name="wanted" label="Requested resolution" required minLength={5} maxLength={1000}/>
    <fieldset className="stack"><legend>Supporting documents (optional, up to 30)</legend>
     {documents.isFetching&&<p role="status">Reading shared files…</p>}
     {documents.isError?<><Problem value={documents.error}/><Button onClick={()=>documents.refetch()}>Retry documents</Button></>:
      documents.data?.items.filter(v=>v.media_id&&v.state!=="QUARANTINED").map(v=><label key={v.id}><input type="checkbox" name="files" value={v.id}/>{v.label} · Revision {v.revision}</label>)}
    </fieldset>
   </>}
   {(mode==="appeal"||mode==="object")&&<>
    <p>{mode==="appeal"?"You can appeal a dismissal once.":"Use this only for a review hidden by a decision."}</p>
    <Options name="reason" label="Grounds" items={objections}/>
    <label className="field">Supporting statement<textarea name="statement" required minLength={20} maxLength={3000}/></label>
   </>}
   {mode==="ACCEPT"&&<p>Accepting closes this complaint on the stated terms. It does not authorise a payment.</p>}
   {(mode==="WITHDRAW"||mode==="ESCALATE")&&<Field name="note" label="Decision note (optional)" maxLength={2000}/>}
   <label><input type="checkbox" required/> I reviewed this action for {workspace.name}.</label>
   <Problem value={error}/>
   <div className="cluster"><Button type="submit" disabled={busy}>Confirm {titles[mode].toLowerCase()}</Button><Button disabled={busy} variant="ghost" onClick={()=>change()}>Cancel</Button></div>
  </form>:m?<div className="cluster">
    {(["COMPLETED","CLOSED","TERMINATED","EXPIRED"].includes(m.state)?["review","withdraw","object","complain"] as const:["complain"] as const).map(v=>
     <Button key={v} variant="secondary" onClick={()=>change(v)}>{titles[v]}</Button>)}
   </div>:<>
   {cases.isFetching&&<p role="status">Checking complaints…</p>}
   {cases.isError?<><Problem value={cases.error}/><Button onClick={()=>cases.refetch()}>Retry</Button></>:cases.data&&<>
    {!cases.data.items.length&&<p>No complaints on this page.</p>}
    {cases.data.items.map(c=><article key={c.id} className="stack mandate-entry">
     <div className="split"><h3>{words(c.kind)}</h3><strong className="case-state">{words(c.state)}</strong></div>
     <details><summary>Case references</summary><p className="caption muted">Complaint · {c.id}<br/>Mandate · {c.mandate_id}</p></details>
     <p>{c.statement}</p><strong>Requested · {c.wanted}</strong>
     {c.evidence_ids?.map(id=><p key={id}>Evidence · {id}</p>)}
     {c.state==="OPEN"&&<p className="case-deadline">Response due {date(c.respond_by)}</p>}
     {c.response&&<p>Response · {c.response}</p>}{c.proposal&&<strong>Proposal · {c.proposal}</strong>}{c.resolution&&<p>Resolution · {c.resolution}</p>}
     <div className="cluster">
      {c.state==="ANSWERED"&&c.proposal.trim()&&<Button onClick={()=>change("ACCEPT",c)}>Accept proposal</Button>}
      {(c.state==="ANSWERED"||c.state==="OPEN"&&Date.parse(c.respond_by)<=cases.dataUpdatedAt)&&<Button variant="secondary" onClick={()=>change("ESCALATE",c)}>Escalate complaint</Button>}
      {["OPEN","ANSWERED"].includes(c.state)&&<Button variant="ghost" onClick={()=>change("WITHDRAW",c)}>Withdraw complaint</Button>}
      {c.state==="DISMISSED"&&<Button variant="secondary" onClick={()=>change("appeal",c)}>Appeal dismissal</Button>}
     </div></article>)}
    <div className="cluster">{cursor&&<Button variant="ghost" onClick={()=>page(undefined)}>First page</Button>}{cases.data.next_cursor&&<Button onClick={()=>page(cases.data.next_cursor??undefined)}>Next page</Button>}</div>
   </>}
  </>}
 </section>;
}
